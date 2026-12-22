//go:build linux

package hal

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

// Linux FBIO constants
const (
	fbiogetVScreenInfo = 0x4600
	fbiogetFScreenInfo = 0x4602

	grayscale8Bit         = 0x1
	grayscale8BitInverted = 0x2

	// Lab126 Wario (Kindle Paperwhite 3, i.MX6SL Linux 3.0.35-lab126) EPDC ioctl:
	// _IOW('F', 0x2E, struct mxcfb_update_data [72 bytes])
	mxcfbSendUpdateWario = 0x4048462E
	// Standard NXP i.MX6 EPDC ioctl (64 bytes, without Lab126 hist_* fields)
	mxcfbSendUpdateStd = 0x4040462E

	// _IOWR('F', 0x2F, struct mxcfb_update_marker_data [8 bytes])
	mxcfbWaitCompleteWario = 0xC008462F
	// _IOW('F', 0x2F, uint32)
	mxcfbWaitCompleteStd = 0x4004462F
	// _IOW('F', 0x37, uint32)
	mxcfbWaitSubmission = 0x40044637

	waveformModeInit     = 0x0
	waveformModeDU       = 0x1
	waveformModeGC16     = 0x2
	waveformModeGC16Fast = 0x3
	waveformModeGL16     = 0x5
	waveformModeGL16Fast = 0x6
	waveformModeREAGL    = 0x8
	waveformModeGL16Inv  = 0xB // 11: KPW3 dark-mode waveform (ZERO white flash!)
	waveformModeAuto     = 0x101

	updateModePartial = 0x0
	updateModeFull    = 0x1

	epdcFlagForceMono = 0x2

	tempUseAmbient = 0x1000
	tempUseAuto    = 0x1001
)

type fbBitfield struct {
	Offset   uint32
	Length   uint32
	MsbRight uint32
}

type fbVarScreenInfo struct {
	Xres         uint32
	Yres         uint32
	XresVirtual  uint32
	YresVirtual  uint32
	Xoffset      uint32
	Yoffset      uint32
	BitsPerPixel uint32
	Grayscale    uint32
	Red          fbBitfield
	Green        fbBitfield
	Blue         fbBitfield
	Transp       fbBitfield
	Nonstd       uint32
	Activate     uint32
	Height       uint32
	Width        uint32
	AccelFlags   uint32
	Pixclock     uint32
	LeftMargin   uint32
	RightMargin  uint32
	UpperMargin  uint32
	LowerMargin  uint32
	HsyncLen     uint32
	VsyncLen     uint32
	Sync         uint32
	Vmode        uint32
	Rotate       uint32
	Colorspace   uint32
	Reserved     [4]uint32
}

type fbFixScreenInfo struct {
	ID          [16]byte
	SmemStart   uintptr
	SmemLen     uint32
	Type        uint32
	TypeAux     uint32
	Visual      uint32
	Xpanstep    uint16
	Ypanstep    uint16
	Ywrapstep   uint16
	_           uint16
	LineLength  uint32
	MmioStart   uintptr
	MmioLen     uint32
	Accel       uint32
	Capabilities uint16
	Reserved    [2]uint16
}

type mxcfbRect struct {
	Top    uint32
	Left   uint32
	Width  uint32
	Height uint32
}

type mxcfbAltBufferData struct {
	PhysAddr        uint32
	Width           uint32
	Height          uint32
	AltUpdateRegion mxcfbRect
}

// 72-byte Lab126 Wario (KPW3) mxcfb_update_data layout
type mxcfbUpdateDataWario struct {
	UpdateRegion         mxcfbRect
	WaveformMode         uint32
	UpdateMode           uint32
	UpdateMarker         uint32
	HistBWWaveformMode   uint32
	HistGrayWaveformMode uint32
	Temp                 int32
	Flags                uint32
	AltBufferData        mxcfbAltBufferData
}

// 64-byte standard i.MX6 mxcfb_update_data layout
type mxcfbUpdateDataStd struct {
	UpdateRegion  mxcfbRect
	WaveformMode  uint32
	UpdateMode    uint32
	UpdateMarker  uint32
	Temp          int32
	Flags         uint32
	AltBufferData mxcfbAltBufferData
}

type mxcfbUpdateMarkerData struct {
	UpdateMarker uint32
	Collision    uint32
}

type KindleDisplay struct {
	mu           sync.Mutex
	file         *os.File
	mmapData     []byte
	width        int
	height       int
	lineLength   int
	bpp          int
	invertGray   bool
	markerSeq    uint32
	lastMarker   uint32
	ioctlVariant int // 0=auto, 1=wario(72B), 2=std(64B), 3=cli-fallback
}

