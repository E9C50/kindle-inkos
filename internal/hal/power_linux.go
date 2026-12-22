//go:build linux

package hal

import (
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type KindlePower struct {
	frontlightPath string
	maxBrightness  int
	frontlightVal  int
}

func NewKindlePower(defaultFL int) *KindlePower {
	candidates := []string{
		"/sys/class/backlight/max77696-bl/brightness",
		"/sys/devices/system/fl_tps6116x/fl_tps6116x0/fl_intensity",
		"/sys/class/backlight/mxc_msp430.0/brightness",
	}
	flPath := ""
	maxBright := 4095
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			flPath = p
			maxPath := filepath.Join(filepath.Dir(p), "max_brightness")
			if mb, err := os.ReadFile(maxPath); err == nil {
				if v, err := strconv.Atoi(strings.TrimSpace(string(mb))); err == nil && v > 0 {
					maxBright = v
				}
			}
			break
		}
	}
	kp := &KindlePower{frontlightPath: flPath, maxBrightness: maxBright, frontlightVal: defaultFL}
	// Prevent Kindle stock powerd idle screensaver/suspend so lock-screen clock stays live
	_ = exec.Command("lipc-set-prop", "-i", "com.lab126.powerd", "preventScreenSaver", "1").Run()
	// Preserve current hardware brightness on startup unless user explicitly configured > 0 default
	if defaultFL > 0 {
		_ = kp.SetFrontlight(defaultFL)
	} else {
		kp.frontlightVal = kp.Frontlight()
	}
	return kp
}

func (p *KindlePower) Battery() BatteryStatus {
	st := BatteryStatus{Percent: -1}

	capPaths := []string{
		"/sys/devices/system/wario_battery/wario_battery0/battery_capacity",
		"/sys/class/power_supply/max77696-battery/capacity",
		"/sys/class/power_supply/battery/capacity",
	}
	for _, path := range capPaths {
		if b, err := os.ReadFile(path); err == nil {
			s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(b)), "%"))
			if v, err := strconv.Atoi(s); err == nil {
				st.Percent = v
				break
			}
		}
	}
	if st.Percent < 0 {
		if out, err := exec.Command("gasgauge-info", "-s").Output(); err == nil {
			s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(out)), "%"))
			if v, err := strconv.Atoi(s); err == nil {
				st.Percent = v
			}
		}
	}

	chgPaths := []string{
		"/sys/devices/system/wario_battery/wario_battery0/battery_charging",
		"/sys/class/power_supply/max77696-battery/status",
		"/sys/class/power_supply/battery/status",
	}
	for _, path := range chgPaths {
		if b, err := os.ReadFile(path); err == nil {
			s := strings.ToLower(strings.TrimSpace(string(b)))
			if s == "1" || strings.Contains(s, "charging") && !strings.Contains(s, "discharging") {
				st.Charging = true
			}
			break
		}
	}
	return st
}

func (p *KindlePower) Frontlight() int {
	// On KPW3, if raw sysfs LED brightness is 0, the frontlight is genuinely off
	if p.frontlightPath != "" {
		if b, err := os.ReadFile(p.frontlightPath); err == nil {
			if raw, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && raw == 0 {
				p.frontlightVal = 0
				return 0
			}
		}
	}
	// Query official Kindle powerd 0..24 perceptual scale via LIPC
	if out, err := exec.Command("lipc-get-prop", "-i", "com.lab126.powerd", "flIntensity").Output(); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && v >= 0 && v <= 24 {
			p.frontlightVal = v
			return v
		}
	}
	return p.frontlightVal
}

func (p *KindlePower) SetFrontlight(level int) error {
	if level < 0 {
		level = 0
	}
	if level > 24 {
		level = 24
	}
	p.frontlightVal = level

	// 1. Primary path on KPW3: Kindle powerd LIPC integer property maps 0..24 perceptual curve
	//    to max77696-bl's 0..4095 hardware DAC properly!
	lipcErr := exec.Command("lipc-set-prop", "-i", "com.lab126.powerd", "flIntensity", strconv.Itoa(level)).Run()

	// 2. On KPW3 (!canTurnFrontlightOff), powerd flIntensity=0 still leaves LED dimly lit;
	//    explicitly write 0 to sysfs to truly turn off the frontlight!
	if level == 0 && p.frontlightPath != "" {
		_ = os.WriteFile(p.frontlightPath, []byte("0\n"), 0644)
		return nil
	}

	if lipcErr == nil {
		return nil
	}
	log.Printf("[Power] lipc flIntensity=%d failed (%v), using scaled sysfs fallback (max=%d)", level, lipcErr, p.maxBrightness)

	// 3. Direct sysfs fallback scaled to real max_brightness (e.g. 4095 on max77696-bl)
	if p.frontlightPath == "" {
		return lipcErr
	}
	maxB := p.maxBrightness
	if maxB <= 0 {
		maxB = 4095
	}
	rawVal := int(math.Round(math.Pow(float64(level)/24.0, 2.0) * float64(maxB)))
	if level > 0 && rawVal < 20 {
		rawVal = 20
	}
	return os.WriteFile(p.frontlightPath, []byte(strconv.Itoa(rawVal)+"\n"), 0644)
}

