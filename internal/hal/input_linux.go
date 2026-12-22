//go:build linux

package hal

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// Linux input event constants (32-bit ARMv7 ABI: timeval = 2x int32, struct input_event = 16 bytes)
const (
	evSyn = 0x00
	evKey = 0x01
	evAbs = 0x03
	evSw  = 0x05

	keyPower = 116
	btnTouch = 330
	swLid    = 0x00

	absX           = 0x00
	absY           = 0x01
	absMTPositionX = 0x35
	absMTPositionY = 0x36
	absMTTracking  = 0x39

	// EVIOCGABS(abs) = _IOR('E', 0x40 + abs, struct input_absinfo [24 bytes])
	eviocgabsBase = 0x80184540
	// EVIOCGRAB = _IOW('E', 0x90, int): exclusively capture touch + power button + lid events
	// so Kindle's stock powerd never suspends CPU to RAM or disables Wi-Fi on lock!
	eviocgrab = 0x40044590
)

type inputAbsInfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

type KindleInput struct {
	events   chan InputEvent
	width    int
	height   int
	paused   atomic.Bool
	stopCh   chan struct{}
	stopOnce sync.Once
	files    []*os.File
	mu       sync.Mutex
}

func OpenKindleInput(width, height int) *KindleInput {
	ki := &KindleInput{
		events: make(chan InputEvent, 32),
		width:  width,
		height: height,
		stopCh: make(chan struct{}),
	}
	ki.scanAndStart()
	return ki
}

func (k *KindleInput) Events() <-chan InputEvent { return k.events }

func (k *KindleInput) Pause() {
	k.paused.Store(true)
	k.grabAll(false)
}

func (k *KindleInput) Resume() {
	k.grabAll(true)
	k.paused.Store(false)
}

func (k *KindleInput) grabAll(on bool) {
	val := uintptr(0)
	if on {
		val = 1
	}
	k.mu.Lock()
	for _, f := range k.files {
		_ = ioctl(f.Fd(), eviocgrab, val)
	}
	k.mu.Unlock()
}

func (k *KindleInput) Close() error {
	k.stopOnce.Do(func() {
		close(k.stopCh)
		k.mu.Lock()
		for _, f := range k.files {
			_ = ioctl(f.Fd(), eviocgrab, 0)
			_ = f.Close()
		}
		k.files = nil
		k.mu.Unlock()
	})
	return nil
}

func (k *KindleInput) scanAndStart() {
	matches, _ := filepath.Glob("/dev/input/event*")
	for _, dev := range matches {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		_ = ioctl(f.Fd(), eviocgrab, 1)
		k.mu.Lock()
		k.files = append(k.files, f)
		k.mu.Unlock()

		maxX, maxY := k.queryAbsRange(f)
		go k.readLoop(f, maxX, maxY)
	}
}

func (k *KindleInput) queryAbsRange(f *os.File) (int, int) {
	var infoX, infoY inputAbsInfo
	maxX, maxY := k.width, k.height
	if ioctl(f.Fd(), eviocgabsBase+absMTPositionX, uintptr(unsafe.Pointer(&infoX))) == nil && infoX.Maximum > 0 {
		maxX = int(infoX.Maximum)
	} else if ioctl(f.Fd(), eviocgabsBase+absX, uintptr(unsafe.Pointer(&infoX))) == nil && infoX.Maximum > 0 {
		maxX = int(infoX.Maximum)
	}
	if ioctl(f.Fd(), eviocgabsBase+absMTPositionY, uintptr(unsafe.Pointer(&infoY))) == nil && infoY.Maximum > 0 {
		maxY = int(infoY.Maximum)
	} else if ioctl(f.Fd(), eviocgabsBase+absY, uintptr(unsafe.Pointer(&infoY))) == nil && infoY.Maximum > 0 {
		maxY = int(infoY.Maximum)
	}
	return maxX, maxY
}

