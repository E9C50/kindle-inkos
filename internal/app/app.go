package app

import (
	"context"
	"fmt"
	"image"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/configportal"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/providers"
	"kindle-inkos/internal/reader"
	"kindle-inkos/internal/ui"
	"kindle-inkos/internal/weread"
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
	page             ui.Page
	calMonth         time.Time
	calCompact       bool
	calWeekAnchor    time.Time
	calSelectedDay   time.Time
	snap             providers.Snapshot
	coverManualIdx   int
	coverBacklightS  int
	idleLockSec      int
	savedFrontlight  int
	coverBLTimer     *time.Timer
	shutdownCoverArt bool
	overlayMode      string
	refreshMin       int
	partialCount   int
	totalRefreshes int
	fullRefreshes  int
	toast          string
	toastUntil     time.Time
	lastInteract   time.Time

	// Global Pull-Down Control Center & Dark Mode
	controlCenterOpen bool
	darkMode          bool
	userDisabledWiFi  bool

	// Native WeRead Official API Client & Bookshelf
	wrClient    *weread.Client
	wrBooks     []weread.Book
	wrShelfPage int
	wrQRActive  bool
	wrQRURL     string
	wrQRHint    string
	wrQRCancel  context.CancelFunc

	// Native 300 PPI E-Ink Reader Engine
	readerStore      *reader.StateStore
	readerBook       weread.Book
	readerChapters   []weread.Chapter
	readerLocalChaps []*weread.ChapterContent
	readerContent    *weread.ChapterContent
	readerChapIdx    int
	readerPages      []reader.Page
	readerPageIdx    int
	readerPageTurns  int
	readerMenuOpen   bool
	readerTOCOpen    bool
	readerTOCPage    int
	readerAaOpen     bool
	readerOpenedAt   time.Time
}

func New(cfgPath string, cfg *config.Config, sys *hal.System, simMode bool) *App {
	loc := cfg.Location()
	now := time.Now().In(loc)
	fonts := ui.NewFontBook(cfg.Device.FontPaths, cfg.Device.BoldFontPaths, cfg.Device.MonoFontPaths)
	log.Printf("[InkOS] Fonts loaded: %s", fonts.Summary())

	canvas := ui.NewCanvas(sys.Display.Width(), sys.Display.Height(), fonts)
	mgr := providers.NewManager(cfg)
	covers := ui.NewCoverManager(cfg.Cover.Dir)
	wrClient := weread.NewClient(providers.NewHTTPClient(cfg.Network), cfg.Network.CacheDir)
	if cfg.WeRead.APIKey != "" || cfg.WeRead.Cookie != "" {
		wrClient.SetCredentials(cfg.WeRead.APIKey, cfg.WeRead.Cookie)
	}
	rStore := reader.NewStateStore(cfg.Network.CacheDir)

	application := &App{
		cfgPath:      cfgPath,
		cfg:          cfg,
		sys:          sys,
		mgr:          mgr,
		canvas:       canvas,
		covers:       covers,
		loc:          loc,
		simMode:      simMode,
		page:            ui.PageDashboard,
		calMonth:        time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc),
		calCompact:      false,
		calWeekAnchor:   now,
		snap:            mgr.LoadCached(),
		coverBacklightS: cfg.Device.CoverBacklightOffSec,
		idleLockSec:     cfg.Device.IdleToCoverSec,
		overlayMode:     cfg.Cover.Overlay,
		refreshMin:      cfg.Device.RefreshIntervalMin,
		lastInteract: now,
		darkMode:     rStore.Style().DarkMode,
		wrClient:     wrClient,
		readerStore:  rStore,
	}
	application.rebuildBookshelfLocked()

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

func (a *App) saveConfigPath() string {
	if a.cfgPath == "" || a.cfgPath == "config.example.json" {
		return "config.json"
	}
	return a.cfgPath
}

func (a *App) ApplyConfig(newCfg *config.Config) error {
	saveTarget := a.saveConfigPath()
	if err := config.Save(saveTarget, newCfg); err != nil {
		return err
	}
	a.mu.Lock()
	a.cfgPath = saveTarget
	a.cfg = newCfg
	a.loc = newCfg.Location()
	a.overlayMode = newCfg.Cover.Overlay
	a.refreshMin = newCfg.Device.RefreshIntervalMin
	a.coverBacklightS = newCfg.Device.CoverBacklightOffSec
	a.idleLockSec = newCfg.Device.IdleToCoverSec
	a.covers = ui.NewCoverManager(newCfg.Cover.Dir)
	a.wrClient.SetHTTPClient(providers.NewHTTPClient(newCfg.Network))
	if newCfg.WeRead.APIKey != "" || newCfg.WeRead.Cookie != "" {
		a.wrClient.SetCredentials(newCfg.WeRead.APIKey, newCfg.WeRead.Cookie)
	}
	a.rebuildBookshelfLocked()
	a.mu.Unlock()

	a.mgr.UpdateConfig(newCfg)
	a.ShowToast("配置已保存，正在同步最新数据...", 3*time.Second)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		a.RefreshData(ctx)
		if a.wrClient.Session().LoggedIn() {
			a.syncWeReadShelf(ctx, false)
		}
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
	changed := a.page != p
	wasCover := a.page == ui.PageCover || a.shutdownCoverArt
	a.page = p
	a.shutdownCoverArt = false
	a.controlCenterOpen = false
	a.lastInteract = time.Now().In(a.loc)
	if p != ui.PageCover {
		a.cancelCoverBLTimerLocked()
	}
	dark := a.darkMode
	a.mu.Unlock()

	if wasCover && p != ui.PageCover {
		a.restoreSavedFrontlight()
		a.ensureWiFiOnWakeAsync()
	}
	if changed {
		if dark {
			a.RenderNow(hal.RefreshNight)
		} else {
			a.RenderNow(hal.RefreshFull)
		}
	} else {
		a.RenderNow(hal.RefreshGray)
	}
}

func (a *App) SetCalCompact(compact bool) {
	a.mu.Lock()
	a.calCompact = compact
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) SetCalSelectedDay(day time.Time) {
	a.mu.Lock()
	a.calSelectedDay = day
	if !day.IsZero() {
		a.calWeekAnchor = day
		a.calMonth = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, a.loc)
	}
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) ShowShutdownCoverPreview() {
	a.mu.Lock()
	a.shutdownCoverArt = true
	a.controlCenterOpen = false
	a.toast = ""
	a.mu.Unlock()
	a.RenderForceFull()
}

// Helper methods used by -export-preview to capture every v2.0 screen cleanly
func (a *App) SetControlCenter(open bool) {
	a.mu.Lock()
	a.controlCenterOpen = open
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) SetDarkMode(on bool) {
	a.mu.Lock()
	a.darkMode = on
	st := a.readerStore.Style()
	st.DarkMode = on
	a.readerStore.SetStyle(st)
	a.mu.Unlock()
	a.RenderNow(hal.RefreshFull)
}

func (a *App) OpenBookByIndex(ctx context.Context, idx int) {
	a.openBook(ctx, idx)
}

