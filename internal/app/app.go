package app

import (
	"context"
	"fmt"
	"image"
	"log"
	"sync"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/configportal"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/providers"
	"kindle-inkos/internal/ui"
)

type App struct {
	mu             sync.Mutex
	cfgPath        string
	cfg            *config.Config
	sys            *hal.System
	mgr            *providers.Manager
	canvas         *ui.Canvas
	covers         *ui.CoverManager
	portal         *configportal.Portal
	portalURLHint  string
	loc            *time.Location
	simMode        bool
	page           ui.Page
	calMonth       time.Time
	snap           providers.Snapshot
	coverManualIdx int
	overlayMode    string
	refreshMin     int
	partialCount   int
	totalRefreshes int
	fullRefreshes  int
	toast          string
	toastUntil     time.Time
	lastInteract   time.Time
}

func New(cfgPath string, cfg *config.Config, sys *hal.System, simMode bool) *App {
	loc := cfg.Location()
	now := time.Now().In(loc)
	fonts := ui.NewFontBook(cfg.Device.FontPaths, cfg.Device.BoldFontPaths, cfg.Device.MonoFontPaths)
	log.Printf("[InkOS] Fonts loaded: %s", fonts.Summary())

	canvas := ui.NewCanvas(sys.Display.Width(), sys.Display.Height(), fonts)
	mgr := providers.NewManager(cfg)
	covers := ui.NewCoverManager(cfg.Cover.Dir)

	application := &App{
		cfgPath:      cfgPath,
		cfg:          cfg,
		sys:          sys,
		mgr:          mgr,
		canvas:       canvas,
		covers:       covers,
		loc:          loc,
		simMode:      simMode,
		page:         ui.PageDashboard,
		calMonth:     time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc),
		snap:         mgr.LoadCached(),
		overlayMode:  cfg.Cover.Overlay,
		refreshMin:   cfg.Device.RefreshIntervalMin,
		lastInteract: now,
	}

	application.portal = configportal.New(configportal.Hooks{
		GetConfig:     application.GetConfig,
		ApplyConfig:   application.ApplyConfig,
		OnCoverChange: application.OnCoversUpdated,
	}, cfg.Portal.Port)

	return application
}

func (a *App) Portal() *configportal.Portal { return a.portal }

func (a *App) SetPortalURLHint(url string) {
	a.mu.Lock()
	a.portalURLHint = url
	a.mu.Unlock()
}

func (a *App) GetConfig() *config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := *a.cfg
	return &cp
}

func (a *App) ApplyConfig(newCfg *config.Config) error {
	saveTarget := a.cfgPath
	if saveTarget == "" || saveTarget == "config.example.json" {
		saveTarget = "config.json"
	}
	if err := config.Save(saveTarget, newCfg); err != nil {
		return err
	}
	a.mu.Lock()
	a.cfgPath = saveTarget
	a.cfg = newCfg
	a.loc = newCfg.Location()
	a.overlayMode = newCfg.Cover.Overlay
	a.refreshMin = newCfg.Device.RefreshIntervalMin
	a.covers = ui.NewCoverManager(newCfg.Cover.Dir)
	a.mu.Unlock()

	a.mgr.UpdateConfig(newCfg)
	a.ShowToast("配置已保存，正在同步最新数据...", 3*time.Second)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		a.RefreshData(ctx)
		a.ShowToast("配置生效并同步完成", 2*time.Second)
	}()
	return nil
}

func (a *App) OnCoversUpdated() {
	a.mu.Lock()
	a.covers.Rescan()
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) SetPage(p ui.Page) {
	a.mu.Lock()
	a.page = p
	a.lastInteract = time.Now().In(a.loc)
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) RefreshData(ctx context.Context) {
	if !a.simMode && a.cfg.Device.WiFiPowerSave {
		_ = a.sys.Network.EnsureConnected(18 * time.Second)
	}
	a.mu.Lock()
	prev := a.snap
	a.mu.Unlock()

	snap := a.mgr.RefreshAll(ctx, prev)

	a.mu.Lock()
	a.snap = snap
	a.mu.Unlock()

	if !a.simMode && a.cfg.Device.WiFiPowerSave && a.page == ui.PageCover {
		_ = a.sys.Network.SetPowerSave(true)
	}
}