func (k *KindleInput) readLoop(f *os.File, maxX, maxY int) {
	// Size of struct input_event depends on pointer size (16 bytes on 32-bit ARM, 24 bytes on 64-bit)
	evSize := int(unsafe.Sizeof(uintptr(0)))*2 + 8
	buf := make([]byte, evSize*16)

	var (
		touching  bool
		downX     int
		downY     int
		curX      int
		curY      int
		downTime  time.Time
		haveStart bool
	)

	scaleX := func(raw int) int {
		if maxX <= 0 || maxX == k.width {
			return raw
		}
		return raw * k.width / maxX
	}
	scaleY := func(raw int) int {
		if maxY <= 0 || maxY == k.height {
			return raw
		}
		return raw * k.height / maxY
	}

	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		if k.paused.Load() {
			continue
		}
		for off := 0; off+evSize <= n; off += evSize {
			hdrOff := evSize - 8
			evType := binary.LittleEndian.Uint16(buf[off+hdrOff : off+hdrOff+2])
			code := binary.LittleEndian.Uint16(buf[off+hdrOff+2 : off+hdrOff+4])
			val := int32(binary.LittleEndian.Uint32(buf[off+hdrOff+4 : off+hdrOff+8]))

			switch evType {
			case evKey:
				if code == keyPower && val == 0 {
					k.emit(InputEvent{Type: EventPowerKey, Time: time.Now()})
				} else if code == btnTouch {
					if val == 1 {
						touching = true
						haveStart = false
						downTime = time.Now()
					} else if val == 0 && touching {
						touching = false
						k.emitGesture(downX, downY, curX, curY, downTime)
					}
				}
			case evSw:
				if code == swLid {
					if val == 1 {
						k.emit(InputEvent{Type: EventLidClose, Time: time.Now()})
					} else {
						k.emit(InputEvent{Type: EventLidOpen, Time: time.Now()})
					}
				}
			case evAbs:
				switch code {
				case absMTPositionX, absX:
					curX = scaleX(int(val))
					if touching && !haveStart {
						downX = curX
					}
				case absMTPositionY, absY:
					curY = scaleY(int(val))
					if touching && !haveStart {
						downY = curY
						haveStart = true
					}
				case absMTTracking:
					if val >= 0 {
						touching = true
						haveStart = false
						downTime = time.Now()
					} else if touching {
						touching = false
						k.emitGesture(downX, downY, curX, curY, downTime)
					}
				}
			}
		}
	}
}

func (k *KindleInput) emitGesture(x0, y0, x1, y1 int, downAt time.Time) {
	dx := x1 - x0
	dy := y1 - y0
	absDX := dx
	if absDX < 0 {
		absDX = -absDX
	}
	absDY := dy
	if absDY < 0 {
		absDY = -absDY
	}

	const swipeThreshold = 90
	now := time.Now()
	if absDX > swipeThreshold && absDX > absDY {
		if dx < 0 {
			k.emit(InputEvent{Type: EventSwipeLeft, X: x1, Y: y1, Time: now})
		} else {
			k.emit(InputEvent{Type: EventSwipeRight, X: x1, Y: y1, Time: now})
		}
		return
	}
	if absDY > swipeThreshold && absDY > absDX {
		if dy < 0 {
			k.emit(InputEvent{Type: EventSwipeUp, X: x1, Y: y1, Time: now})
		} else {
			k.emit(InputEvent{Type: EventSwipeDown, X: x1, Y: y1, Time: now})
		}
		return
	}
	if now.Sub(downAt) >= 750*time.Millisecond {
		k.emit(InputEvent{Type: EventLongPress, X: x1, Y: y1, Time: now})
		return
	}
	k.emit(InputEvent{Type: EventTap, X: x1, Y: y1, Time: now})
}

func (k *KindleInput) emit(ev InputEvent) {
	select {
	case k.events <- ev:
	default:
	}
}
