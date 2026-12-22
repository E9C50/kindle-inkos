package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kindle-inkos/internal/config"
)

func TestParseICS(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	ics := "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"BEGIN:VEVENT\r\n" +
		"SUMMARY:每日站会与\r\n 进度同步\r\n" +
		"DTSTART:20261222T093000\r\n" +
		"DTEND:20261222T100000\r\n" +
		"LOCATION:Zoom\\, Room 1\r\n" +
		"RRULE:FREQ=DAILY;COUNT=3\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:VEVENT\r\n" +
		"SUMMARY:全天假期\r\n" +
		"DTSTART;VALUE=DATE:20261223\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"

	winStart := time.Date(2026, 12, 22, 0, 0, 0, 0, loc)
	winEnd := time.Date(2026, 12, 28, 0, 0, 0, 0, loc)
	evs := ParseICS(ics, winStart, winEnd, loc)
	if len(evs) != 4 {
		t.Fatalf("expected 4 events (3 daily + 1 all-day), got %d", len(evs))
	}
	if evs[0].Title != "每日站会与进度同步" {
		t.Fatalf("unexpected folded title: %q", evs[0].Title)
	}
	if evs[0].Location != "Zoom, Room 1" {
		t.Fatalf("unexpected unescaped location: %q", evs[0].Location)
	}
	if !evs[3].AllDay || evs[3].Title != "全天假期" {
		t.Fatalf("expected all-day event, got %+v", evs[3])
	}
}