func (a *App) ShowToast(msg string, dur time.Duration) {
	a.mu.Lock()
	a.toast = msg
	a.toastUntil = time.Now().Add(dur)
	a.mu.Unlock()
	a.RenderNow(hal.RefreshFast)
}

func (a *App) RenderNow(requested hal.RefreshMode) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now().In(a.loc)
	if !a.toastUntil.IsZero() && now.After(a.toastUntil) {
		a.toast = ""
	}

	mode := requested
	if mode != hal.RefreshFull {
		a.partialCount++
		if a.partialCount >= a.cfg.Device.FullRefreshEvery {
			mode = hal.RefreshFull
			a.partialCount = 0
		}
	} else {
		a.partialCount = 0
	}

	portalRunning := a.simMode || a.portal.IsRunning()
	portalURL := a.portalURLHint
	wifi := a.sys.Network.Status()
	if portalURL == "" {
		ip := wifi.IP
		if ip == "" {
			ip = "127.0.0.1"
		}
		portalURL = fmt.Sprintf("http://%s:%d", ip, a.portal.Port())
	}

	coverIdx := a.covers.SelectIndex(a.cfg.Cover.RotateMode, a.coverManualIdx, now)
	st := ui.RenderState{
		Page:            a.page,
		Now:             now,
		CalMonth:        a.calMonth,
		Snapshot:        a.snap,
		Battery:         a.sys.Power.Battery(),
		WiFi:            wifi,
		Frontlight:      a.sys.Power.Frontlight(),
		RefreshCount:    a.totalRefreshes + 1,
		FullRefreshCnt:  a.fullRefreshes,
		CoverIndex:      coverIdx,
		CoverName:       a.covers.NameAt(coverIdx),
		StatusToast:     a.toast,
		RefreshInterval: a.refreshMin,
		OverlayMode:     a.overlayMode,
		PortalURL:       portalURL,
		PortalRunning:   portalRunning,
		Config:          a.cfg,
		Covers:          a.covers,
	}
	// Apply dynamic overlay mode override cleanly
	cfgCopy := *a.cfg
	cfgCopy.Cover.Overlay = a.overlayMode
	st.Config = &cfgCopy

	ui.Render(a.canvas, st)
	if err := a.sys.Display.Present(a.canvas.Img, image.Rectangle{}, mode); err != nil {
		log.Printf("[InkOS] display present error: %v", err)
		return
	}
	a.totalRefreshes++
	if mode == hal.RefreshFull {
		a.fullRefreshes++
	}
}

func (a *App) HandleEvent(ctx context.Context, ev hal.InputEvent) {
	a.mu.Lock()
	a.lastInteract = time.Now().In(a.loc)
	curPage := a.page
	a.mu.Unlock()

	switch ev.Type {
	case hal.EventPowerKey, hal.EventLidClose:
		if curPage == ui.PageCover {
			a.SetPage(ui.PageDashboard)
		} else {
			a.enterCoverMode(ctx)
		}
		return
	case hal.EventLidOpen:
		if curPage == ui.PageCover {
			a.SetPage(ui.PageDashboard)
		}
		return
	case hal.EventSwipeLeft:
		if curPage == ui.PageCover {
			a.stepCover(1)
		} else {
			a.cyclePage(1)
		}
		return
	case hal.EventSwipeRight:
		if curPage == ui.PageCover {
			a.stepCover(-1)
		} else {
			a.cyclePage(-1)
		}
		return
	}

	// Tap / LongPress hit test
	a.mu.Lock()
	hit := a.canvas.HitTest(ev.X, ev.Y)
	a.mu.Unlock()
	if hit == "" {
		return
	}
	a.handleAction(ctx, hit)
}