func OpenKindleDisplay(devicePath string) (*KindleDisplay, error) {
	if devicePath == "" {
		devicePath = "/dev/fb0"
	}
	f, err := os.OpenFile(devicePath, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open framebuffer %s: %w", devicePath, err)
	}

	var vinfo fbVarScreenInfo
	if err := ioctl(f.Fd(), fbiogetVScreenInfo, uintptr(unsafe.Pointer(&vinfo))); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("FBIOGET_VSCREENINFO: %w", err)
	}
	var finfo fbFixScreenInfo
	if err := ioctl(f.Fd(), fbiogetFScreenInfo, uintptr(unsafe.Pointer(&finfo))); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("FBIOGET_FSCREENINFO: %w", err)
	}

	mapLen := int(finfo.SmemLen)
	if mapLen <= 0 {
		mapLen = int(finfo.LineLength) * int(vinfo.YresVirtual)
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, mapLen, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("mmap %s (%d bytes): %w", devicePath, mapLen, err)
	}

	kd := &KindleDisplay{
		file:       f,
		mmapData:   data,
		width:      int(vinfo.Xres),
		height:     int(vinfo.Yres),
		lineLength: int(finfo.LineLength),
		bpp:        int(vinfo.BitsPerPixel),
		invertGray: vinfo.Grayscale == grayscale8BitInverted,
		markerSeq:  1,
	}
	return kd, nil
}

func (d *KindleDisplay) Width() int  { return d.width }
func (d *KindleDisplay) Height() int { return d.height }

func (d *KindleDisplay) Present(img *image.Gray, region image.Rectangle, mode RefreshMode) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if img == nil {
		return nil
	}
	bounds := image.Rect(0, 0, d.width, d.height)
	if region.Empty() {
		region = bounds
	} else {
		region = region.Intersect(bounds)
	}
	if region.Empty() {
		return nil
	}

	// Fallback mode using fbink/eips if ioctl failed previously
	if d.ioctlVariant == 3 {
		return d.presentViaCLI(img, mode)
	}

	// CRITICAL EPDC FENCE: always wait for the previous framebuffer scanout to finish
	// BEFORE overwriting mmapData, completely preventing old-frame / new-frame overlap!
	if d.lastMarker != 0 {
		if d.ioctlVariant == 1 {
			d.waitMarkerWario(d.lastMarker)
		} else if d.ioctlVariant == 2 {
			d.waitMarkerStd(d.lastMarker)
		}
		d.lastMarker = 0
	}

	srcBounds := img.Bounds()
	switch d.bpp {
	case 8:
		for y := region.Min.Y; y < region.Max.Y; y++ {
			if y >= srcBounds.Dy() {
				break
			}
			fbRow := y * d.lineLength
			srcRow := (y + srcBounds.Min.Y) * img.Stride
			maxX := region.Max.X
			if maxX > srcBounds.Dx() {
				maxX = srcBounds.Dx()
			}
			for x := region.Min.X; x < maxX; x++ {
				v := img.Pix[srcRow+x]
				if d.invertGray {
					v = 255 - v
				}
				d.mmapData[fbRow+x] = v
			}
		}
	case 16: // RGB565 fallback
		for y := region.Min.Y; y < region.Max.Y; y++ {
			if y >= srcBounds.Dy() {
				break
			}
			fbRow := y * d.lineLength
			srcRow := (y + srcBounds.Min.Y) * img.Stride
			maxX := region.Max.X
			if maxX > srcBounds.Dx() {
				maxX = srcBounds.Dx()
			}
			for x := region.Min.X; x < maxX; x++ {
				v := img.Pix[srcRow+x]
				rgb565 := uint16((uint16(v>>3) << 11) | (uint16(v>>2) << 5) | uint16(v>>3))
				off := fbRow + x*2
				d.mmapData[off] = byte(rgb565 & 0xFF)
				d.mmapData[off+1] = byte(rgb565 >> 8)
			}
		}
	case 32: // BGRA8888 fallback
		for y := region.Min.Y; y < region.Max.Y; y++ {
			if y >= srcBounds.Dy() {
				break
			}
			fbRow := y * d.lineLength
			srcRow := (y + srcBounds.Min.Y) * img.Stride
			maxX := region.Max.X
			if maxX > srcBounds.Dx() {
				maxX = srcBounds.Dx()
			}
			for x := region.Min.X; x < maxX; x++ {
				v := img.Pix[srcRow+x]
				off := fbRow + x*4
				d.mmapData[off] = v
				d.mmapData[off+1] = v
				d.mmapData[off+2] = v
				d.mmapData[off+3] = 0xFF
			}
		}
	default:
		return d.presentViaCLI(img, mode)
	}

	return d.triggerEPDCUpdate(region, mode)
}