func TestDeepSeekCodexWhamHubAndServerProtocols(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/user/balance", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.50","granted_balance":"2.50","topped_up_balance":"40.00"}]}`))
	})
	mux.HandleFunc("/wham/usage", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer oauth-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":18,"reset_after_seconds":9600},"secondary_window":{"used_percent":9,"reset_after_seconds":345600}}}`))
	})
	mux.HandleFunc("/antigravity.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"label":"Antigravity","plan":"AI Pro","primary_value":"88%","remaining_pct":88,"five_hour_pct":88,"five_hour_reset":"4h后","weekly_pct":92,"weekly_reset":"5天后","buckets":[{"name":"Gemini 统一额度","five_hour_pct":88,"five_hour_reset":"4h后","weekly_pct":92,"weekly_reset":"5天后"}]}`))
	})
	mux.HandleFunc("/metrics.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"Prod-1","host":"10.0.0.1","status":"online","uptime_sec":90000,"cpu_pct":18.5,"mem_used_gb":4.0,"mem_total_gb":16.0,"disk_used_gb":50.0,"disk_total_gb":100.0,"load_1m":0.25}`))
	})
	mux.HandleFunc("/api/bundle", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"servers":[{"name":"Hub-Node","status":"online","cpu_pct":12.5,"mem_used_gb":2,"mem_total_gb":8}],"quotas":[{"id":"antigravity","label":"Antigravity","primary_value":"90%","remaining_pct":90}],"events":[{"title":"Hub Meeting","start":"2026-12-22T21:00:00+08:00","end":"2026-12-22T22:00:00+08:00"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	loc := time.FixedZone("CST", 8*3600)
	ctx := context.Background()
	client := srv.Client()

	qCfg := config.QuotasConfig{
		DeepSeek: config.QuotaProviderConfig{
			Enabled:   true,
			Mode:      "deepseek_api",
			Label:     "DeepSeek",
			APIURL:    srv.URL + "/user/balance",
			APIKey:    "sk-test",
			BudgetCNY: 100,
		},
		Codex: config.QuotaProviderConfig{
			Enabled:     true,
			Mode:        "codex_wham",
			Label:       "Codex",
			APIURL:      srv.URL + "/wham/usage",
			BearerToken: "oauth-tok",
		},
		Antigravity: config.QuotaProviderConfig{
			Enabled: true,
			Mode:    "json_url",
			Label:   "Antigravity",
			APIURL:  srv.URL + "/antigravity.json",
		},
	}
	quotas := FetchQuotas(ctx, client, qCfg, nil, loc)
	if len(quotas) != 3 {
		t.Fatalf("expected 3 quotas, got %d", len(quotas))
	}
	if quotas[0].PrimaryValue != "¥42.50" || quotas[0].Status != "ok" {
		t.Fatalf("unexpected DeepSeek quota: %+v", quotas[0])
	}
	if quotas[1].PrimaryValue != "82%" || quotas[1].WeeklyPct == nil || *quotas[1].WeeklyPct != 91 {
		t.Fatalf("unexpected Codex wham quota: %+v", quotas[1])
	}
	if quotas[2].PrimaryValue != "88%" || len(quotas[2].Buckets) != 1 {
		t.Fatalf("unexpected Antigravity quota: %+v", quotas[2])
	}

	servers := FetchServers(ctx, client, []config.ServerConfig{{
		Name:     "Prod-1",
		Protocol: "inkos_json",
		URL:      srv.URL + "/metrics.json",
	}}, loc)
	if len(servers) != 1 || servers[0].Status != "online" || servers[0].MemPct() != 25.0 {
		t.Fatalf("unexpected server metrics: %+v", servers)
	}

	bundle, err := FetchHubBundle(ctx, client, config.HubConfig{BaseURL: srv.URL, BundlePath: "/api/bundle"}, loc)
	if err != nil || len(bundle.Servers) != 1 || len(bundle.Quotas) != 1 || len(bundle.Events) != 1 {
		t.Fatalf("unexpected hub bundle: err=%v bundle=%+v", err, bundle)
	}
}

func TestParseSSHMetricsOutput(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	sample := `CPU1 1000 0 200 8800 0 0 0
NET1 100000 50000
CPU2 1200 0 250 9550 0 0 0
NET2 202400 101200
MemTotal: 16777216
MemAvailable: 8388608
LOAD 0.45 0.32 0.28 1/200 1234
UPTIME 86400.5
DISK 104857600 52428800
TEMP 46500
`
	m := parseSSHMetricsOutput("MyVPS", "1.2.3.4:22", sample, loc)
	if m.Status != "online" || m.CPUPct < 24 || m.CPUPct > 26 {
		t.Fatalf("expected ~25%% CPU, got %+v", m)
	}
	if m.MemTotalGB != 16 || m.MemUsedGB != 8 || m.DiskTotalGB != 100 || m.DiskUsedGB != 50 {
		t.Fatalf("unexpected mem/disk: %+v", m)
	}
	if m.TempC != 46.5 || m.UptimeSec != 86400 {
		t.Fatalf("unexpected temp/uptime: %+v", m)
	}
}

func TestParseAgyUsageJSON(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	sample := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
		`{"name":"Gemini Models","buckets":[` +
		`{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.61526,"reset_time":"2099-12-26T21:53:47Z"},` +
		`{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.98818,"reset_time":"2099-12-22T20:56:44Z"}]},` +
		`{"name":"Claude and GPT models","buckets":[` +
		`{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1},` +
		`{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1}]}]}}}`

	q, ok := parseAgyUsageJSON(sample, "antigravity", "Antigravity", loc)
	if !ok {
		t.Fatalf("expected parseAgyUsageJSON to succeed")
	}
	if q.Status != "ok" || q.PrimaryValue != "62%" {
		t.Fatalf("expected status=ok primary=62%%, got %+v", q)
	}
	if q.FiveHourPct == nil || *q.FiveHourPct < 98 || q.WeeklyPct == nil || *q.WeeklyPct < 61 || *q.WeeklyPct > 62 {
		t.Fatalf("unexpected 5h/weekly pct: 5h=%v wk=%v", q.FiveHourPct, q.WeeklyPct)
	}
	if len(q.Buckets) != 2 || q.Buckets[1].WeeklyPct == nil || *q.Buckets[1].WeeklyPct != 100 {
		t.Fatalf("expected 2 quota buckets with 3p 100%%, got %+v", q.Buckets)
	}
}