func (a *App) handleAction(ctx context.Context, hit string) {
	switch hit {
	case "nav:dashboard", "cover:wake":
		a.SetPage(ui.PageDashboard)
	case "nav:calendar":
		a.SetPage(ui.PageCalendar)
	case "nav:monitors":
		a.SetPage(ui.PageMonitors)
	case "nav:cover":
		a.enterCoverMode(ctx)
	case "nav:settings":
		a.SetPage(ui.PageSettings)
	case "nav:server_config":
		if !a.simMode && !a.portal.IsRunning() {
			_ = a.portal.StartStandalone()
		}
		a.SetPage(ui.PageServerConfig)
	case "cfg:mode_direct", "cfg:mode_hub", "cfg:mode_hybrid":
		mode := "hybrid"
		if hit == "cfg:mode_direct" {
			mode = "direct"
		} else if hit == "cfg:mode_hub" {
			mode = "hub"
		}
		updated := a.GetConfig()
		updated.Hub.Mode = mode
		if err := a.ApplyConfig(updated); err != nil {
			a.ShowToast("切换失败: "+err.Error(), 3*time.Second)
		}
	case "cfg:toggle_portal":
		if a.simMode {
			a.ShowToast("模拟器模式下请直接点击右侧「打开配置中心」", 3*time.Second)
		} else if a.portal.IsRunning() {
			a.portal.StopStandalone()
			a.ShowToast("网页配网服务已关闭", 2*time.Second)
		} else {
			_ = a.sys.Network.EnsureConnected(12 * time.Second)
			_ = a.portal.StartStandalone()
			a.ShowToast("网页配网服务已启动，请手机扫码", 3*time.Second)
		}
	case "cover:next", "act:cover_next":
		a.stepCover(1)
	case "cover:prev":
		a.stepCover(-1)
	case "cal:prev":
		a.mu.Lock()
		a.calMonth = a.calMonth.AddDate(0, -1, 0)
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:next":
		a.mu.Lock()
		a.calMonth = a.calMonth.AddDate(0, 1, 0)
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:today":
		a.mu.Lock()
		now := time.Now().In(a.loc)
		a.calMonth = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, a.loc)
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "act:refresh":
		a.ShowToast("正在通过 Wi-Fi 同步最新数据...", 3*time.Second)
		go func() {
			rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			a.RefreshData(rctx)
			a.ShowToast("同步完成", 2*time.Second)
		}()
	case "act:full_refresh":
		a.RenderNow(hal.RefreshFull)
	case "act:fl_off":
		_ = a.sys.Power.SetFrontlight(0)
		a.RenderNow(hal.RefreshFast)
	case "act:fl_down":
		_ = a.sys.Power.SetFrontlight(a.sys.Power.Frontlight() - 3)
		a.RenderNow(hal.RefreshFast)
	case "act:fl_up":
		_ = a.sys.Power.SetFrontlight(a.sys.Power.Frontlight() + 3)
		a.RenderNow(hal.RefreshFast)
	case "act:frontlight_cycle":
		cur := a.sys.Power.Frontlight()
		next := 0
		if cur == 0 {
			next = 6
		} else if cur < 12 {
			next = 12
		} else if cur < 18 {
			next = 18
		}
		_ = a.sys.Power.SetFrontlight(next)
		a.RenderNow(hal.RefreshFast)
	case "act:cover_overlay":
		a.mu.Lock()
		switch a.overlayMode {
		case "minimal":
			a.overlayMode = "statusbar"
		case "statusbar":
			a.overlayMode = "none"
		default:
			a.overlayMode = "minimal"
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFast)
	case "act:interval_cycle":
		a.mu.Lock()
		switch a.refreshMin {
		case 15:
			a.refreshMin = 30
		case 30:
			a.refreshMin = 60
		default:
			a.refreshMin = 15
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFast)
	case "act:weread":
		a.ShowToast("正在启动 KOReader (微信读书)...", 3*time.Second)
		if err := a.sys.Launcher.LaunchKOReader(a.cfg.Device.KOReaderScript); err != nil {
			a.ShowToast(err.Error(), 4*time.Second)
		} else {
			a.RenderNow(hal.RefreshFull)
		}
	case "act:restore_amazon":
		a.ShowToast("正在恢复亚马逊原厂界面...", 3*time.Second)
		if err := a.sys.Launcher.RestoreAmazonFramework(); err != nil {
			a.ShowToast(err.Error(), 4*time.Second)
		}
	}
}

