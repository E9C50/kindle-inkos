package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kindle-inkos/internal/config"
)

func FetchServers(ctx context.Context, client *http.Client, cfgs []config.ServerConfig, loc *time.Location) []ServerMetric {
	out := make([]ServerMetric, 0, len(cfgs))
	for idx, sc := range cfgs {
		proto := strings.ToLower(strings.TrimSpace(sc.Protocol))
		if proto == "ssh" {
			if strings.TrimSpace(sc.SSHHost) == "" {
				out = append(out, demoServer(idx, sc, loc))
				continue
			}
			out = append(out, FetchServerViaSSH(ctx, sc, loc))
			continue
		}
		if strings.TrimSpace(sc.URL) == "" {
			out = append(out, demoServer(idx, sc, loc))
			continue
		}
		switch proto {
		case "nezha":
			out = append(out, fetchNezhaServer(ctx, client, sc, loc)...)
		default:
			out = append(out, fetchInkOSServer(ctx, client, sc, loc))
		}
	}
	return out
}

func fetchInkOSServer(ctx context.Context, client *http.Client, sc config.ServerConfig, loc *time.Location) ServerMetric {
	headers := map[string]string{}
	for k, v := range sc.Headers {
		headers[k] = v
	}
	if sc.BearerToken != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(sc.BearerToken)
	}

	body, err := doGet(ctx, client, sc.URL, headers)
	if err != nil {
		return ServerMetric{
			Name:      sc.Name,
			Host:      sc.HostHint,
			Status:    "offline",
			UpdatedAt: time.Now().In(loc),
			Err:       truncateErr(err),
		}
	}

	var m ServerMetric
	if err := json.Unmarshal(body, &m); err != nil {
		return ServerMetric{
			Name:      sc.Name,
			Host:      sc.HostHint,
			Status:    "error",
			UpdatedAt: time.Now().In(loc),
			Err:       truncateErr(err),
		}
	}
	if m.Name == "" {
		m.Name = sc.Name
	}
	if m.Host == "" {
		m.Host = sc.HostHint
	}
	if m.Status == "" {
		m.Status = "online"
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = time.Now().In(loc)
	}
	return m
}

// Adapter for Nezha Dashboard public/token server status JSON API
func fetchNezhaServer(ctx context.Context, client *http.Client, sc config.ServerConfig, loc *time.Location) []ServerMetric {
	headers := map[string]string{}
	for k, v := range sc.Headers {
		headers[k] = v
	}
	if sc.BearerToken != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(sc.BearerToken)
	}
	body, err := doGet(ctx, client, sc.URL, headers)
	if err != nil {
		return []ServerMetric{{
			Name:      sc.Name,
			Status:    "offline",
			UpdatedAt: time.Now().In(loc),
			Err:       truncateErr(err),
		}}
	}
	var resp struct {
		Result []struct {
			Name string `json:"name"`
			Host struct {
				MemTotal  uint64 `json:"MemTotal"`
				DiskTotal uint64 `json:"DiskTotal"`
			} `json:"host"`
			Status struct {
				CPU          float64 `json:"CPU"`
				MemUsed      uint64  `json:"MemUsed"`
				DiskUsed     uint64  `json:"DiskUsed"`
				Load1        float64 `json:"Load1"`
				Load5        float64 `json:"Load5"`
				Load15       float64 `json:"Load15"`
				NetInSpeed   uint64  `json:"NetInSpeed"`
				NetOutSpeed  uint64  `json:"NetOutSpeed"`
				Uptime       uint64  `json:"Uptime"`
			} `json:"status"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || len(resp.Result) == 0 {
		return []ServerMetric{{
			Name:      sc.Name,
			Status:    "error",
			UpdatedAt: time.Now().In(loc),
			Err:       "哪吒 API 解析失败",
		}}
	}
	const gb = 1024 * 1024 * 1024
	out := make([]ServerMetric, 0, len(resp.Result))
	for _, r := range resp.Result {
		out = append(out, ServerMetric{
			Name:        r.Name,
			Host:        "Nezha",
			Status:      "online",
			UptimeSec:   int64(r.Status.Uptime),
			CPUPct:      r.Status.CPU,
			MemUsedGB:   float64(r.Status.MemUsed) / gb,
			MemTotalGB:  float64(r.Host.MemTotal) / gb,
			DiskUsedGB:  float64(r.Status.DiskUsed) / gb,
			DiskTotalGB: float64(r.Host.DiskTotal) / gb,
			Load1:       r.Status.Load1,
			Load5:       r.Status.Load5,
			Load15:      r.Status.Load15,
			NetRxKBps:   float64(r.Status.NetInSpeed) / 1024,
			NetTxKBps:   float64(r.Status.NetOutSpeed) / 1024,
			UpdatedAt:   time.Now().In(loc),
		})
	}
	return out
}

func demoServer(idx int, sc config.ServerConfig, loc *time.Location) ServerMetric {
	if idx%2 == 0 {
		return ServerMetric{
			Name:        sc.Name,
			Host:        firstNonEmpty(sc.HostHint, "10.0.0.10 · 示例"),
			Status:      "demo",
			UptimeSec:   42*86400 + 7*3600,
			CPUPct:      23.5,
			MemUsedGB:   5.4,
			MemTotalGB:  16.0,
			DiskUsedGB:  68.0,
			DiskTotalGB: 200.0,
			Load1:       0.42,
			Load5:       0.38,
			Load15:      0.31,
			NetRxKBps:   412,
			NetTxKBps:   128,
			TempC:       44,
			UpdatedAt:   time.Now().In(loc),
		}
	}
	return ServerMetric{
		Name:        sc.Name,
		Host:        firstNonEmpty(sc.HostHint, "hk-edge · 示例"),
		Status:      "demo",
		UptimeSec:   18*86400 + 14*3600,
		CPUPct:      11.2,
		MemUsedGB:   1.9,
		MemTotalGB:  4.0,
		DiskUsedGB:  24.5,
		DiskTotalGB: 80.0,
		Load1:       0.18,
		Load5:       0.21,
		Load15:      0.19,
		NetRxKBps:   890,
		NetTxKBps:   640,
		TempC:       39,
		UpdatedAt:   time.Now().In(loc),
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func FormatUptime(sec int64) string {
	if sec <= 0 {
		return "--"
	}
	days := sec / 86400
	hours := (sec % 86400) / 3600
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	mins := (sec % 3600) / 60
	return fmt.Sprintf("%dh %dm", hours, mins)
}