func (p *KindlePower) SuspendUntil(d time.Duration) error {
	secs := int64(d.Seconds())
	if secs < 10 {
		secs = 10
	}
	prevFL := p.Frontlight()
	_ = p.SetFrontlight(0)

	// Prefer rtc1 on KPW3 (wario), fallback to rtc0
	rtcPaths := []string{"/sys/class/rtc/rtc1/wakealarm", "/sys/class/rtc/rtc0/wakealarm"}
	wakeSet := false
	for _, rtcPath := range rtcPaths {
		if _, err := os.Stat(rtcPath); err != nil {
			continue
		}
		_ = os.WriteFile(rtcPath, []byte("0\n"), 0644)
		wakeEpoch := time.Now().Unix() + secs
		if err := os.WriteFile(rtcPath, []byte(fmt.Sprintf("%d\n", wakeEpoch)), 0644); err == nil {
			wakeSet = true
			break
		}
	}

	if wakeSet {
		// Sync filesystems and suspend to RAM (deep sleep: ~0% CPU drain)
		_ = exec.Command("sync").Run()
		if err := os.WriteFile("/sys/power/state", []byte("mem\n"), 0644); err == nil {
			_ = p.SetFrontlight(prevFL)
			return nil
		}
	}

	// Fallback: rtcwake CLI if available
	if _, err := exec.LookPath("rtcwake"); err == nil {
		for _, dev := range []string{"rtc1", "rtc0"} {
			if err := exec.Command("rtcwake", "-d", dev, "-m", "mem", "-s", strconv.FormatInt(secs, 10)).Run(); err == nil {
				_ = p.SetFrontlight(prevFL)
				return nil
			}
		}
	}

	// Fallback if powerd controls suspend or non-root environment
	time.Sleep(d)
	_ = p.SetFrontlight(prevFL)
	return nil
}

func (p *KindlePower) Reboot() error {
	_ = exec.Command("sync").Run()
	if err := exec.Command("/sbin/reboot").Run(); err != nil {
		return exec.Command("reboot").Run()
	}
	return nil
}

func (p *KindlePower) PowerOff() error {
	_ = p.SetFrontlight(0)
	_ = exec.Command("sync").Run()
	if err := exec.Command("/sbin/poweroff").Run(); err != nil {
		if err2 := exec.Command("poweroff").Run(); err2 != nil {
			return exec.Command("halt", "-p").Run()
		}
	}
	return nil
}

type KindleNetwork struct {
	airplane bool
}

func NewKindleNetwork() *KindleNetwork {
	// Never permanently lock into Airplane Mode on boot even if wirelessEnable was 0
	// during early boot or after an earlier session; user can toggle Airplane Mode in Control Center.
	return &KindleNetwork{airplane: false}
}

func (n *KindleNetwork) AirplaneMode() bool {
	return n.airplane
}

func (n *KindleNetwork) SetAirplaneMode(on bool) error {
	n.airplane = on
	return n.SetPowerSave(on)
}

func (n *KindleNetwork) Status() WiFiStatus {
	st := WiFiStatus{}
	ifaces, err := net.Interfaces()
	if err == nil {
		bestScore := -1
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
					continue
				}
				// Strongly prefer wlan0 / Wi-Fi over Kindle's usb0 (192.168.15.244)
				name := strings.ToLower(iface.Name)
				score := 10
				if strings.HasPrefix(name, "wlan") || strings.HasPrefix(name, "wl") {
					score = 100
				} else if strings.HasPrefix(name, "usb") {
					score = 1
				}
				if score > bestScore {
					bestScore = score
					st.Connected = true
					st.IP = ip4.String()
				}
			}
		}
	}
	if out, err := exec.Command("iwgetid", "-r").Output(); err == nil {
		st.SSID = strings.TrimSpace(string(out))
	}
	return st
}

