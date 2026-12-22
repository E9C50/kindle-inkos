package hal

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"sync"
	"time"
)

// SimDisplay stores the latest 1072x1448 grayscale framebuffer for desktop preview & tests.
type SimDisplay struct {
	mu           sync.RWMutex
	width        int
	height       int
	frame        *image.Gray
	lastPNG      []byte
	lastMode     RefreshMode
	refreshCount int
	fullCount    int
	onPresent    func(pngBytes []byte, mode RefreshMode)
}

func NewSimDisplay(width, height int, onPresent func([]byte, RefreshMode)) *SimDisplay {
	return &SimDisplay{
		width:     width,
		height:    height,
		frame:     image.NewGray(image.Rect(0, 0, width, height)),
		onPresent: onPresent,
	}
}

func (d *SimDisplay) Width() int  { return d.width }
func (d *SimDisplay) Height() int { return d.height }

func (d *SimDisplay) Present(img *image.Gray, _ image.Rectangle, mode RefreshMode) error {
	if img == nil {
		return nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}

	d.mu.Lock()
	copy(d.frame.Pix, img.Pix)
	d.lastPNG = buf.Bytes()
	d.lastMode = mode
	d.refreshCount++
	if mode == RefreshFull {
		d.fullCount++
	}
	cb := d.onPresent
	pngCopy := append([]byte(nil), d.lastPNG...)
	d.mu.Unlock()

	if cb != nil {
		cb(pngCopy, mode)
	}
	return nil
}

func (d *SimDisplay) LatestPNG() ([]byte, RefreshMode, int, int) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]byte(nil), d.lastPNG...), d.lastMode, d.refreshCount, d.fullCount
}

func (d *SimDisplay) Close() error { return nil }

type SimInput struct {
	events chan InputEvent
}

func NewSimInput() *SimInput {
	return &SimInput{events: make(chan InputEvent, 64)}
}

func (i *SimInput) Events() <-chan InputEvent { return i.events }
func (i *SimInput) Pause()                    {}
func (i *SimInput) Resume()                   {}
func (i *SimInput) Close() error              { return nil }

func (i *SimInput) Inject(ev InputEvent) {
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	select {
	case i.events <- ev:
	default:
	}
}

type SimPower struct {
	mu         sync.Mutex
	percent    int
	charging   bool
	frontlight int
	sleeping   bool
}

func NewSimPower(defaultFL int) *SimPower {
	return &SimPower{percent: 87, charging: false, frontlight: defaultFL}
}

func (p *SimPower) Battery() BatteryStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return BatteryStatus{Percent: p.percent, Charging: p.charging, Voltage: 4080}
}

func (p *SimPower) Frontlight() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frontlight
}

func (p *SimPower) SetFrontlight(level int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if level < 0 {
		level = 0
	}
	if level > 24 {
		level = 24
	}
	p.frontlight = level
	return nil
}

func (p *SimPower) SuspendUntil(d time.Duration) error {
	p.mu.Lock()
	p.sleeping = true
	p.mu.Unlock()
	time.Sleep(d)
	p.mu.Lock()
	p.sleeping = false
	p.mu.Unlock()
	return nil
}

func (p *SimPower) Reboot() error {
	return fmt.Errorf("模拟器模式：真实 Kindle 上将安全重启设备")
}

func (p *SimPower) PowerOff() error {
	_ = p.SetFrontlight(0)
	return nil
}

type SimNetwork struct {
	mu       sync.Mutex
	airplane bool
	wifiOff  bool
}

func NewSimNetwork() *SimNetwork { return &SimNetwork{} }

func (n *SimNetwork) Status() WiFiStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.airplane || n.wifiOff {
		return WiFiStatus{Connected: false, SSID: "", IP: ""}
	}
	return WiFiStatus{Connected: true, SSID: "WiFi-5G", IP: "192.168.1.88", RSSI: -48}
}

func (n *SimNetwork) EnsureConnected(_ time.Duration) error {
	n.mu.Lock()
	n.airplane = false
	n.wifiOff = false
	n.mu.Unlock()
	return nil
}

func (n *SimNetwork) SetPowerSave(sleep bool) error {
	n.mu.Lock()
	n.wifiOff = sleep
	n.mu.Unlock()
	return nil
}

func (n *SimNetwork) AirplaneMode() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.airplane
}

func (n *SimNetwork) SetAirplaneMode(on bool) error {
	n.mu.Lock()
	n.airplane = on
	n.wifiOff = on
	n.mu.Unlock()
	return nil
}

type SimLauncher struct {
	OnLaunchKOReader func()
	OnRestoreAmazon  func()
	standaloneBoot   bool
}

func (l *SimLauncher) LaunchKOReader(scriptPath string) error {
	if l.OnLaunchKOReader != nil {
		l.OnLaunchKOReader()
		return nil
	}
	return fmt.Errorf("模拟器模式：在真实 Kindle 上将执行 %s 启动 KOReader（含微信读书 weread.koplugin）", scriptPath)
}

func (l *SimLauncher) RestoreAmazonFramework() error {
	if l.OnRestoreAmazon != nil {
		l.OnRestoreAmazon()
		return nil
	}
	return fmt.Errorf("模拟器模式：在真实 Kindle 上将恢复亚马逊原厂界面")
}

func (l *SimLauncher) EnterUSBStorageMode() error {
	return fmt.Errorf("USB 传书就绪：真实 Kindle 插入数据线即可直接导出磁盘（无需原厂界面）")
}

func (l *SimLauncher) StandaloneBootInstalled() bool {
	return l.standaloneBoot
}

func (l *SimLauncher) SetStandaloneBoot(enable bool) error {
	l.standaloneBoot = enable
	return nil
}

func NewSimSystem(width, height, defaultFL int, onPresent func([]byte, RefreshMode)) (*System, *SimDisplay, *SimInput, *SimLauncher) {
	disp := NewSimDisplay(width, height, onPresent)
	in := NewSimInput()
	pwr := NewSimPower(defaultFL)
	netw := NewSimNetwork()
	lnch := &SimLauncher{}
	return &System{
		Display:  disp,
		Input:    in,
		Power:    pwr,
		Network:  netw,
		Launcher: lnch,
	}, disp, in, lnch
}
