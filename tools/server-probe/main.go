//go:build linux

// Optional zero-dependency Linux server probe (~2-3 MB RAM) for KindleInkOS.
// Deploy on your own Linux server (NOT your PC):
//   ./server-probe -listen :9109 -token YOUR_SECRET -name "主服务器" -quotas-dir ./quotas
// Endpoints:
//   GET /metrics.json            -> inkos_json server performance metrics
//   GET /quotas/<name>.json      -> serves static/updated JSON files (e.g. codex.json, antigravity.json)
//   PUT /quotas/<name>.json      -> optional authenticated push endpoint to update quota snapshots
package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Metrics struct {
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Status      string    `json:"status"`
	UptimeSec   int64     `json:"uptime_sec"`
	CPUPct      float64   `json:"cpu_pct"`
	MemUsedGB   float64   `json:"mem_used_gb"`
	MemTotalGB  float64   `json:"mem_total_gb"`
	DiskUsedGB  float64   `json:"disk_used_gb"`
	DiskTotalGB float64   `json:"disk_total_gb"`
	Load1       float64   `json:"load_1m"`
	Load5       float64   `json:"load_5m"`
	Load15      float64   `json:"load_15m"`
	NetRxKBps   float64   `json:"net_rx_kbps"`
	NetTxKBps   float64   `json:"net_tx_kbps"`
	TempC       float64   `json:"temp_c,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type sampler struct {
	mu       sync.Mutex
	prevCPU  [2]uint64
	prevNet  [2]uint64
	prevTime time.Time
	latest   Metrics
	name     string
	host     string
	diskPath string
}

func (s *sampler) loop() {
	s.sample()
	tk := time.NewTicker(3 * time.Second)
	for range tk.C {
		s.sample()
	}
}

func (s *sampler) sample() {
	now := time.Now()
	cpuTot, cpuIdle := readCPU()
	rx, tx := readNet()
	memTot, memUsed := readMemGB()
	diskTot, diskUsed := readDiskGB(s.diskPath)
	l1, l5, l15 := readLoad()
	up := readUptime()
	temp := readTempC()

	s.mu.Lock()
	defer s.mu.Unlock()
	cpuPct := 0.0
	var rxKB, txKB float64
	if !s.prevTime.IsZero() {
		dt := now.Sub(s.prevTime).Seconds()
		if dt > 0 {
			dTot := cpuTot - s.prevCPU[0]
			dIdle := cpuIdle - s.prevCPU[1]
			if dTot > 0 {
				cpuPct = float64(dTot-dIdle) / float64(dTot) * 100.0
			}
			if rx >= s.prevNet[0] {
				rxKB = float64(rx-s.prevNet[0]) / dt / 1024.0
			}
			if tx >= s.prevNet[1] {
				txKB = float64(tx-s.prevNet[1]) / dt / 1024.0
			}
		}
	}
	s.prevCPU = [2]uint64{cpuTot, cpuIdle}
	s.prevNet = [2]uint64{rx, tx}
	s.prevTime = now
	s.latest = Metrics{
		Name:        s.name,
		Host:        s.host,
		Status:      "online",
		UptimeSec:   up,
		CPUPct:      cpuPct,
		MemUsedGB:   memUsed,
		MemTotalGB:  memTot,
		DiskUsedGB:  diskUsed,
		DiskTotalGB: diskTot,
		Load1:       l1,
		Load5:       l5,
		Load15:      l15,
		NetRxKBps:   rxKB,
		NetTxKBps:   txKB,
		TempC:       temp,
		UpdatedAt:   now,
	}
}

func main() {
	listen := flag.String("listen", ":9109", "listen address")
	token := flag.String("token", "", "optional Bearer token for auth")
	name := flag.String("name", "Linux Server", "display name")
	diskPath := flag.String("disk", "/", "mount path for disk metrics")
	quotasDir := flag.String("quotas-dir", "./quotas", "directory for /quotas/<name>.json files")
	calendarFile := flag.String("calendar-file", "./calendar.ics", "optional .ics or .json file for /api/bundle")
	flag.Parse()

	host, _ := os.Hostname()
	sm := &sampler{name: *name, host: host, diskPath: *diskPath}
	go sm.loop()

	authOK := func(r *http.Request) bool {
		if *token == "" {
			return true
		}
		return r.Header.Get("Authorization") == "Bearer "+*token
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/bundle", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sm.mu.Lock()
		m := sm.latest
		sm.mu.Unlock()

		bundle := map[string]any{
			"servers":    []Metrics{m},
			"updated_at": time.Now(),
		}

		// Load any *.json files from quotasDir into bundle.quotas
		if entries, err := os.ReadDir(*quotasDir); err == nil {
			var qList []json.RawMessage
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
					if data, err := os.ReadFile(filepath.Join(*quotasDir, e.Name())); err == nil && json.Valid(data) {
						qList = append(qList, json.RawMessage(data))
					}
				}
			}
			if len(qList) > 0 {
				bundle["quotas"] = qList
			}
		}

		// Load optional calendar.ics or calendar.json
		if *calendarFile != "" {
			if data, err := os.ReadFile(*calendarFile); err == nil {
				if strings.HasSuffix(strings.ToLower(*calendarFile), ".json") && json.Valid(data) {
					bundle["events"] = json.RawMessage(data)
				} else {
					bundle["calendar_ics"] = string(data)
				}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(bundle)
	})

	mux.HandleFunc("/metrics.json", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sm.mu.Lock()
		m := sm.latest
		sm.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
	})

	mux.HandleFunc("/quotas/", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		base := filepath.Base(strings.TrimPrefix(r.URL.Path, "/quotas/"))
		if !strings.HasSuffix(base, ".json") || strings.Contains(base, "..") {
			http.Error(w, "invalid quota file", http.StatusBadRequest)
			return
		}
		full := filepath.Join(*quotasDir, base)
		switch r.Method {
		case http.MethodGet:
			data, err := os.ReadFile(full)
			if err != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		case http.MethodPut, http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
			if err != nil || !json.Valid(body) {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			_ = os.MkdirAll(*quotasDir, 0755)
			if err := os.WriteFile(full, body, 0644); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	log.Printf("KindleInkOS server-probe listening on %s", *listen)
	log.Fatal(http.ListenAndServe(*listen, mux))
}

func readCPU() (uint64, uint64) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	line := strings.SplitN(string(b), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return 0, 0
	}
	var total, idle uint64
	for i := 1; i < len(fields); i++ {
		v, _ := strconv.ParseUint(fields[i], 10, 64)
		total += v
		if i == 4 || i == 5 { // idle + iowait
			idle += v
		}
	}
	return total, idle
}

func readMemGB() (float64, float64) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	var totKB, availKB uint64
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			totKB = v
		case "MemAvailable:":
			availKB = v
		}
	}
	const gb = 1024.0 * 1024.0
	return float64(totKB) / gb, float64(totKB-availKB) / gb
}

func readDiskGB(path string) (float64, float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	const gb = 1024.0 * 1024.0 * 1024.0
	tot := float64(st.Blocks) * float64(st.Bsize) / gb
	free := float64(st.Bavail) * float64(st.Bsize) / gb
	return tot, tot - free
}

func readLoad() (float64, float64, float64) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, 0, 0
	}
	l1, _ := strconv.ParseFloat(f[0], 64)
	l5, _ := strconv.ParseFloat(f[1], 64)
	l15, _ := strconv.ParseFloat(f[2], 64)
	return l1, l5, l15
}

func readUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

func readNet() (uint64, uint64) {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	var rx, tx uint64
	for _, line := range strings.Split(string(b), "\n")[2:] {
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "lo" {
			continue
		}
		f := strings.Fields(line[idx+1:])
		if len(f) >= 9 {
			r, _ := strconv.ParseUint(f[0], 10, 64)
			t, _ := strconv.ParseUint(f[8], 10, 64)
			rx += r
			tx += t
		}
	}
	return rx, tx
}

func readTempC() float64 {
	b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp")
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if v > 1000 {
		v /= 1000.0
	}
	return v
}