func (a *App) stepCover(delta int) {
	a.mu.Lock()
	a.covers.Rescan()
	a.coverManualIdx += delta
	a.mu.Unlock()
	a.RenderNow(hal.RefreshFull)
}

func (a *App) cyclePage(delta int) {
	order := []ui.Page{ui.PageDashboard, ui.PageCalendar, ui.PageMonitors, ui.PageSettings}
	a.mu.Lock()
	idx := 0
	for i, p := range order {
		if p == a.page {
			idx = i
			break
		}
	}
	next := (idx + delta + len(order)) % len(order)
	a.page = order[next]
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) enterCoverMode(ctx context.Context) {
	a.mu.Lock()
	a.page = ui.PageCover
	a.mu.Unlock()
	a.RenderNow(hal.RefreshFull)

	// On real Kindle hardware, enter deep RTC sleep when in power-saving cover mode
	if !a.simMode && a.cfg.Device.DeepSleepEnabled {
		go func() {
			if a.cfg.Device.WiFiPowerSave {
				_ = a.sys.Network.SetPowerSave(true)
			}
			sleepDur := time.Duration(a.refreshMin) * time.Minute
			log.Printf("[InkOS] entering RTC deep sleep for %s", sleepDur)
			_ = a.sys.Power.SuspendUntil(sleepDur)
			// Woke up from RTC alarm or power key
			a.mu.Lock()
			stillCover := a.page == ui.PageCover
			a.mu.Unlock()
			if stillCover {
				rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
				a.RefreshData(rctx)
				cancel()
				a.RenderNow(hal.RefreshFull)
			}
		}()
	}
}

func (a *App) Run(ctx context.Context) error {
	// Initial paint with cached data so screen is instant on boot
	a.RenderNow(hal.RefreshFull)

	// Immediate initial Wi-Fi sync
	go func() {
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		a.RefreshData(rctx)
		a.RenderNow(hal.RefreshGray)
	}()

	clockTick := time.NewTicker(30 * time.Second)
	defer clockTick.Stop()

	lastSync := time.Now()
	lastMin := time.Now().In(a.loc).Minute()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-a.sys.Input.Events():
			a.HandleEvent(ctx, ev)
		case <-clockTick.C:
			now := time.Now().In(a.loc)
			a.mu.Lock()
			refreshDur := time.Duration(a.refreshMin) * time.Minute
			idleSec := a.cfg.Device.IdleToCoverSec
			idleElapsed := now.Sub(a.lastInteract)
			curPage := a.page
			a.mu.Unlock()

			// Periodic Wi-Fi data sync
			if time.Since(lastSync) >= refreshDur {
				lastSync = time.Now()
				go func() {
					rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
					defer cancel()
					a.RefreshData(rctx)
					a.RenderNow(hal.RefreshGray)
				}()
			}

			// Auto switch to power-saving cover when idle
			if !a.simMode && idleSec > 0 && curPage != ui.PageCover && idleElapsed >= time.Duration(idleSec)*time.Second {
				a.enterCoverMode(ctx)
				continue
			}

			// Minute tick redraw
			if now.Minute() != lastMin {
				lastMin = now.Minute()
				a.RenderNow(hal.RefreshFast)
			}
		}
	}
}

func (a *App) CurrentImage() *image.Gray {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := image.NewGray(a.canvas.Img.Bounds())
	copy(cp.Pix, a.canvas.Img.Pix)
	return cp
}

func (a *App) StatusSummary() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	synced := "--:--"
	if !a.snap.SyncedAt.IsZero() {
		synced = a.snap.SyncedAt.Format("15:04:05")
	}
	return map[string]any{
		"page":            int(a.page),
		"frontlight":      a.sys.Power.Frontlight(),
		"battery":         a.sys.Power.Battery(),
		"total_refreshes": a.totalRefreshes,
		"full_refreshes":  a.fullRefreshes,
		"synced_at":       synced,
		"overlay_mode":    a.overlayMode,
		"refresh_min":     a.refreshMin,
		"device":          fmt.Sprintf("%s (%dx%d)", a.cfg.Device.Name, a.cfg.Device.Width, a.cfg.Device.Height),
	}
}
