package hal

import (
	"image"
	"time"
)

type RefreshMode int

const (
	RefreshFast RefreshMode = iota // DU waveform + partial update (fast, crisp B&W)
	RefreshGray                    // GC16 waveform + partial update (16-level gray, minimal flash)
	RefreshFull                    // GC16 waveform + full update (anti-ghosting clean flash)
)

func (m RefreshMode) String() string {
	switch m {
	case RefreshFast:
		return "FAST(DU)"
	case RefreshGray:
		return "GRAY(GC16)"
	case RefreshFull:
		return "FULL(GC16)"
	default:
		return "UNKNOWN"
	}
}

type EventType int

const (
	EventTap EventType = iota
	EventLongPress
	EventSwipeLeft
	EventSwipeRight
	EventSwipeUp
	EventSwipeDown
	EventPowerKey
	EventLidClose
	EventLidOpen
)

type InputEvent struct {
	Type EventType
	X    int
	Y    int
	Time time.Time
}

type BatteryStatus struct {
	Percent  int
	Charging bool
	Voltage  int // mV if available
}

type WiFiStatus struct {
	Connected bool
	SSID      string
	IP        string
	RSSI      int
}

type Display interface {
	Width() int
	Height() int
	Present(img *image.Gray, region image.Rectangle, mode RefreshMode) error
	Close() error
}

type Input interface {
	Events() <-chan InputEvent
	Pause()
	Resume()
	Close() error
}

type Power interface {
	Battery() BatteryStatus
	Frontlight() int
	SetFrontlight(level int) error // 0..24 on KPW3
	SuspendUntil(d time.Duration) error
}

type Network interface {
	Status() WiFiStatus
	EnsureConnected(timeout time.Duration) error
	SetPowerSave(sleep bool) error
	AirplaneMode() bool
	SetAirplaneMode(on bool) error
}

type Launcher interface {
	LaunchKOReader(scriptPath string) error
	RestoreAmazonFramework() error
	EnterUSBStorageMode() error
	StandaloneBootInstalled() bool
	SetStandaloneBoot(enable bool) error
}

type System struct {
	Display  Display
	Input    Input
	Power    Power
	Network  Network
	Launcher Launcher
}

func (s *System) Close() {
	if s.Input != nil {
		_ = s.Input.Close()
	}
	if s.Display != nil {
		_ = s.Display.Close()
	}
}
