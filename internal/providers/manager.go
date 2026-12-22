package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"kindle-inkos/internal/config"
)

type Manager struct {
	mu     sync.RWMutex
	cfg    *config.Config
	client *http.Client
	loc    *time.Location
}

func NewManager(cfg *config.Config) *Manager {
	return &Manager{
		cfg:    cfg,
		client: NewHTTPClient(cfg.Network),
		loc:    cfg.Location(),
	}
}

func (m *Manager) UpdateConfig(cfg *config.Config) {
	m.mu.Lock()
	m.cfg = cfg
	m.client = NewHTTPClient(cfg.Network)
	m.loc = cfg.Location()
	m.mu.Unlock()
}

func (m *Manager) LoadCached() Snapshot {
	m.mu.RLock()
	cacheDir := m.cfg.Network.CacheDir
	m.mu.RUnlock()

	path := filepath.Join(cacheDir, "snapshot.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}
	}
	var snap Snapshot
	_ = json.Unmarshal(b, &snap)
	return snap
}

func (m *Manager) saveCache(cacheDir string, snap Snapshot) {
	if cacheDir == "" {
		return
	}
	_ = os.MkdirAll(cacheDir, 0755)
	if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(cacheDir, "snapshot.json"), b, 0644)
	}
}

// RefreshAll fetches all data sources over Wi-Fi supporting:
//   - "direct": 100% direct from Kindle (SSH servers, official DeepSeek/Codex APIs, ICS calendars, Open-Meteo)
//   - "hub":    Unified user-configured server bundle (/api/bundle) for servers + AI quotas + calendar
//   - "hybrid": Direct sources + optional user-configured hub server seamlessly merged
func (m *Manager) RefreshAll(ctx context.Context, prev Snapshot) Snapshot {
	m.mu.RLock()
	cfg := m.cfg
	client := m.client
	loc := m.loc
	m.mu.RUnlock()

	now := time.Now().In(loc)
	snap := Snapshot{
		SyncedAt: now,
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.Hub.Mode))
	if mode == "" {
		mode = "hybrid"
	}
	hasHub := strings.TrimSpace(cfg.Hub.BaseURL) != "" && (mode == "hub" || mode == "hybrid")

	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		calErr     string
		hubErr     string
		hubBundle  *HubBundle
		directEvs  []CalendarEvent
		directQs   []QuotaItem
		directSrvs []ServerMetric
	)

	// 1. Always fetch Weather directly over Wi-Fi
	wg.Add(1)
	go func() {
		defer wg.Done()
		w := FetchWeather(ctx, client, cfg.Weather, loc)
		mu.Lock()
		if w.Err != "" && prev.Weather.Condition != "" && prev.Weather.Err == "" {
			prev.Weather.Err = w.Err
			snap.Weather = prev.Weather
		} else {
			snap.Weather = w
		}
		mu.Unlock()
	}()

	// 2. Fetch Unified Hub Bundle if configured
	if hasHub {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := FetchHubBundle(ctx, client, cfg.Hub, loc)
			mu.Lock()
			if err != nil {
				hubErr = err.Error()
			} else {
				hubBundle = b
			}
			mu.Unlock()
		}()
	}

	// 3. Direct Calendar (ICS + local) unless strict hub-only calendar
	if !(mode == "hub" && hasHub && cfg.Hub.ProvideCalendar) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			evs, errStr := FetchCalendar(ctx, client, cfg.Calendar, now, loc)
			mu.Lock()
			directEvs = evs
			calErr = errStr
			mu.Unlock()
		}()
	}

	// 4. Direct Quotas (DeepSeek API, Codex direct, Antigravity SSH/JSON) unless strict hub-only quotas
	if !(mode == "hub" && hasHub && cfg.Hub.ProvideQuotas) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			qs := FetchQuotas(ctx, client, cfg.Quotas, cfg.Servers, loc)
			mu.Lock()
			directQs = qs
			mu.Unlock()
		}()
	}

	// 5. Direct Servers (SSH direct / inkos_json / nezha) unless strict hub-only servers
	if !(mode == "hub" && hasHub && cfg.Hub.ProvideServers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sv := FetchServers(ctx, client, cfg.Servers, loc)
			mu.Lock()
			directSrvs = sv
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Merge Calendar events
	mergedEvs := append([]CalendarEvent(nil), directEvs...)
	if hubBundle != nil && cfg.Hub.ProvideCalendar && len(hubBundle.Events) > 0 {
		mergedEvs = append(mergedEvs, hubBundle.Events...)
	}
	sort.Slice(mergedEvs, func(i, j int) bool {
		return mergedEvs[i].Start.Before(mergedEvs[j].Start)
	})
	if len(mergedEvs) == 0 && (calErr != "" || hubErr != "") && len(prev.Events) > 0 {
		snap.Events = prev.Events
	} else {
		snap.Events = mergedEvs
	}

	// Merge AI Quotas: hub real items override demo placeholders of the same ID
	if mode == "hub" && hubBundle != nil && cfg.Hub.ProvideQuotas && len(hubBundle.Quotas) > 0 {
		snap.Quotas = hubBundle.Quotas
	} else {
		snap.Quotas = mergeQuotas(directQs, hubBundle, cfg.Hub.ProvideQuotas)
	}

	// Merge Servers: hub real servers replace demo placeholders if direct servers are unconfigured
	if mode == "hub" && hubBundle != nil && cfg.Hub.ProvideServers && len(hubBundle.Servers) > 0 {
		snap.Servers = hubBundle.Servers
	} else if hubBundle != nil && cfg.Hub.ProvideServers && len(hubBundle.Servers) > 0 {
		allDemo := true
		for _, s := range directSrvs {
			if s.Status != "demo" {
				allDemo = false
				break
			}
		}
		if allDemo {
			snap.Servers = hubBundle.Servers
		} else {
			snap.Servers = append(directSrvs, hubBundle.Servers...)
		}
	} else {
		snap.Servers = directSrvs
	}

	if hubErr != "" {
		snap.LastError = "聚合服务器: " + hubErr
	} else if snap.Weather.Err != "" {
		snap.LastError = "天气: " + snap.Weather.Err
	} else if calErr != "" {
		snap.LastError = "日历: " + calErr
	}

	m.saveCache(cfg.Network.CacheDir, snap)
	return snap
}

func mergeQuotas(direct []QuotaItem, hub *HubBundle, useHub bool) []QuotaItem {
	if !useHub || hub == nil || len(hub.Quotas) == 0 {
		return direct
	}
	hubByID := map[string]QuotaItem{}
	for _, hq := range hub.Quotas {
		hubByID[strings.ToLower(hq.ID)] = hq
	}
	used := map[string]bool{}
	out := make([]QuotaItem, 0, len(direct)+len(hub.Quotas))
	for _, dq := range direct {
		key := strings.ToLower(dq.ID)
		if hq, ok := hubByID[key]; ok && (dq.Status == "demo" || dq.Status == "unconfigured") {
			out = append(out, hq)
			used[key] = true
		} else {
			out = append(out, dq)
			used[key] = true
		}
	}
	for _, hq := range hub.Quotas {
		key := strings.ToLower(hq.ID)
		if !used[key] {
			out = append(out, hq)
		}
	}
	return out
}
