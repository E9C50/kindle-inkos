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
	sys, _, _, _ := hal.NewSimSystem(cfg.Device.Width, cfg.Device.Height, cfg.Device.FrontlightDefault, nil)
	defer sys.Close()

	application := app.New(cfgPath, cfg, sys, true)
	application.SetPortalURLHint("http://192.168.1.88:8088")
	if !offline {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		application.RefreshData(ctx)
		cancel()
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
		outPath := filepath.Join(dir, p.name)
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
	}
	// Also export built-in cover variants 2 & 3 for visual verification
	application.SetPage(ui.PageCover)
	for _, cov := range []string{"04_cover_flip.png", "04_cover_ink.png"} {
		application.HandleEvent(context.Background(), hal.InputEvent{Type: hal.EventSwipeLeft})
		outPath := filepath.Join(dir, cov)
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
	}
	return nil
}