func (a *App) SetReaderOverlays(menu, toc, aa bool) {
	a.mu.Lock()
	a.readerMenuOpen = menu
	a.readerTOCOpen = toc
	a.readerAaOpen = aa
	a.controlCenterOpen = false
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) SetPreviewQR(active bool, qrURL, hint string) {
	a.mu.Lock()
	a.wrQRActive = active
	a.wrQRURL = qrURL
	a.wrQRHint = hint
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) RefreshData(ctx context.Context) {
	a.mu.Lock()
	wifiMuted := a.userDisabledWiFi
	a.mu.Unlock()
	if a.sys.Network.AirplaneMode() || wifiMuted {
		log.Printf("[Sync] skipped (airplane=%v wifiMuted=%v)", a.sys.Network.AirplaneMode(), wifiMuted)
		return
	}
	if !a.simMode {
		_ = a.sys.Network.EnsureConnected(18 * time.Second)
	}
	a.mu.Lock()
	prev := a.snap
	a.mu.Unlock()

	snap := a.mgr.RefreshAll(ctx, prev)
	log.Printf("[Sync] completed: quotas=%d servers=%d events=%d lastErr=%q",
		len(snap.Quotas), len(snap.Servers), len(snap.Events), snap.LastError)

	a.mu.Lock()
	a.snap = snap
	a.mu.Unlock()
}

func (a *App) ShowToast(msg string, dur time.Duration) {
	a.mu.Lock()
	a.toast = msg
	a.toastUntil = time.Now().Add(dur)
	a.mu.Unlock()
	a.RenderNow(hal.RefreshFast)
}

func (a *App) RenderNow(requested hal.RefreshMode) {
	a.renderInternal(requested, true, false)
}

// RenderForceFull forces an explicit GC16 anti-ghosting wipe even in Dark Mode
// (used ONLY when toggling Dark Mode, tapping "全刷清残影", shutting down, or initial boot).
func (a *App) RenderForceFull() {
	a.renderInternal(hal.RefreshFull, false, true)
}

// renderPassive redraws background clock/data updates silently without incrementing
// the periodic anti-ghosting counter (prevents unwanted full-screen flashes while idle!).
func (a *App) renderPassive(requested hal.RefreshMode) {
	a.renderInternal(requested, false, false)
}