func (d *KindleDisplay) triggerEPDCUpdate(region image.Rectangle, mode RefreshMode) error {
	// Match KPW3 Carta (Wario refresh_k51) waveforms:
	// - RefreshFast:  Carta REAGL (0x8) + FULL      -> silent no-flash crisp light-mode update
	// - RefreshGray:  GC16_FAST (0x3) + FULL        -> crisp 16-level gray UI update clearing all old pixels
	// - RefreshFull:  GC16 (0x2) + FULL             -> true flashing anti-ghosting full wipe
	// - RefreshNight: Carta GL16_INV (0xB) + PARTIAL -> dark-mode silent update with ZERO white flash!
	waveform := uint32(waveformModeREAGL)
	histBW := uint32(waveformModeREAGL)
	histGray := uint32(waveformModeREAGL)
	updateMode := uint32(updateModeFull)
	switch mode {
	case RefreshFast:
		waveform = waveformModeREAGL
		histBW = waveformModeREAGL
		histGray = waveformModeREAGL
		updateMode = updateModeFull
	case RefreshGray:
		waveform = waveformModeGC16Fast
		histBW = waveformModeDU
		histGray = waveformModeGC16Fast
		updateMode = updateModeFull
	case RefreshFull:
		waveform = waveformModeGC16
		histBW = waveformModeDU
		histGray = waveformModeGC16
		updateMode = updateModeFull
	case RefreshNight:
		waveform = waveformModeGL16Inv
		histBW = waveformModeDU
		histGray = waveformModeGL16Inv
		updateMode = updateModePartial
	}

	d.markerSeq++
	if d.markerSeq == 0 {
		d.markerSeq = 1
	}
	marker := d.markerSeq
	rect := mxcfbRect{
		Top:    uint32(region.Min.Y),
		Left:   uint32(region.Min.X),
		Width:  uint32(region.Dx()),
		Height: uint32(region.Dy()),
	}

	if d.ioctlVariant == 0 || d.ioctlVariant == 1 {
		u := mxcfbUpdateDataWario{
			UpdateRegion:         rect,
			WaveformMode:         waveform,
			UpdateMode:           updateMode,
			UpdateMarker:         marker,
			HistBWWaveformMode:   histBW,
			HistGrayWaveformMode: histGray,
			Temp:                 tempUseAuto,
			Flags:                0,
		}
		if err := ioctl(d.file.Fd(), mxcfbSendUpdateWario, uintptr(unsafe.Pointer(&u))); err == nil {
			d.ioctlVariant = 1
			d.lastMarker = marker
			d.waitMarkerWario(marker)
			d.lastMarker = 0
			return nil
		}
	}

	if d.ioctlVariant == 0 || d.ioctlVariant == 2 {
		stdWfm := waveform
		if stdWfm == waveformModeREAGL || stdWfm == waveformModeGC16Fast {
			stdWfm = waveformModeGC16
		}
		u := mxcfbUpdateDataStd{
			UpdateRegion: rect,
			WaveformMode: stdWfm,
			UpdateMode:   updateMode,
			UpdateMarker: marker,
			Temp:         tempUseAuto,
			Flags:        0,
		}
		if err := ioctl(d.file.Fd(), mxcfbSendUpdateStd, uintptr(unsafe.Pointer(&u))); err == nil {
			d.ioctlVariant = 2
			d.lastMarker = marker
			d.waitMarkerStd(marker)
			d.lastMarker = 0
			return nil
		}
	}

	// Last resort: use eips/fbink binary if kernel ioctl struct differs on another Kindle model
	d.ioctlVariant = 3
	if mode == RefreshFull {
		_ = exec.Command("eips", "-f", "").Run()
	} else {
		_ = exec.Command("eips", "").Run()
	}
	return nil
}

func (d *KindleDisplay) waitMarkerWario(marker uint32) {
	m := mxcfbUpdateMarkerData{UpdateMarker: marker}
	_ = ioctl(d.file.Fd(), mxcfbWaitCompleteWario, uintptr(unsafe.Pointer(&m)))
}

func (d *KindleDisplay) waitMarkerStd(marker uint32) {
	m := marker
	_ = ioctl(d.file.Fd(), mxcfbWaitCompleteStd, uintptr(unsafe.Pointer(&m)))
}

func (d *KindleDisplay) presentViaCLI(img *image.Gray, mode RefreshMode) error {
	tmp := "/tmp/inkos_frame.png"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	encErr := png.Encode(f, img)
	_ = f.Close()
	if encErr != nil {
		return encErr
	}
	if _, err := exec.LookPath("fbink"); err == nil {
		args := []string{"-q", "-g", "file=" + tmp}
		if mode == RefreshFull {
			args = append(args, "-f")
		}
		return exec.Command("fbink", args...).Run()
	}
	if mode == RefreshFull {
		return exec.Command("eips", "-f", "-g", tmp).Run()
	}
	return exec.Command("eips", "-g", tmp).Run()
}

func (d *KindleDisplay) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.mmapData != nil {
		_ = syscall.Munmap(d.mmapData)
		d.mmapData = nil
	}
	if d.file != nil {
		err := d.file.Close()
		d.file = nil
		return err
	}
	return nil
}

func ioctl(fd uintptr, req uintptr, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}
