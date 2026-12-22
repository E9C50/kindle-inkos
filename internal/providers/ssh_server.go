package providers

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"kindle-inkos/internal/config"
)

// FetchServerViaSSH connects directly from Kindle over SSH to any Linux server
// and reads /proc + df metrics in ONE lightweight roundtrip — ZERO agent or
// third-party service required on the server!
func FetchServerViaSSH(ctx context.Context, sc config.ServerConfig, loc *time.Location) ServerMetric {
	host := strings.TrimSpace(sc.SSHHost)
	if host == "" {
		return ServerMetric{Name: sc.Name, Status: "offline", Err: "未配置 ssh_host", UpdatedAt: time.Now().In(loc)}
	}
	port := sc.SSHPort
	if port <= 0 {
		port = 22
	}
	diskPath := sc.SSHDiskPath
	if diskPath == "" {
		diskPath = "/"
	}

	cmd := fmt.Sprintf(
		`awk 'NR==1{print "CPU1",$2,$3,$4,$5,$6,$7,$8}' /proc/stat; `+
			`awk -F: 'NR>2 && $1!~/lo/{gsub(/^ +/,"",$2); split($2,a," "); rx+=a[1]; tx+=a[9]} END{printf "NET1 %%.0f %%.0f\n",rx,tx}' /proc/net/dev; `+
			`sleep 0.5; `+
			`awk 'NR==1{print "CPU2",$2,$3,$4,$5,$6,$7,$8}' /proc/stat; `+
			`awk -F: 'NR>2 && $1!~/lo/{gsub(/^ +/,"",$2); split($2,a," "); rx+=a[1]; tx+=a[9]} END{printf "NET2 %%.0f %%.0f\n",rx,tx}' /proc/net/dev; `+
			`awk '/^MemTotal:|^MemAvailable:|^MemFree:|^Buffers:|^Cached:/{print $1,$2}' /proc/meminfo; `+
			`echo "LOAD $(cat /proc/loadavg)"; `+
			`echo "UPTIME $(cut -d' ' -f1 /proc/uptime)"; `+
			`echo "DISK $(df -kP %q | awk 'NR==2{print $2,$3}')"; `+
			`echo "TEMP $(cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null || echo 0)"`,
		diskPath,
	)

	out, err := runSSHCommand(ctx, sc, cmd)
	if err != nil {
		return ServerMetric{
			Name:      sc.Name,
			Host:      fmt.Sprintf("%s:%d", host, port),
			Status:    "offline",
			UpdatedAt: time.Now().In(loc),
			Err:       truncateErr(err),
		}
	}

	return parseSSHMetricsOutput(sc.Name, fmt.Sprintf("%s:%d", host, port), out, loc)
}

func runSSHCommand(ctx context.Context, sc config.ServerConfig, command string) (string, error) {
	host := strings.TrimSpace(sc.SSHHost)
	port := sc.SSHPort
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(sc.SSHUser)
	if user == "" {
		user = "root"
	}

	var auths []ssh.AuthMethod
	if keyRaw := strings.TrimSpace(sc.SSHPrivateKey); keyRaw != "" {
		var keyBytes []byte
		if strings.Contains(keyRaw, "BEGIN") {
			keyBytes = []byte(keyRaw)
		} else if b, err := os.ReadFile(keyRaw); err == nil {
			keyBytes = b
		}
		if len(keyBytes) > 0 {
			if signer, err := ssh.ParsePrivateKey(keyBytes); err == nil {
				auths = append(auths, ssh.PublicKeys(signer))
			} else if sc.SSHPassword != "" {
				if signer2, err2 := ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(sc.SSHPassword)); err2 == nil {
					auths = append(auths, ssh.PublicKeys(signer2))
				}
			}
		}
	}
	if sc.SSHPassword != "" {
		auths = append(auths, ssh.Password(sc.SSHPassword))
		auths = append(auths, ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			ans := make([]string, len(questions))
			for i := range questions {
				ans[i] = sc.SSHPassword
			}
			return ans, nil
		}))
	}
	if len(auths) == 0 {
		return "", fmt.Errorf("未提供 SSH 密码或私钥")
	}

	dialTimeout := 8 * time.Second
	cmdTimeout := 18 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 {
			if rem < dialTimeout {
				dialTimeout = rem
			}
			if rem < cmdTimeout {
				cmdTimeout = rem
			}
		}
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := net.Dialer{Timeout: dialTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	_ = rawConn.SetDeadline(time.Now().Add(cmdTimeout))

	sshCfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         dialTimeout,
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return "", err
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()

	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	if err := sess.Run(command); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return stdout.String(), fmt.Errorf("%v: %s", err, errMsg)
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}