func (a *App) renderInternal(requested hal.RefreshMode, allowAutoFull, forceFullInDark bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now().In(a.loc)
	if !a.toastUntil.IsZero() && now.After(a.toastUntil) {
		a.toast = ""
	}

	mode := requested
	if a.darkMode && !a.shutdownCoverArt && !forceFullInDark {
		// KPW3 Carta GL16_INV dark-mode waveform: EVERY normal page turn & UI update
		// renders cleanly with ZERO white flash!
		mode = hal.RefreshNight
	}
	if allowAutoFull && !a.darkMode {
		if mode != hal.RefreshFull {
			a.partialCount++
			if a.cfg.Device.FullRefreshEvery > 0 && a.partialCount >= a.cfg.Device.FullRefreshEvery {
				mode = hal.RefreshFull
				a.partialCount = 0
			}
		} else {
			a.partialCount = 0
		}
	} else if mode == hal.RefreshFull {
		a.partialCount = 0
	}

	portalRunning := a.simMode || a.portal.IsRunning()
	portalURL := a.portalURLHint
	wifi := a.sys.Network.Status()
	if portalURL == "" && wifi.Connected && wifi.IP != "" {
		portalURL = fmt.Sprintf("http://%s:%d", wifi.IP, a.portal.Port())
	}

	coverIdx := a.covers.SelectIndex(a.cfg.Cover.RotateMode, a.coverManualIdx, now)
	wrSess := a.wrClient.Session()

	var curReaderPage reader.Page
	if a.readerPageIdx >= 0 && a.readerPageIdx < len(a.readerPages) {
		curReaderPage = a.readerPages[a.readerPageIdx]
	}
	curChapTitle := ""
	if a.readerChapIdx >= 0 && a.readerChapIdx < len(a.readerChapters) {
		curChapTitle = a.readerChapters[a.readerChapIdx].Title
	}
	bookPct := a.computeBookPctLocked()

	cfgCopy := *a.cfg
	cfgCopy.Cover.Overlay = a.overlayMode

	st := ui.RenderState{
		Page:              a.page,
		Now:               now,
		CalMonth:          a.calMonth,
		CalCompact:        a.calCompact,
		CalWeekAnchor:     a.calWeekAnchor,
		CalSelectedDay:    a.calSelectedDay,
		Snapshot:          a.snap,
		Battery:           a.sys.Power.Battery(),
		WiFi:              wifi,
		Frontlight:        a.sys.Power.Frontlight(),
		RefreshCount:      a.totalRefreshes + 1,
		FullRefreshCnt:    a.fullRefreshes,
		CoverIndex:        coverIdx,
		CoverName:         a.covers.NameAt(coverIdx),
		CoverBacklightS:   a.coverBacklightS,
		IdleLockSec:       a.idleLockSec,
		StatusToast:       a.toast,
		RefreshInterval:   a.refreshMin,
		OverlayMode:       a.overlayMode,
		PortalURL:         portalURL,
		PortalRunning:     portalRunning,
		Config:            &cfgCopy,
		Covers:            a.covers,
		ShutdownCoverArt:  a.shutdownCoverArt,
		ControlCenterOpen: a.controlCenterOpen,
		DarkMode:          a.darkMode && !a.shutdownCoverArt,
		AirplaneMode:      a.sys.Network.AirplaneMode(),
		StandaloneBoot:    a.sys.Launcher.StandaloneBootInstalled(),

		WeReadLoggedIn:  wrSess.LoggedIn(),
		WeReadUserName:  wrSess.UserName,
		WeReadBooks:     append([]weread.Book(nil), a.wrBooks...),
		WeReadShelfPage: a.wrShelfPage,
		LastReadBookID:  a.readerStore.LastBookID(),
		WeReadQRActive:  a.wrQRActive,
		WeReadQRURL:     a.wrQRURL,
		WeReadQRHint:    a.wrQRHint,

		ReaderBook:       a.readerBook,
		ReaderChapters:   a.readerChapters,
		ReaderChapIdx:    a.readerChapIdx,
		ReaderChapTitle:  curChapTitle,
		ReaderPage:       curReaderPage,
		ReaderPageIdx:    a.readerPageIdx,
		ReaderTotalPages: len(a.readerPages),
		ReaderBookPct:    bookPct,
		ReaderStyle:      a.readerStore.Style(),
		ReaderMenuOpen:   a.readerMenuOpen,
		ReaderTOCOpen:    a.readerTOCOpen,
		ReaderTOCPage:    a.readerTOCPage,
		ReaderAaOpen:     a.readerAaOpen,
	}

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
	ccOpen := a.controlCenterOpen
	qrOpen := a.wrQRActive
	shutArt := a.shutdownCoverArt
	readerOverlay := a.readerMenuOpen || a.readerTOCOpen || a.readerAaOpen
	a.mu.Unlock()

	// In simulator shutdown artwork preview, any tap/power key wakes back to Dashboard cleanly
	if shutArt {
		a.wakeFromCover()
		return
	}

	switch ev.Type {
	case hal.EventPowerKey, hal.EventLidClose:
		if curPage == ui.PageCover {
			a.wakeFromCover()
		} else {
			a.enterCoverMode(ctx)
		}
		return
	case hal.EventLidOpen:
		if curPage == ui.PageCover {
			a.wakeFromCover()
		}
		return
	case hal.EventSwipeDown:
		// Global Kindle-style Pull-Down Control Center from ANY screen!
		if !ccOpen {
			a.mu.Lock()
			a.controlCenterOpen = true
			a.readerMenuOpen = false
			a.readerTOCOpen = false
			a.readerAaOpen = false
			a.mu.Unlock()
			a.RenderNow(hal.RefreshGray)
		}
		return
	case hal.EventSwipeUp:
		if ccOpen {
			a.mu.Lock()
			a.controlCenterOpen = false
			a.mu.Unlock()
			a.RenderNow(hal.RefreshFull)
			return
		}
		if curPage == ui.PageReader && a.readerAaOpen {
			a.mu.Lock()
			a.readerAaOpen = false
			a.mu.Unlock()
			a.RenderNow(hal.RefreshFull)
		}
		return
	case hal.EventSwipeLeft:
		if ccOpen || qrOpen {
			return
		}
		if curPage == ui.PageReader {
			if !readerOverlay {
				a.turnReaderPage(ctx, 1)
			}
		} else if curPage == ui.PageCover {
			a.stepCover(1)
		} else {
			a.cyclePage(1)
		}
		return
	case hal.EventSwipeRight:
		if ccOpen || qrOpen {
			return
		}
		if curPage == ui.PageReader {
			if !readerOverlay {
				a.turnReaderPage(ctx, -1)
			}
		} else if curPage == ui.PageCover {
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
	a.handleAction(ctx, hit, ev)
}

func (a *App) handleAction(ctx context.Context, hit string, ev hal.InputEvent) {
	// Prefix-routed dynamic actions first
	if strings.HasPrefix(hit, "book:open:") {
		if idx, err := strconv.Atoi(strings.TrimPrefix(hit, "book:open:")); err == nil {
			a.openBook(ctx, idx)
		}
		return
	}
	if strings.HasPrefix(hit, "toc:jump:") {
		if idx, err := strconv.Atoi(strings.TrimPrefix(hit, "toc:jump:")); err == nil {
			a.jumpChapter(ctx, idx)
		}
		return
	}
	if strings.HasPrefix(hit, "aa:size:") {
		if sz, err := strconv.Atoi(strings.TrimPrefix(hit, "aa:size:")); err == nil {
			a.updateReaderStyle(func(s *reader.StyleConfig) { s.FontSize = sz })
		}
		return
	}
	if strings.HasPrefix(hit, "aa:lh:") {
		if v, err := strconv.Atoi(strings.TrimPrefix(hit, "aa:lh:")); err == nil {
			a.updateReaderStyle(func(s *reader.StyleConfig) { s.LineSpacing = float64(v) / 100.0 })
		}
		return
	}
	if strings.HasPrefix(hit, "aa:margin:") {
		if mg, err := strconv.Atoi(strings.TrimPrefix(hit, "aa:margin:")); err == nil {
			a.updateReaderStyle(func(s *reader.StyleConfig) { s.MarginX = mg })
		}
		return
	}
	if strings.HasPrefix(hit, "aa:fr:") {
		if fr, err := strconv.Atoi(strings.TrimPrefix(hit, "aa:fr:")); err == nil {
			a.updateReaderStyle(func(s *reader.StyleConfig) { s.FullRefreshPages = fr })
		}
		return
	}
	if strings.HasPrefix(hit, "cal:day:") {
		if parsed, err := time.ParseInLocation("2006-01-02", strings.TrimPrefix(hit, "cal:day:"), a.loc); err == nil {
			a.mu.Lock()
			a.calSelectedDay = parsed
			a.calWeekAnchor = parsed
			a.calMonth = time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, a.loc)
			a.mu.Unlock()
			a.RenderNow(hal.RefreshGray)
		}
		return
	}
	if strings.HasPrefix(hit, "cal:jump:") {
		if parsed, err := time.ParseInLocation("2006-01-02", strings.TrimPrefix(hit, "cal:jump:"), a.loc); err == nil {
			a.mu.Lock()
			a.calSelectedDay = parsed
			a.calWeekAnchor = parsed
			a.calMonth = time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, a.loc)
			a.mu.Unlock()
			a.SetPage(ui.PageCalendar)
		}
		return
	}
	if strings.HasPrefix(hit, "aa:weight:") {
		if wt, err := strconv.Atoi(strings.TrimPrefix(hit, "aa:weight:")); err == nil {
			a.updateReaderStyle(func(s *reader.StyleConfig) { s.InkWeight = wt })
		}
		return
	}

	switch hit {
	// -------------------- GLOBAL PULL-DOWN CONTROL CENTER --------------------
	case "cc:open":
		a.mu.Lock()
		a.controlCenterOpen = true
		a.readerMenuOpen = false
		a.readerTOCOpen = false
		a.readerAaOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cc:close":
		a.mu.Lock()
		a.controlCenterOpen = false
		dark := a.darkMode
		a.mu.Unlock()
		if dark {
			a.RenderNow(hal.RefreshNight)
		} else {
			a.RenderNow(hal.RefreshFull)
		}
	case "cc:noop", "weread:qr_noop", "reader:noop", "toc:noop", "aa:noop":
		return
	case "cc:airplane":
		next := !a.sys.Network.AirplaneMode()
		_ = a.sys.Network.SetAirplaneMode(next)
		if next {
			a.ShowToast("已开启飞行模式（无线电已关闭）", 2*time.Second)
		} else {
			a.mu.Lock()
			a.userDisabledWiFi = false
			a.mu.Unlock()
			go func() {
				_ = a.sys.Network.EnsureConnected(12 * time.Second)
				a.renderPassive(hal.RefreshFast)
			}()
			a.ShowToast("已关闭飞行模式，正在恢复 Wi-Fi", 2*time.Second)
		}
	case "cc:wifi":
		if a.sys.Network.AirplaneMode() || !a.sys.Network.Status().Connected {
			a.mu.Lock()
			a.userDisabledWiFi = false
			a.mu.Unlock()
			_ = a.sys.Network.SetAirplaneMode(false)
			go func() {
				_ = a.sys.Network.EnsureConnected(12 * time.Second)
				a.RenderNow(hal.RefreshFast)
			}()
			a.ShowToast("正在开启并连接 Wi-Fi...", 2*time.Second)
		} else {
			a.mu.Lock()
			a.userDisabledWiFi = true
			a.mu.Unlock()
			_ = a.sys.Network.SetPowerSave(true)
			a.ShowToast("已手动关闭 Wi-Fi（可在控制中心重新开启）", 2*time.Second)
		}
	case "cc:dark_mode":
		a.mu.Lock()
		a.darkMode = !a.darkMode
		st := a.readerStore.Style()
		st.DarkMode = a.darkMode
		a.readerStore.SetStyle(st)
		a.mu.Unlock()
		a.RenderForceFull()
	case "cc:settings":
		a.SetPage(ui.PageSettings)
	case "cc:fl_minus":
		_ = a.sys.Power.SetFrontlight(a.sys.Power.Frontlight() - 1)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_plus":
		_ = a.sys.Power.SetFrontlight(a.sys.Power.Frontlight() + 1)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_0":
		_ = a.sys.Power.SetFrontlight(0)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_6":
		_ = a.sys.Power.SetFrontlight(6)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_12":
		_ = a.sys.Power.SetFrontlight(12)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_18":
		_ = a.sys.Power.SetFrontlight(18)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_24":
		_ = a.sys.Power.SetFrontlight(24)
		a.RenderNow(hal.RefreshFast)
	case "cc:fl_bar":
		a.mu.Lock()
		rect, ok := a.canvas.HitRect("cc:fl_bar")
		a.mu.Unlock()
		if ok && rect.Dx() > 0 {
			ratio := float64(ev.X-rect.Min.X) / float64(rect.Dx())
			level := int(math.Round(ratio * 24.0))
			if level < 0 {
				level = 0
			}
			if level > 24 {
				level = 24
			}
			_ = a.sys.Power.SetFrontlight(level)
			a.RenderNow(hal.RefreshFast)
		}
	case "cc:sync":
		a.mu.Lock()
		a.controlCenterOpen = false
		a.mu.Unlock()
		a.ShowToast("正在同步全部数据与书架...", 3*time.Second)
		go func() {
			rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			a.RefreshData(rctx)
			if a.wrClient.Session().LoggedIn() {
				a.syncWeReadShelf(rctx, false)
			}
			a.ShowToast("同步完成", 2*time.Second)
		}()
	case "cc:full_refresh":
		a.mu.Lock()
		a.controlCenterOpen = false
		a.mu.Unlock()
		a.RenderForceFull()
	case "cc:usb_mode":
		a.mu.Lock()
		a.controlCenterOpen = false
		a.mu.Unlock()
		if err := a.sys.Launcher.EnterUSBStorageMode(); err != nil {
			a.ShowToast(err.Error(), 4*time.Second)
		} else {
			a.ShowToast("USB 传输模式已激活，插入电脑数据线即可传书", 4*time.Second)
		}
	case "cc:cover":
		a.mu.Lock()
		a.controlCenterOpen = false
		a.mu.Unlock()
		a.enterCoverMode(ctx)

	// -------------------- MAIN NAVIGATION --------------------
	case "nav:dashboard":
		a.SetPage(ui.PageDashboard)
	case "cover:wake":
		a.wakeFromCover()
	case "nav:calendar":
		a.SetPage(ui.PageCalendar)
	case "nav:monitors":
		a.SetPage(ui.PageMonitors)
	case "nav:weread":
		a.mu.Lock()
		a.rebuildBookshelfLocked()
		a.mu.Unlock()
		a.SetPage(ui.PageWeReadShelf)
		// Auto-recover Skill API Key & shelf if user has valid cookies from an earlier login
		sess := a.wrClient.Session()
		if sess.LoggedIn() && sess.APIKey == "" {
			go func() {
				rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				a.syncWeReadShelf(rctx, true)
			}()
		}
	case "nav:cover":
		a.enterCoverMode(ctx)
	case "nav:settings":
		a.SetPage(ui.PageSettings)
	case "nav:server_config":
		if !a.simMode {
			_ = a.portal.StartStandalone()
			if !a.sys.Network.Status().Connected {
				go func() {
					_ = a.sys.Network.SetAirplaneMode(false)
					_ = a.sys.Network.EnsureConnected(15 * time.Second)
					_ = a.portal.StartStandalone()
					a.RenderNow(hal.RefreshGray)
				}()
			}
		}
		a.SetPage(ui.PageServerConfig)

	// -------------------- NATIVE WEREAD BOOKSHELF & QR LOGIN --------------------
	case "weread:qr_start", "weread:qr_refresh":
		a.startWeReadQR(ctx)
	case "weread:qr_close":
		a.stopWeReadQR()
		a.RenderNow(hal.RefreshFull)
	case "weread:sync":
		a.ShowToast("正在同步微信读书书架与本地书籍...", 3*time.Second)
		go func() {
			rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			a.syncWeReadShelf(rctx, true)
		}()
	case "weread:logout":
		a.stopWeReadQR()
		a.wrClient.Logout()
		a.mu.Lock()
		a.wrShelfPage = 0
		a.rebuildBookshelfLocked()
		a.mu.Unlock()
		a.ShowToast("已退出微信读书账号", 2*time.Second)
	case "shelf:prev":
		a.mu.Lock()
		if a.wrShelfPage > 0 {
			a.wrShelfPage--
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "shelf:next":
		a.mu.Lock()
		maxP := (len(a.wrBooks) - 1) / 6
		if a.wrShelfPage < maxP {
			a.wrShelfPage++
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)

	// -------------------- NATIVE 300 PPI READER ACTIONS --------------------
	case "reader:next":
		a.turnReaderPage(ctx, 1)
	case "reader:prev":
		a.turnReaderPage(ctx, -1)
	case "reader:toggle_menu":
		a.mu.Lock()
		a.readerMenuOpen = !a.readerMenuOpen
		a.readerTOCOpen = false
		a.readerAaOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "reader:close_overlays":
		a.mu.Lock()
		a.readerMenuOpen = false
		a.readerTOCOpen = false
		a.readerAaOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFull)
	case "reader:back":
		a.reportCurrentProgressAsync()
		a.mu.Lock()
		a.readerMenuOpen = false
		a.readerTOCOpen = false
		a.readerAaOpen = false
		a.rebuildBookshelfLocked()
		a.mu.Unlock()
		a.SetPage(ui.PageWeReadShelf)
	case "reader:open_toc":
		a.mu.Lock()
		a.readerTOCOpen = true
		a.readerMenuOpen = false
		a.readerAaOpen = false
		a.readerTOCPage = a.readerChapIdx / 13
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "toc:close":
		a.mu.Lock()
		a.readerTOCOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFull)
	case "toc:prev":
		a.mu.Lock()
		if a.readerTOCPage > 0 {
			a.readerTOCPage--
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFast)
	case "toc:next":
		a.mu.Lock()
		maxP := (len(a.readerChapters) - 1) / 13
		if a.readerTOCPage < maxP {
			a.readerTOCPage++
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFast)
	case "reader:open_aa":
		a.mu.Lock()
		a.readerAaOpen = true
		a.readerMenuOpen = false
		a.readerTOCOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "aa:close":
		a.mu.Lock()
		a.readerAaOpen = false
		a.mu.Unlock()
		a.RenderNow(hal.RefreshFull)
	case "reader:prev_chap":
		a.mu.Lock()
		target := a.readerChapIdx - 1
		a.mu.Unlock()
		if target >= 0 {
			a.jumpChapter(ctx, target)
		} else {
			a.ShowToast("已经是第一章", 2*time.Second)
		}
	case "reader:next_chap":
		a.mu.Lock()
		target := a.readerChapIdx + 1
		total := len(a.readerChapters)
		a.mu.Unlock()
		if target < total {
			a.jumpChapter(ctx, target)
		} else {
			a.ShowToast("已经是最后一章", 2*time.Second)
		}

	// -------------------- SERVER CONFIG & SYSTEM SETTINGS --------------------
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
			a.ShowToast("模拟器模式下请直接点击右侧「配置服务器/额度/日程」", 3*time.Second)
		} else if a.portal.IsRunning() && a.sys.Network.Status().Connected {
			a.portal.StopStandalone()
			a.ShowToast("网页配网服务已关闭", 2*time.Second)
		} else {
			a.ShowToast("正在连接 Wi-Fi 并开启 8088 配网端口...", 3*time.Second)
			go func() {
				_ = a.sys.Network.SetAirplaneMode(false)
				_ = a.sys.Network.EnsureConnected(15 * time.Second)
				if err := a.portal.StartStandalone(); err != nil {
					a.ShowToast("配网服务启动失败: "+err.Error(), 4*time.Second)
					return
				}
				wifi := a.sys.Network.Status()
				if wifi.IP != "" {
					a.ShowToast(fmt.Sprintf("配网就绪：http://%s:%d", wifi.IP, a.portal.Port()), 3*time.Second)
				} else {
					a.ShowToast("未获取到 Wi-Fi IP，请确认路由器已连接", 4*time.Second)
				}
			}()
		}
	case "act:toggle_standalone_boot":
		currentlyOn := a.sys.Launcher.StandaloneBootInstalled()
		if err := a.sys.Launcher.SetStandaloneBoot(!currentlyOn); err != nil {
			a.ShowToast(err.Error(), 4*time.Second)
		} else if !currentlyOn {
			a.ShowToast("已安装开机直进独立系统！重启即直接进入 InkOS", 4*time.Second)
		} else {
			a.ShowToast("已卸载开机直进，重启后恢复原厂系统", 4*time.Second)
		}
	case "cover:next", "act:cover_next":
		a.stepCover(1)
	case "cover:prev":
		a.stepCover(-1)
	case "cal:toggle_compact":
		a.mu.Lock()
		a.calCompact = !a.calCompact
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:prev":
		a.mu.Lock()
		if a.calCompact {
			a.calWeekAnchor = a.calWeekAnchor.AddDate(0, 0, -7)
		} else {
			a.calMonth = a.calMonth.AddDate(0, -1, 0)
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:next":
		a.mu.Lock()
		if a.calCompact {
			a.calWeekAnchor = a.calWeekAnchor.AddDate(0, 0, 7)
		} else {
			a.calMonth = a.calMonth.AddDate(0, 1, 0)
		}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:clear_day":
		a.mu.Lock()
		a.calSelectedDay = time.Time{}
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "cal:today":
		a.mu.Lock()
		now := time.Now().In(a.loc)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, a.loc)
		a.calMonth = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, a.loc)
		a.calWeekAnchor = today
		a.calSelectedDay = today
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)
	case "act:refresh":
		a.mu.Lock()
		a.userDisabledWiFi = false
		a.mu.Unlock()
		a.ShowToast("正在通过 Wi-Fi 同步最新数据...", 3*time.Second)
		go func() {
			rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			a.RefreshData(rctx)
			a.ShowToast("同步完成", 2*time.Second)
		}()
	case "act:full_refresh":
		a.RenderForceFull()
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
		nextM := a.refreshMin
		a.cfg.Device.RefreshIntervalMin = nextM
		a.mu.Unlock()
		updated := a.GetConfig()
		updated.Device.RefreshIntervalMin = nextM
		_ = config.Save(a.saveConfigPath(), updated)
		a.ShowToast(fmt.Sprintf("后台数据同步间隔已设为：%d 分钟", nextM), 2*time.Second)
	case "act:idle_lock_cycle":
		a.mu.Lock()
		switch a.idleLockSec {
		case 60:
			a.idleLockSec = 180
		case 180:
			a.idleLockSec = 300
		case 300:
			a.idleLockSec = 600
		case 600:
			a.idleLockSec = 1800
		case 1800:
			a.idleLockSec = 0
		default:
			a.idleLockSec = 60
		}
		nextSec := a.idleLockSec
		a.cfg.Device.IdleToCoverSec = nextSec
		a.mu.Unlock()
		updated := a.GetConfig()
		updated.Device.IdleToCoverSec = nextSec
		_ = config.Save(a.saveConfigPath(), updated)
		if nextSec <= 0 {
			a.ShowToast("自动锁屏已设为：从不自动锁屏", 2*time.Second)
		} else {
			a.ShowToast(fmt.Sprintf("自动锁屏时间已设为：%d 分钟", nextSec/60), 2*time.Second)
		}
	case "act:toggle_proxy":
		updated := a.GetConfig()
		if strings.TrimSpace(updated.Network.ProxyURL) == "" {
			a.ShowToast("未填写代理地址，请点击「扫码修改代理地址」填写", 3*time.Second)
			return
		}
		updated.Network.ProxyDisabled = !updated.Network.ProxyDisabled
		a.mu.Lock()
		a.cfg.Network.ProxyDisabled = updated.Network.ProxyDisabled
		a.mu.Unlock()
		_ = config.Save(a.saveConfigPath(), updated)
		a.mgr.UpdateConfig(updated)
		a.wrClient.SetHTTPClient(providers.NewHTTPClient(updated.Network))
		if updated.Network.ProxyDisabled {
			a.ShowToast("网络代理已关闭（直连模式），正在重新同步...", 3*time.Second)
		} else {
			a.ShowToast("网络代理已开启 ("+updated.Network.ProxyURL+")，正在同步...", 3*time.Second)
		}
		go func() {
			rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			a.RefreshData(rctx)
			a.ShowToast("同步完成", 2*time.Second)
		}()
	case "act:cover_bl_cycle":
		a.mu.Lock()
		switch a.coverBacklightS {
		case 5:
			a.coverBacklightS = 15
		case 15:
			a.coverBacklightS = 30
		case 30:
			a.coverBacklightS = -1
		default:
			a.coverBacklightS = 5
		}
		nextS := a.coverBacklightS
		a.cfg.Device.CoverBacklightOffSec = nextS
		a.mu.Unlock()
		updated := a.GetConfig()
		updated.Device.CoverBacklightOffSec = nextS
		_ = config.Save(a.saveConfigPath(), updated)
		if nextS < 0 {
			a.ShowToast("封面背光已设为：常亮不自动熄灭", 2*time.Second)
		} else {
			a.ShowToast(fmt.Sprintf("进入封面 %d 秒后自动关闭背光", nextS), 2*time.Second)
		}
	case "act:reboot":
		a.ShowToast("正在安全重启 Kindle...", 3*time.Second)
		if err := a.sys.Power.Reboot(); err != nil {
			a.ShowToast(err.Error(), 3*time.Second)
		}
	case "act:poweroff":
		a.mu.Lock()
		a.cancelCoverBLTimerLocked()
		a.shutdownCoverArt = true
		a.controlCenterOpen = false
		a.toast = ""
		a.mu.Unlock()
		// Paint pure text-free full-bleed artwork onto E-Ink BEFORE cutting power!
		a.RenderForceFull()
		if !a.simMode {
			_ = a.sys.Network.SetPowerSave(true)
		}
		if err := a.sys.Power.PowerOff(); err != nil {
			a.ShowToast("关机失败: "+err.Error(), 3*time.Second)
		}
	case "act:restore_amazon":
		a.ShowToast("正在临时恢复亚马逊原厂界面...", 3*time.Second)
		if err := a.sys.Launcher.RestoreAmazonFramework(); err != nil {
			a.ShowToast(err.Error(), 4*time.Second)
		}
	}
}

