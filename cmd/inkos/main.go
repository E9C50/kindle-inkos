package main

import (
	"context"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"kindle-inkos/internal/app"
	"kindle-inkos/internal/config"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/simserver"
	"kindle-inkos/internal/ui"
)

func main() {
	cfgPath := flag.String("config", "config.json", "path to InkOS config JSON (falls back to config.example.json)")
	simMode := flag.Bool("sim", false, "run interactive 1072x1448 Kindle simulator in browser")
	simAddr := flag.String("addr", "127.0.0.1:8765", "listen address for browser simulator")
	exportDir := flag.String("export-preview", "", "render all firmware pages as 1072x1448 PNGs into directory and exit")
	offline := flag.Bool("offline", false, "skip live Wi-Fi network requests during export-preview")
	flag.Parse()

	path := *cfgPath
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if _, err2 := os.Stat("config.example.json"); err2 == nil {
			path = "config.example.json"
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	log.Printf("[InkOS] Loaded config from %s (%dx%d)", path, cfg.Device.Width, cfg.Device.Height)

	// Headless preview export mode for rapid layout verification
	if *exportDir != "" {
		if err := exportAllPages(path, cfg, *exportDir, *offline); err != nil {
			log.Fatalf("export preview failed: %v", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *simMode {
		sys, disp, in, _ := hal.NewSimSystem(cfg.Device.Width, cfg.Device.Height, cfg.Device.FrontlightDefault, nil)
		defer sys.Close()

		application := app.New(path, cfg, sys, true)
		srv := simserver.New(*simAddr, application, disp, in)

		go func() {
			if err := srv.Start(ctx); err != nil {
				log.Printf("[Sim] server error: %v", err)
			}
		}()
		if err := application.Run(ctx); err != nil {
			log.Fatalf("app run error: %v", err)
		}
		return
	}

	// Real Kindle Paperwhite 3 userland firmware takeover mode
	sys, err := hal.OpenRealSystem(cfg.Device.FrontlightDefault)
	if err != nil {
		log.Fatalf("open Kindle HAL failed: %v (hint: use -sim on Windows/macOS)", err)
	}
	defer sys.Close()

	application := app.New(path, cfg, sys, false)
	if err := application.Run(ctx); err != nil {
		log.Fatalf("InkOS firmware loop exited: %v", err)
	}
}

func exportAllPages(cfgPath string, cfg *config.Config, dir string, offline bool) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	// Always isolate preview export cache so private local snapshot.json never leaks into preview PNGs
	previewCfg := *cfg
	tmpCache, _ := os.MkdirTemp("", "inkos-preview-cache-*")
	if tmpCache != "" {
		previewCfg.Network.CacheDir = tmpCache
		defer os.RemoveAll(tmpCache)
	}
	cfg = &previewCfg

	sys, _, _, _ := hal.NewSimSystem(cfg.Device.Width, cfg.Device.Height, cfg.Device.FrontlightDefault, nil)
	defer sys.Close()

	application := app.New(cfgPath, cfg, sys, true)
	application.SetPortalURLHint("http://192.168.1.88:8088")
	if !offline {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		application.RefreshData(ctx)
		cancel()
	}

	savePNG := func(name string) error {
		outPath := filepath.Join(dir, name)
		f, err := os.Create(outPath)
		if err != nil {
			return err
		}
		if err := png.Encode(f, application.CurrentImage()); err != nil {
			_ = f.Close()
			return err
		}
		_ = f.Close()
		fmt.Printf("Exported %s\n", outPath)
		return nil
	}

	pages := []struct {
		name string
		page ui.Page
	}{
		{"01_dashboard.png", ui.PageDashboard},
		{"02_calendar.png", ui.PageCalendar},
		{"03_monitors.png", ui.PageMonitors},
		{"04_cover_chrono.png", ui.PageCover},
		{"05_settings.png", ui.PageSettings},
		{"06_server_config.png", ui.PageServerConfig},
	}
	for _, p := range pages {
		application.SetPage(p.page)
		if err := savePNG(p.name); err != nil {
			return err
		}
	}
	// Built-in cover variants 2 & 3
	application.SetPage(ui.PageCover)
	for _, cov := range []string{"04_cover_flip.png", "04_cover_ink.png"} {
		application.HandleEvent(context.Background(), hal.InputEvent{Type: hal.EventSwipeLeft})
		if err := savePNG(cov); err != nil {
			return err
		}
	}

	// KindleInkOS 2.0 screens: Pull-Down Control Center, WeRead Shelf, QR Login, Reader, Toolbar, TOC, Aa, Dark Mode
	application.SetPage(ui.PageDashboard)
	application.SetControlCenter(true)
	if err := savePNG("07_control_center.png"); err != nil {
		return err
	}
	application.SetControlCenter(false)

	application.SetPage(ui.PageWeReadShelf)
	if err := savePNG("08_weread_shelf.png"); err != nil {
		return err
	}
	application.SetPreviewQR(true, "https://weread.qq.com/web/confirm?uid=demo-inkos-2026", "请使用手机微信扫描上方二维码")
	if err := savePNG("09_weread_qr.png"); err != nil {
		return err
	}
	application.SetPreviewQR(false, "", "")

	application.OpenBookByIndex(context.Background(), 0)
	if err := savePNG("10_reader_page.png"); err != nil {
		return err
	}
	application.SetReaderOverlays(true, false, false)
	if err := savePNG("11_reader_toolbar.png"); err != nil {
		return err
	}
	application.SetReaderOverlays(false, false, true)
	if err := savePNG("12_reader_aa.png"); err != nil {
		return err
	}
	application.SetReaderOverlays(false, true, false)
	if err := savePNG("13_reader_toc.png"); err != nil {
		return err
	}
	application.SetReaderOverlays(false, false, false)
	application.SetDarkMode(true)
	if err := savePNG("14_reader_dark.png"); err != nil {
		return err
	}
	application.SetDarkMode(false)

	// Export collapsed compact calendar, selected-day calendar & pure shutdown artwork cover
	application.SetPage(ui.PageCalendar)
	application.SetCalSelectedDay(time.Now().In(cfg.Location()).AddDate(0, 0, 2))
	if err := savePNG("02_calendar_day.png"); err != nil {
		return err
	}
	application.SetCalCompact(true)
	if err := savePNG("02_calendar_compact.png"); err != nil {
		return err
	}
	application.SetCalSelectedDay(time.Time{})
	application.SetCalCompact(false)
	application.ShowShutdownCoverPreview()
	if err := savePNG("15_shutdown_cover.png"); err != nil {
		return err
	}
	return nil
}