func (n *KindleNetwork) hasLiveWiFiAndDNS() bool {
	st := n.Status()
	if !st.Connected {
		return false
	}
	// Do not confuse Kindle USBNet (192.168.15.x) with real Wi-Fi
	if st.SSID == "" && strings.HasPrefix(st.IP, "192.168.15.") {
		return false
	}
	// Wait until DHCP/wifid populates /etc/resolv.conf with a nameserver
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		if strings.Contains(string(b), "nameserver") {
			return true
		}
	}
	return false
}

func (n *KindleNetwork) EnsureConnected(timeout time.Duration) error {
	if n.hasLiveWiFiAndDNS() {
		return nil
	}
	// Wake Kindle Wi-Fi via integer LIPC properties (-i required on KPW3)
	_ = exec.Command("lipc-set-prop", "-i", "com.lab126.cmd", "wirelessEnable", "1").Run()
	_ = exec.Command("lipc-set-prop", "-i", "com.lab126.wifid", "enable", "1").Run()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if n.hasLiveWiFiAndDNS() {
			st := n.Status()
			log.Printf("[Net] Wi-Fi ready: ip=%s ssid=%s", st.IP, st.SSID)
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	if st := n.Status(); st.Connected {
		log.Printf("[Net] Wi-Fi connected (DNS fallback): ip=%s ssid=%s", st.IP, st.SSID)
		return nil
	}
	log.Printf("[Net] Wi-Fi connect timeout after %s", timeout)
	return fmt.Errorf("wifi connect timeout after %s", timeout)
}

func (n *KindleNetwork) SetPowerSave(sleep bool) error {
	if sleep {
		_ = exec.Command("lipc-set-prop", "-i", "com.lab126.wifid", "enable", "0").Run()
		_ = exec.Command("lipc-set-prop", "-i", "com.lab126.cmd", "wirelessEnable", "0").Run()
	} else {
		_ = exec.Command("lipc-set-prop", "-i", "com.lab126.cmd", "wirelessEnable", "1").Run()
		_ = exec.Command("lipc-set-prop", "-i", "com.lab126.wifid", "enable", "1").Run()
	}
	return nil
}

type KindleLauncher struct {
	input Input
}

func NewKindleLauncher(in Input) *KindleLauncher {
	return &KindleLauncher{input: in}
}

func (l *KindleLauncher) LaunchKOReader(scriptPath string) error {
	if scriptPath == "" {
		scriptPath = "/mnt/us/koreader/koreader.sh"
	}
	if _, err := os.Stat(scriptPath); err != nil {
		return fmt.Errorf("未找到 KOReader 启动脚本: %s", scriptPath)
	}
	if l.input != nil {
		l.input.Pause()
		defer l.input.Resume()
	}
	cmd := exec.Command("/bin/sh", scriptPath, "--asap")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (l *KindleLauncher) RestoreAmazonFramework() error {
	if l.input != nil {
		l.input.Pause()
	}
	_ = exec.Command("lipc-set-prop", "-i", "com.lab126.powerd", "preventScreenSaver", "0").Run()
	_ = exec.Command("initctl", "emit", "inkos_start_stock_ui").Run()
	_ = exec.Command("start", "lab126_gui").Run()
	_ = exec.Command("start", "framework").Run()
	os.Exit(0)
	return nil
}

// EnterUSBStorageMode ensures Kindle's native volumd daemon is active so plugging USB
// exports /mnt/us as a standard USB flash drive even without Amazon's Java UI running.
func (l *KindleLauncher) EnterUSBStorageMode() error {
	_ = exec.Command("sync").Run()
	_ = exec.Command("start", "volumd").Run()
	_ = exec.Command("lipc-set-prop", "-i", "com.lab126.volumd", "usbExport", "1").Run()
	return nil
}

func (l *KindleLauncher) StandaloneBootInstalled() bool {
	_, err := os.Stat("/etc/upstart/kindle-inkos-standalone.conf")
	return err == nil
}

func (l *KindleLauncher) SetStandaloneBoot(enable bool) error {
	script := "/mnt/us/inkos/install_standalone_boot.sh"
	if !enable {
		script = "/mnt/us/inkos/uninstall_standalone_boot.sh"
	}
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("未找到引导脚本: %s", script)
	}
	out, err := exec.Command("/bin/sh", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("执行失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func OpenRealSystem(defaultFL int) (*System, error) {
	disp, err := OpenKindleDisplay("/dev/fb0")
	if err != nil {
		return nil, err
	}
	in := OpenKindleInput(disp.Width(), disp.Height())
	pwr := NewKindlePower(defaultFL)
	netw := NewKindleNetwork()
	lnch := NewKindleLauncher(in)
	return &System{
		Display:  disp,
		Input:    in,
		Power:    pwr,
		Network:  netw,
		Launcher: lnch,
	}, nil
}