// ============================================================================
// NATIVE WEREAD & 300 PPI READER ENGINE CONTROLLER
// ============================================================================

func (a *App) rebuildBookshelfLocked() {
	var list []weread.Book
	seen := map[string]bool{}

	if a.wrClient.Session().LoggedIn() {
		for _, b := range a.wrClient.LoadCachedShelf() {
			if !seen[b.BookID] {
				seen[b.BookID] = true
				list = append(list, b)
			}
		}
	}
	for _, b := range weread.ScanLocalBooks(a.cfg.WeRead.LocalBookDirs) {
		if !seen[b.BookID] {
			seen[b.BookID] = true
			list = append(list, b)
		}
	}
	// Show built-in Chinese sample books when not yet logged into WeRead (or shelf empty)
	if len(list) == 0 || !a.wrClient.Session().LoggedIn() {
		for _, b := range weread.DemoBooks() {
			if !seen[b.BookID] {
				seen[b.BookID] = true
				list = append(list, b)
			}
		}
	}
	// Overlay persisted local reading progress
	for i := range list {
		if prog, ok := a.readerStore.GetProgress(list[i].BookID); ok {
			if prog.ProgressPct > 0 {
				list[i].ProgressPct = prog.ProgressPct
			}
			if prog.ChapterUID > 0 {
				list[i].CurrentChapUID = prog.ChapterUID
			}
		}
	}
	a.wrBooks = list
}