func parseSSHMetricsOutput(name, host, out string, loc *time.Location) ServerMetric {
	var (
		cpu1Tot, cpu1Idle uint64
		cpu2Tot, cpu2Idle uint64
		net1Rx, net1Tx    float64
		net2Rx, net2Tx    float64
		memTotKB          uint64
		memAvailKB        uint64
		memFreeKB         uint64
		buffersKB         uint64
		cachedKB          uint64
		load1, load5, l15 float64
		uptimeSec         int64
		diskTotKB         uint64
		diskUsedKB        uint64
		tempC             float64
	)

	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "CPU1":
			cpu1Tot, cpu1Idle = sumCPUFields(f[1:])
		case "CPU2":
			cpu2Tot, cpu2Idle = sumCPUFields(f[1:])
		case "NET1":
			if len(f) >= 3 {
				net1Rx, _ = strconv.ParseFloat(f[1], 64)
				net1Tx, _ = strconv.ParseFloat(f[2], 64)
			}
		case "NET2":
			if len(f) >= 3 {
				net2Rx, _ = strconv.ParseFloat(f[1], 64)
				net2Tx, _ = strconv.ParseFloat(f[2], 64)
			}
		case "MemTotal:":
			memTotKB, _ = strconv.ParseUint(f[1], 10, 64)
		case "MemAvailable:":
			memAvailKB, _ = strconv.ParseUint(f[1], 10, 64)
		case "MemFree:":
			memFreeKB, _ = strconv.ParseUint(f[1], 10, 64)
		case "Buffers:":
			buffersKB, _ = strconv.ParseUint(f[1], 10, 64)
		case "Cached:":
			cachedKB, _ = strconv.ParseUint(f[1], 10, 64)
		case "LOAD":
			if len(f) >= 4 {
				load1, _ = strconv.ParseFloat(f[1], 64)
				load5, _ = strconv.ParseFloat(f[2], 64)
				l15, _ = strconv.ParseFloat(f[3], 64)
			}
		case "UPTIME":
			v, _ := strconv.ParseFloat(f[1], 64)
			uptimeSec = int64(v)
		case "DISK":
			if len(f) >= 3 {
				diskTotKB, _ = strconv.ParseUint(f[1], 10, 64)
				diskUsedKB, _ = strconv.ParseUint(f[2], 10, 64)
			}
		case "TEMP":
			v, _ := strconv.ParseFloat(f[1], 64)
			if v > 1000 {
				v /= 1000.0
			}
			tempC = v
		}
	}

	cpuPct := 0.0
	if cpu2Tot > cpu1Tot {
		dTot := cpu2Tot - cpu1Tot
		dIdle := cpu2Idle - cpu1Idle
		if dTot > 0 && dTot >= dIdle {
			cpuPct = float64(dTot-dIdle) / float64(dTot) * 100.0
		}
	}

	if memAvailKB == 0 && memFreeKB > 0 {
		memAvailKB = memFreeKB + buffersKB + cachedKB
	}
	var memUsedKB uint64
	if memTotKB > memAvailKB {
		memUsedKB = memTotKB - memAvailKB
	}

	var rxKBps, txKBps float64
	if net2Rx >= net1Rx {
		rxKBps = (net2Rx - net1Rx) / 0.5 / 1024.0
	}
	if net2Tx >= net1Tx {
		txKBps = (net2Tx - net1Tx) / 0.5 / 1024.0
	}

	const gbFromKB = 1024.0 * 1024.0
	return ServerMetric{
		Name:        name,
		Host:        host + " (SSH)",
		Status:      "online",
		UptimeSec:   uptimeSec,
		CPUPct:      cpuPct,
		MemUsedGB:   float64(memUsedKB) / gbFromKB,
		MemTotalGB:  float64(memTotKB) / gbFromKB,
		DiskUsedGB:  float64(diskUsedKB) / gbFromKB,
		DiskTotalGB: float64(diskTotKB) / gbFromKB,
		Load1:       load1,
		Load5:       load5,
		Load15:      l15,
		NetRxKBps:   rxKBps,
		NetTxKBps:   txKBps,
		TempC:       tempC,
		UpdatedAt:   time.Now().In(loc),
	}
}

func sumCPUFields(fields []string) (uint64, uint64) {
	var total, idle uint64
	for i, s := range fields {
		v, _ := strconv.ParseUint(s, 10, 64)
		total += v
		if i == 3 || i == 4 { // idle + iowait
			idle += v
		}
	}
	return total, idle
}
