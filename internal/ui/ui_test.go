package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/providers"
)

func TestRenderAllPagesAndHitTargets(t *testing.T) {
	cfg := config.Default()
	fonts := NewFontBook(cfg.Device.FontPaths, cfg.Device.BoldFontPaths, cfg.Device.MonoFontPaths)
	canvas := NewCanvas(1072, 1448, fonts)
	covers := NewCoverManager("")
	now := time.Date(2026, 12, 22, 19, 45, 0, 0, cfg.Location())

	snap := providers.Snapshot{
		SyncedAt: now,
		Weather: providers.WeatherData{
			City: "上海", TempC: 11, FeelsLikeC: 9, HumidityPct: 62, WindKmh: 12,
			Condition: "多云", Icon: providers.IconPartlyCloudy, TodayMin: 6, TodayMax: 14,
		},
		Quotas: []providers.QuotaItem{
			{ID: "deepseek", Label: "DeepSeek", Status: "ok", PrimaryValue: "¥68.40", RemainingPct: 68.4, SubText: "充值 ¥60 · 赠送 ¥8.4"},
			{ID: "codex", Label: "Codex", Status: "demo", PrimaryValue: "82%", RemainingPct: 82, SubText: "5h 窗口 82%"},
			{ID: "antigravity", Label: "Antigravity", Status: "demo", PrimaryValue: "76%", RemainingPct: 76, SubText: "Neon 76%"},
		},
		Servers: []providers.ServerMetric{
			{Name: "主服务器", Status: "online", CPUPct: 24, MemUsedGB: 5.2, MemTotalGB: 16, DiskUsedGB: 60, DiskTotalGB: 200, UptimeSec: 864000},
		},
	}

	for _, page := range []Page{PageDashboard, PageCalendar, PageMonitors, PageCover, PageSettings, PageServerConfig} {
		Render(canvas, RenderState{
			Page:            page,
			Now:             now,
			CalMonth:        time.Date(2026, 12, 1, 0, 0, 0, 0, cfg.Location()),
			Snapshot:        snap,
			Battery:         hal.BatteryStatus{Percent: 85},
			WiFi:            hal.WiFiStatus{Connected: true, SSID: "Home-WiFi", IP: "192.168.1.50"},
			Frontlight:      6,
			CoverName:       covers.NameAt(0),
			RefreshInterval: 15,
			OverlayMode:     "minimal",
			PortalURL:       "http://192.168.1.50:8088",
			PortalRunning:   true,
			Config:          cfg,
			Covers:          covers,
		})
		if len(canvas.Hits) == 0 {
			t.Fatalf("page %d rendered zero hit targets", page)
		}
	}

	// Verify cover Floyd-Steinberg dithering produces quantized 16-level e-ink values
	grad := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			v := uint8((x + y) * 255 / 400)
			grad.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	canvas.DrawCoverImage(grad, true)
	for i := 0; i < 1000; i++ {
		if canvas.Img.Pix[i]%17 != 0 {
			t.Fatalf("expected 16-level quantized pixel (multiple of 17), got %d", canvas.Img.Pix[i])
		}
	}
}

func TestCalendarDaySelectionHitTargetsAndFilter(t *testing.T) {
	cfg := config.Default()
	loc := cfg.Location()
	fonts := NewFontBook(cfg.Device.FontPaths, cfg.Device.BoldFontPaths, cfg.Device.MonoFontPaths)
	canvas := NewCanvas(1072, 1448, fonts)
	now := time.Date(2026, 12, 22, 19, 45, 0, 0, loc)
	dec24 := time.Date(2026, 12, 24, 0, 0, 0, 0, loc)

	events := []providers.CalendarEvent{
		{Title: "今天会议", Start: time.Date(2026, 12, 22, 10, 0, 0, 0, loc), End: time.Date(2026, 12, 22, 11, 0, 0, 0, loc)},
		{Title: "平安夜聚餐", Start: time.Date(2026, 12, 24, 18, 30, 0, 0, loc), End: time.Date(2026, 12, 24, 21, 0, 0, 0, loc), Location: "静安寺"},
	}

	got := eventsOnDay(events, dec24)
	if len(got) != 1 || got[0].Title != "平安夜聚餐" {
		t.Fatalf("expected 1 event on Dec 24, got %+v", got)
	}
	if empty := eventsOnDay(events, time.Date(2026, 12, 25, 0, 0, 0, 0, loc)); len(empty) != 0 {
		t.Fatalf("expected 0 events on Dec 25, got %+v", empty)
	}

	for _, compact := range []bool{false, true} {
		Render(canvas, RenderState{
			Page:           PageCalendar,
			Now:            now,
			CalMonth:       time.Date(2026, 12, 1, 0, 0, 0, 0, loc),
			CalCompact:     compact,
			CalWeekAnchor:  now,
			CalSelectedDay: dec24,
			Snapshot:       providers.Snapshot{Events: events},
			Config:         cfg,
		})
		if _, ok := canvas.HitRect("cal:day:2026-12-24"); !ok {
			t.Fatalf("compact=%v missing hit target cal:day:2026-12-24", compact)
		}
		if _, ok := canvas.HitRect("cal:clear_day"); !ok {
			t.Fatalf("compact=%v missing hit target cal:clear_day", compact)
		}
	}
}