func (a *App) startWeReadQR(parentCtx context.Context) {
	a.stopWeReadQR()
	qctx, cancel := context.WithTimeout(parentCtx, 3*time.Minute)

	a.mu.Lock()
	a.wrQRCancel = cancel
	a.wrQRActive = true
	a.wrQRURL = ""
	a.wrQRHint = "正在连接微信读书官方服务器获取二维码..."
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)

	go func() {
		defer cancel()
		if !a.simMode {
			_ = a.sys.Network.EnsureConnected(12 * time.Second)
		}
		qs, err := a.wrClient.StartQRLogin(qctx)
		if err != nil {
			a.mu.Lock()
			if a.wrQRActive {
				a.wrQRHint = "获取二维码失败: " + err.Error()
			}
			a.mu.Unlock()
			a.RenderNow(hal.RefreshFast)
			return
		}

		a.mu.Lock()
		if !a.wrQRActive {
			a.mu.Unlock()
			return
		}
		a.wrQRURL = qs.QRURL
		a.wrQRHint = "请使用手机微信扫描上方二维码"
		a.mu.Unlock()
		a.RenderNow(hal.RefreshGray)

		ticker := time.NewTicker(2200 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-qctx.Done():
				return
			case <-ticker.C:
				ok, hint, err := a.wrClient.PollQRLogin(qctx, qs)
				if err != nil {
					a.mu.Lock()
					if a.wrQRActive {
						a.wrQRHint = err.Error()
					}
					a.mu.Unlock()
					a.RenderNow(hal.RefreshFast)
					return
				}
				if ok {
					a.mu.Lock()
					a.wrQRActive = false
					a.wrQRURL = ""
					a.mu.Unlock()
					a.ShowToast(hint, 3*time.Second)
					sctx, scancel := context.WithTimeout(context.Background(), 25*time.Second)
					a.syncWeReadShelf(sctx, true)
					scancel()
					return
				}
				a.mu.Lock()
				changed := a.wrQRActive && hint != "" && hint != a.wrQRHint
				if changed {
					a.wrQRHint = hint
				}
				a.mu.Unlock()
				if changed {
					a.RenderNow(hal.RefreshFast)
				}
			}
		}
	}()
}

func (a *App) stopWeReadQR() {
	a.mu.Lock()
	cancel := a.wrQRCancel
	a.wrQRCancel = nil
	a.wrQRActive = false
	a.wrQRURL = ""
	a.wrQRHint = ""
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) syncWeReadShelf(ctx context.Context, showFeedback bool) {
	if a.wrClient.Session().LoggedIn() {
		if _, err := a.wrClient.SyncShelf(ctx); err != nil {
			a.mu.Lock()
			a.rebuildBookshelfLocked()
			a.mu.Unlock()
			if showFeedback {
				a.ShowToast("云端书架同步失败: "+err.Error(), 4*time.Second)
			}
			return
		}
	}
	a.mu.Lock()
	a.rebuildBookshelfLocked()
	cnt := len(a.wrBooks)
	a.mu.Unlock()
	if showFeedback {
		a.ShowToast(fmt.Sprintf("书架已同步，共 %d 本书", cnt), 2*time.Second)
	} else {
		a.RenderNow(hal.RefreshGray)
	}
}

func (a *App) openBook(ctx context.Context, idx int) {
	a.mu.Lock()
	if idx < 0 || idx >= len(a.wrBooks) {
		a.mu.Unlock()
		return
	}
	bk := a.wrBooks[idx]
	a.mu.Unlock()

	var chaps []weread.Chapter
	var localContents []*weread.ChapterContent
	var err error

	switch bk.Format {
	case "demo":
		chaps = weread.DemoCatalog(bk.BookID)
	case "local":
		chaps, localContents, err = weread.LoadLocalBook(bk)
	default:
		a.ShowToast("正在从微信读书加载目录...", 4*time.Second)
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		chaps, err = a.wrClient.FetchCatalog(rctx, bk.BookID)
		cancel()
	}
	if err != nil || len(chaps) == 0 {
		msg := "无法打开书籍"
		if err != nil {
			msg = "加载目录失败: " + err.Error()
		}
		a.ShowToast(msg, 4*time.Second)
		return
	}

	// Restore chapter & page from saved progress
	chapIdx := 0
	pageIdx := 0
	if prog, ok := a.readerStore.GetProgress(bk.BookID); ok {
		if prog.ChapterIdx >= 0 && prog.ChapterIdx < len(chaps) {
			chapIdx = prog.ChapterIdx
			pageIdx = prog.PageIdx
		}
	} else if bk.CurrentChapUID > 0 {
		for i, ch := range chaps {
			if ch.ChapterUID == bk.CurrentChapUID {
				chapIdx = i
				break
			}
		}
	}

	a.mu.Lock()
	a.readerBook = bk
	a.readerChapters = chaps
	a.readerLocalChaps = localContents
	a.readerMenuOpen = false
	a.readerTOCOpen = false
	a.readerAaOpen = false
	a.controlCenterOpen = false
	a.readerOpenedAt = time.Now()
	a.mu.Unlock()

	a.loadChapterAndRender(ctx, chapIdx, pageIdx, true)
}

func (a *App) jumpChapter(ctx context.Context, chapIdx int) {
	a.mu.Lock()
	a.readerTOCOpen = false
	a.readerMenuOpen = false
	a.mu.Unlock()
	a.loadChapterAndRender(ctx, chapIdx, 0, true)
}

func (a *App) loadChapterAndRender(ctx context.Context, chapIdx, targetPage int, fullRefresh bool) {
	a.mu.Lock()
	if chapIdx < 0 || chapIdx >= len(a.readerChapters) {
		a.mu.Unlock()
		return
	}
	bk := a.readerBook
	ch := a.readerChapters[chapIdx]
	localChaps := a.readerLocalChaps
	a.mu.Unlock()

	var content *weread.ChapterContent
	var err error
	switch bk.Format {
	case "demo":
		content = weread.DemoChapterContent(bk.BookID, ch)
	case "local":
		if chapIdx < len(localChaps) {
			content = localChaps[chapIdx]
		}
	default:
		a.ShowToast("正在加载「"+ch.Title+"」...", 3*time.Second)
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		content, err = a.wrClient.FetchChapterContent(rctx, &bk, ch)
		cancel()
	}
	if err != nil || content == nil {
		msg := "章节加载失败"
		if err != nil {
			msg = "章节加载失败: " + err.Error()
		}
		a.ShowToast(msg, 4*time.Second)
		return
	}

	style := a.readerStore.Style()
	layout := reader.DefaultLayout(a.canvas.Width(), a.canvas.Height())
	pages := reader.TypesetChapter(a.canvas.Fonts, layout, ch.Title, content.Paragraphs, style)
	if targetPage < 0 {
		targetPage = len(pages) - 1
	}
	if targetPage >= len(pages) {
		targetPage = len(pages) - 1
	}
	if targetPage < 0 {
		targetPage = 0
	}

	a.mu.Lock()
	a.readerBook = bk // keep updated PSVTS/PCLTS/Format tokens
	a.readerChapIdx = chapIdx
	a.readerContent = content
	a.readerPages = pages
	a.readerPageIdx = targetPage
	a.page = ui.PageReader
	a.toast = ""
	a.persistReaderProgressLocked()
	a.mu.Unlock()

	mode := hal.RefreshFast
	if fullRefresh {
		mode = hal.RefreshFull
	}
	a.RenderNow(mode)
	a.reportCurrentProgressAsync()
}

func (a *App) turnReaderPage(ctx context.Context, delta int) {
	a.mu.Lock()
	nextPage := a.readerPageIdx + delta
	totalPages := len(a.readerPages)
	chapIdx := a.readerChapIdx
	totalChaps := len(a.readerChapters)
	style := a.readerStore.Style()

	if nextPage >= 0 && nextPage < totalPages {
		a.readerPageIdx = nextPage
		a.readerPageTurns++
		needFull := style.FullRefreshPages > 0 && a.readerPageTurns >= style.FullRefreshPages
		if needFull {
			a.readerPageTurns = 0
		}
		a.persistReaderProgressLocked()
		a.mu.Unlock()

		mode := hal.RefreshFast
		if needFull {
			mode = hal.RefreshFull
		}
		a.RenderNow(mode)
		a.reportCurrentProgressAsync()
		return
	}
	a.mu.Unlock()

	if delta > 0 {
		if chapIdx+1 < totalChaps {
			a.loadChapterAndRender(ctx, chapIdx+1, 0, false)
		} else {
			a.ShowToast("已读至全书末尾", 2*time.Second)
		}
	} else {
		if chapIdx-1 >= 0 {
			a.loadChapterAndRender(ctx, chapIdx-1, -1, false)
		} else {
			a.ShowToast("已经是第一页", 2*time.Second)
		}
	}
}

func (a *App) updateReaderStyle(fn func(s *reader.StyleConfig)) {
	st := a.readerStore.Style()
	fn(&st)
	st.Normalize()
	a.readerStore.SetStyle(st)

	a.mu.Lock()
	if a.readerContent != nil && a.readerChapIdx >= 0 && a.readerChapIdx < len(a.readerChapters) {
		curOff := 0
		if a.readerPageIdx >= 0 && a.readerPageIdx < len(a.readerPages) {
			curOff = a.readerPages[a.readerPageIdx].StartOffset
		}
		ch := a.readerChapters[a.readerChapIdx]
		layout := reader.DefaultLayout(a.canvas.Width(), a.canvas.Height())
		pages := reader.TypesetChapter(a.canvas.Fonts, layout, ch.Title, a.readerContent.Paragraphs, st)
		newIdx := 0
		for i, p := range pages {
			if p.StartOffset <= curOff {
				newIdx = i
			} else {
				break
			}
		}
		a.readerPages = pages
		a.readerPageIdx = newIdx
		a.persistReaderProgressLocked()
	}
	a.mu.Unlock()
	a.RenderNow(hal.RefreshGray)
}

func (a *App) computeBookPctLocked() int {
	totalChaps := len(a.readerChapters)
	if totalChaps == 0 {
		return a.readerBook.ProgressPct
	}
	pageFrac := 0.0
	if len(a.readerPages) > 0 {
		pageFrac = float64(a.readerPageIdx+1) / float64(len(a.readerPages))
	}
	pct := int(math.Round((float64(a.readerChapIdx) + pageFrac) / float64(totalChaps) * 100.0))
	if pct < 1 {
		pct = 1
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

func (a *App) persistReaderProgressLocked() {
	if a.readerBook.BookID == "" || a.readerChapIdx < 0 || a.readerChapIdx >= len(a.readerChapters) {
		return
	}
	ch := a.readerChapters[a.readerChapIdx]
	off := 0
	if a.readerPageIdx >= 0 && a.readerPageIdx < len(a.readerPages) {
		off = a.readerPages[a.readerPageIdx].StartOffset
	}
	pct := a.computeBookPctLocked()
	a.readerBook.ProgressPct = pct
	a.readerStore.SaveProgress(reader.BookProgress{
		BookID:      a.readerBook.BookID,
		Title:       a.readerBook.Title,
		ChapterIdx:  a.readerChapIdx,
		ChapterUID:  ch.ChapterUID,
		PageIdx:     a.readerPageIdx,
		CharOffset:  off,
		ProgressPct: pct,
	})
}

func (a *App) reportCurrentProgressAsync() {
	a.mu.Lock()
	bk := a.readerBook
	if bk.Format == "demo" || bk.Format == "local" || !a.wrClient.Session().LoggedIn() || a.sys.Network.AirplaneMode() {
		a.mu.Unlock()
		return
	}
	if a.readerChapIdx < 0 || a.readerChapIdx >= len(a.readerChapters) || a.readerPageIdx < 0 || a.readerPageIdx >= len(a.readerPages) {
		a.mu.Unlock()
		return
	}
	ch := a.readerChapters[a.readerChapIdx]
	pg := a.readerPages[a.readerPageIdx]
	pct := a.computeBookPctLocked()
	elapsed := int(time.Since(a.readerOpenedAt).Seconds())
	if elapsed < 5 {
		elapsed = 15
	}
	a.readerOpenedAt = time.Now()
	a.mu.Unlock()

	go func() {
		rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = a.wrClient.ReportReadProgress(rctx, bk, ch, pg.StartOffset, pct, elapsed, pg.Summary)
	}()
}

// ============================================================================
// COVER, PAGE CYCLING & MAIN EVENT LOOP
// ============================================================================

func (a *App) cancelCoverBLTimerLocked() {
	if a.coverBLTimer != nil {
		a.coverBLTimer.Stop()
		a.coverBLTimer = nil
	}
}

func (a *App) scheduleCoverBacklightOffLocked() {
	a.cancelCoverBLTimerLocked()
	delay := a.coverBacklightS
	if delay <= 0 {
		return
	}
	a.coverBLTimer = time.AfterFunc(time.Duration(delay)*time.Second, func() {
		a.mu.Lock()
		stillCover := a.page == ui.PageCover && !a.shutdownCoverArt
		a.mu.Unlock()
		if stillCover {
			cur := a.sys.Power.Frontlight()
			if cur > 0 {
				a.mu.Lock()
				a.savedFrontlight = cur
				a.mu.Unlock()
				_ = a.sys.Power.SetFrontlight(0)
			}
		}
	})
}

func (a *App) restoreSavedFrontlight() {
	a.mu.Lock()
	saved := a.savedFrontlight
	a.mu.Unlock()
	if saved > 0 && a.sys.Power.Frontlight() == 0 {
		_ = a.sys.Power.SetFrontlight(saved)
	}
}

func (a *App) ensureWiFiOnWakeAsync() {
	a.mu.Lock()
	skip := a.simMode || a.userDisabledWiFi || a.sys.Network.AirplaneMode()
	a.mu.Unlock()
	if skip || a.sys.Network.Status().Connected {
		return
	}
	go func() {
		if err := a.sys.Network.EnsureConnected(12 * time.Second); err == nil {
			a.renderPassive(hal.RefreshFast)
		}
	}()
}

func (a *App) wakeFromCover() {
	a.mu.Lock()
	a.cancelCoverBLTimerLocked()
	a.shutdownCoverArt = false
	a.page = ui.PageDashboard
	a.lastInteract = time.Now().In(a.loc)
	dark := a.darkMode
	a.mu.Unlock()

	a.restoreSavedFrontlight()
	a.ensureWiFiOnWakeAsync()
	if dark {
		a.RenderNow(hal.RefreshNight)
	} else {
		a.RenderNow(hal.RefreshFull)
	}
}

func (a *App) stepCover(delta int) {
	a.restoreSavedFrontlight()
	a.mu.Lock()
	a.covers.Rescan()
	a.coverManualIdx += delta
	a.scheduleCoverBacklightOffLocked()
	dark := a.darkMode
	a.mu.Unlock()
	if dark {
		a.RenderNow(hal.RefreshNight)
	} else {
		a.RenderNow(hal.RefreshFull)
	}
}

func (a *App) cyclePage(delta int) {
	order := []ui.Page{ui.PageDashboard, ui.PageCalendar, ui.PageMonitors, ui.PageWeReadShelf, ui.PageSettings}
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
	dark := a.darkMode
	a.mu.Unlock()
	if dark {
		a.RenderNow(hal.RefreshNight)
	} else {
		a.RenderNow(hal.RefreshFull)
	}
}

func (a *App) enterCoverMode(ctx context.Context) {
	curFL := a.sys.Power.Frontlight()
	a.mu.Lock()
	if curFL > 0 {
		a.savedFrontlight = curFL
	}
	a.page = ui.PageCover
	a.shutdownCoverArt = false
	a.controlCenterOpen = false
	a.scheduleCoverBacklightOffLocked()
	dark := a.darkMode
	a.mu.Unlock()

	if dark {
		a.RenderNow(hal.RefreshNight)
	} else {
		a.RenderNow(hal.RefreshFull)
	}
	// Keep CPU in lightweight Go select-idle so touchscreen wake, swipe cover switching,
	// and real-time minute clock updates work instantaneously!
}

func nextMinuteDelay(now time.Time) time.Duration {
	next := now.Truncate(time.Minute).Add(time.Minute).Add(250 * time.Millisecond)
	d := time.Until(next)
	if d < 500*time.Millisecond {
		d = time.Minute
	}
	return d
}

func (a *App) Run(ctx context.Context) error {
	// Initial paint with cached data so screen is instant on boot
	a.RenderForceFull()

	// Immediate initial Wi-Fi sync (wait briefly for Kindle wifid + DNS ready after standalone boot)
	go func() {
		if !a.simMode && !a.sys.Network.AirplaneMode() {
			_ = a.sys.Network.EnsureConnected(20 * time.Second)
		}
		rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		a.RefreshData(rctx)
		if a.wrClient.Session().LoggedIn() {
			a.syncWeReadShelf(rctx, false)
		}
		a.renderPassive(hal.RefreshGray)
	}()

	// Exact minute-boundary timer so BOTH lock screen (PageCover) and active pages
	// flip HH:MM right on the :00 second of every minute with zero lag and zero flash!
	minuteTimer := time.NewTimer(nextMinuteDelay(time.Now().In(a.loc)))
	defer minuteTimer.Stop()

	// Lightweight 15s housekeeping ticker for auto-lock timeout & periodic background sync
	houseTick := time.NewTicker(15 * time.Second)
	defer houseTick.Stop()

	lastSync := time.Now()
	lastMin := time.Now().In(a.loc).Minute()

	for {
		select {
		case <-ctx.Done():
			a.stopWeReadQR()
			return nil
		case ev := <-a.sys.Input.Events():
			a.HandleEvent(ctx, ev)
		case <-minuteTimer.C:
			now := time.Now().In(a.loc)
			minuteTimer.Reset(nextMinuteDelay(now))
			if now.Minute() != lastMin {
				lastMin = now.Minute()
				a.mu.Lock()
				curPage := a.page
				dark := a.darkMode
				skipClock := curPage == ui.PageReader || a.shutdownCoverArt
				a.mu.Unlock()
				if !skipClock {
					// On lock-screen cover, refresh silently every minute; use crisp GC16_FAST once per hour
					// (in light mode only) so moving watch hands never accumulate micro-ghosting overnight.
					mode := hal.RefreshFast
					if curPage == ui.PageCover && now.Minute() == 0 && !dark {
						mode = hal.RefreshGray
					}
					a.renderPassive(mode)
				}
			}
		case <-houseTick.C:
			now := time.Now().In(a.loc)
			a.mu.Lock()
			refreshDur := time.Duration(a.refreshMin) * time.Minute
			idleSec := a.idleLockSec
			idleElapsed := now.Sub(a.lastInteract)
			curPage := a.page
			a.mu.Unlock()

			// Periodic Wi-Fi data sync (silent redraw, never interrupts active reading or shutdown artwork)
			if time.Since(lastSync) >= refreshDur && !a.sys.Network.AirplaneMode() {
				lastSync = time.Now()
				go func() {
					rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
					defer cancel()
					a.RefreshData(rctx)
					a.mu.Lock()
					skipRedraw := a.page == ui.PageReader || a.shutdownCoverArt
					a.mu.Unlock()
					if !skipRedraw {
						a.renderPassive(hal.RefreshFast)
					}
				}()
			}

			// Auto switch to power-saving cover when idle (never interrupt active reading or open web config portal!)
			effectiveIdle := time.Duration(idleSec) * time.Second
			if curPage == ui.PageReader && effectiveIdle > 0 {
				effectiveIdle *= 3
			}
			portalBusy := a.portal.IsRunning() || curPage == ui.PageServerConfig
			if !a.simMode && !portalBusy && effectiveIdle > 0 && curPage != ui.PageCover && !a.shutdownCoverArt && idleElapsed >= effectiveIdle {
				a.enterCoverMode(ctx)
				continue
			}

			// Safety net in case system clock jumped (e.g. NTP sync right after Wi-Fi connects on boot)
			if now.Minute() != lastMin {
				lastMin = now.Minute()
				minuteTimer.Reset(nextMinuteDelay(now))
				a.mu.Lock()
				skipClock := a.page == ui.PageReader || a.shutdownCoverArt
				a.mu.Unlock()
				if !skipClock {
					a.renderPassive(hal.RefreshFast)
				}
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
		"dark_mode":       a.darkMode,
		"control_center":  a.controlCenterOpen,
		"airplane_mode":   a.sys.Network.AirplaneMode(),
		"weread_logged":   a.wrClient.Session().LoggedIn(),
		"device":          fmt.Sprintf("%s (%dx%d)", a.cfg.Device.Name, a.cfg.Device.Width, a.cfg.Device.Height),
	}
}
