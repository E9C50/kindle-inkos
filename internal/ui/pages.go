package ui

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/providers"
	"kindle-inkos/internal/reader"
	"kindle-inkos/internal/weread"
)

type Page int

const (
	PageDashboard Page = iota
	PageCalendar
	PageMonitors
	PageCover
	PageSettings
	PageServerConfig
	PageWeReadShelf
	PageReader
)

type RenderState struct {
	Page             Page
	Now              time.Time
	CalMonth         time.Time
	CalCompact       bool
	CalWeekAnchor    time.Time
	CalSelectedDay   time.Time
	Snapshot         providers.Snapshot
	Battery          hal.BatteryStatus
	WiFi             hal.WiFiStatus
	Frontlight       int
	RefreshCount     int
	FullRefreshCnt   int
	CoverIndex       int
	CoverName        string
	CoverBacklightS  int
	IdleLockSec      int
	StatusToast      string
	RefreshInterval  int
	OverlayMode      string
	PortalURL        string
	PortalRunning    bool
	Config           *config.Config
	Covers           *CoverManager
	ShutdownCoverArt bool

	// Global OS controls (Control Center + Night Mode + Airplane Mode)
	ControlCenterOpen bool
	DarkMode          bool
	AirplaneMode      bool
	StandaloneBoot    bool

	// Native WeRead Bookshelf state
	WeReadLoggedIn  bool
	WeReadUserName  string
	WeReadBooks     []weread.Book
	WeReadShelfPage int
	LastReadBookID  string
	WeReadQRActive  bool
	WeReadQRURL     string
	WeReadQRHint    string

	// Native 300 PPI Reader state
	ReaderBook       weread.Book
	ReaderChapters   []weread.Chapter
	ReaderChapIdx    int
	ReaderChapTitle  string
	ReaderPage       reader.Page
	ReaderPageIdx    int
	ReaderTotalPages int
	ReaderBookPct    int
	ReaderStyle      reader.StyleConfig
	ReaderMenuOpen   bool
	ReaderTOCOpen    bool
	ReaderTOCPage    int
	ReaderAaOpen     bool
}

func Render(c *Canvas, st RenderState) {
	if st.ShutdownCoverArt {
		st.Covers.RenderPureShutdownCover(c, st.Config.Cover, st.CoverIndex)
		return
	}
	switch st.Page {
	case PageCover:
		st.Covers.RenderCover(c, st.Config.Cover, st.Snapshot, st.Battery, st.Now, st.CoverIndex)
	case PageReader:
		drawReaderPage(c, st)
	default:
		c.Clear(InkWhite)
		drawStatusBar(c, st)

		switch st.Page {
		case PageDashboard:
			drawDashboardPage(c, st)
		case PageCalendar:
			drawCalendarPage(c, st)
		case PageMonitors:
			drawMonitorsPage(c, st)
		case PageSettings:
			drawSettingsPage(c, st)
		case PageServerConfig:
			drawServerConfigPage(c, st)
		case PageWeReadShelf:
			drawWeReadShelfPage(c, st)
		}

		drawBottomDock(c, st.Page)
	}

	if st.ControlCenterOpen {
		DrawControlCenter(c, st)
	}
	if st.StatusToast != "" {
		drawToast(c, st.StatusToast)
	}
	if st.DarkMode {
		c.ApplyDarkMode()
	}
}

func drawStatusBar(c *Canvas, st RenderState) {
	w := c.Width()
	const barH = 62
	c.FillRect(0, 0, w, barH, InkWhite)
	c.HLine(0, barH, w, 2, InkBlack)

	// Tap anywhere on the top status bar to pull down Global Control Center
	c.AddHit("cc:open", 0, 0, w, barH)

	// Left: OS badge + date (all optically vertically centered in 0..62)
	pw := c.DrawPill(28, (barH-34)/2, "INK·OS", 18, InkBlack, InkWhite, false)
	c.DrawTextVCentered(28+pw+14, 0, barH, formatCNDate(st.Now)+" "+weekdayCN(st.Now.Weekday()), FontBold, 23, InkBlack)

	// Exact Center: Pull-down Control Center prompt
	c.DrawTextBoxCentered(0, 0, w, barH, "控制中心 ▼", FontBold, 20, InkMid)

	// Right: Current Time + WiFi/Airplane + tightly spaced Battery Icon & Percentage (NO frontlight!)
	battStr := "--%"
	if st.Battery.Percent >= 0 {
		battStr = fmt.Sprintf("%d%%", st.Battery.Percent)
	}
	battTextW := c.Fonts.MeasureString(FontMono, 22, battStr)
	c.DrawTextRightVCentered(w-28, 0, barH, battStr, FontMono, 22, InkBlack)

	// Crisp 10px gap between battery icon (50px incl. terminal nub) and percentage text
	battIconX := w - 28 - battTextW - 10 - 50
	c.DrawBatteryIcon(battIconX, (barH-22)/2, st.Battery.Percent, st.Battery.Charging)

	var timeRightX int
	if st.AirplaneMode {
		airW := c.Fonts.MeasureString(FontBold, 17, "飞行") + 32
		airX := battIconX - 14 - airW
		c.DrawPill(airX, (barH-33)/2, "飞行", 17, InkBlack, InkWhite, false)
		timeRightX = airX - 18
	} else {
		wifiCX := battIconX - 28
		c.DrawWiFiIcon(wifiCX, barH/2+11, st.WiFi.Connected)
		timeRightX = wifiCX - 34
	}

	c.DrawTextRightVCentered(timeRightX, 0, barH, st.Now.Format("15:04"), FontMono, 23, InkBlack)
}

func drawBottomDock(c *Canvas, active Page) {
	w, h := c.Width(), c.Height()
	dockY := h - 108
	c.FillRect(0, dockY, w, 108, InkWhite)
	c.HLine(0, dockY, w, 2, InkBlack)

	items := []struct {
		id    string
		label string
		sub   string
		page  Page
	}{
		{"nav:dashboard", "概览", "HOME", PageDashboard},
		{"nav:calendar", "日历", "PLAN", PageCalendar},
		{"nav:monitors", "监控", "STAT", PageMonitors},
		{"nav:weread", "微读", "BOOK", PageWeReadShelf},
		{"nav:cover", "封面", "SLEEP", PageCover},
		{"nav:settings", "设置", "SYS", PageSettings},
	}

	slotW := (w - 32) / len(items)
	for i, it := range items {
		x := 16 + i*slotW
		bx, by, bw, bh := x+6, dockY+14, slotW-12, 80
		isActive := active == it.page || (active == PageServerConfig && it.page == PageSettings)
		if isActive {
			c.FillRoundedRect(bx, by, bw, bh, 14, InkBlack)
			c.DrawTextBoxCentered(bx, by+6, bw, 44, it.label, FontBold, 28, InkWhite)
			c.DrawTextBoxCentered(bx, by+48, bw, 24, it.sub, FontMono, 15, InkLight)
		} else {
			c.FillRoundedRect(bx, by, bw, bh, 14, InkWhite)
			c.StrokeRoundedRect(bx, by, bw, bh, 14, 2, InkRule)
			c.DrawTextBoxCentered(bx, by+6, bw, 44, it.label, FontBold, 28, InkBlack)
			c.DrawTextBoxCentered(bx, by+48, bw, 24, it.sub, FontMono, 15, InkMid)
		}
		c.AddHit(it.id, x, dockY, slotW, 108)
	}
}

func drawToast(c *Canvas, msg string) {
	tw := c.Fonts.MeasureString(FontBold, 22, msg)
	bw := clampInt(tw+56, 220, c.Width()-80)
	bx := (c.Width() - bw) / 2
	by := c.Height() - 168
	c.FillRoundedRect(bx, by, bw, 48, 24, InkBlack)
	c.DrawTextBoxCentered(bx, by, bw, 48, c.Fonts.Truncate(FontBold, 22, msg, bw-36), FontBold, 22, InkWhite)
}

// ============================================================================
// PAGE 0: DASHBOARD (1072 x 1448)
// ============================================================================

func drawDashboardPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2

	// 1. HERO BAND: Clock + Weather (y: 80..366)
	heroY, heroH := 80, 286
	clockW := 520
	// Left Clock Card
	c.FillRoundedRect(pad, heroY, clockW, heroH, 18, InkWhite)
	c.StrokeRoundedRect(pad, heroY, clockW, heroH, 18, 2, InkBlack)

	c.DrawText(pad+28, heroY+20, st.Now.Format("15:04"), FontBold, 142, InkBlack)
	c.DrawText(pad+34, heroY+182, fmt.Sprintf("%04d年%02d月%02d日  ·  %s", st.Now.Year(), st.Now.Month(), st.Now.Day(), weekdayCN(st.Now.Weekday())), FontBold, 26, InkDark)

	// Quick action pills inside bottom of clock card
	c.DrawPill(pad+32, heroY+226, "刷新数据", 20, InkTint, InkBlack, true)
	c.AddHit("act:refresh", pad+28, heroY+220, 148, 48)
	c.DrawPill(pad+188, heroY+226, "省电封面", 20, InkTint, InkBlack, true)
	c.AddHit("nav:cover", pad+184, heroY+220, 148, 48)
	c.DrawPill(pad+344, heroY+226, "微信读书", 20, InkBlack, InkWhite, false)
	c.AddHit("nav:weread", pad+340, heroY+220, 148, 48)

	// Right Weather Card
	wx := pad + clockW + 20
	ww := w - clockW - 20
	c.FillRoundedRect(wx, heroY, ww, heroH, 18, InkTint)
	c.StrokeRoundedRect(wx, heroY, ww, heroH, 18, 2, InkBlack)

	wd := st.Snapshot.Weather
	c.DrawWeatherIcon(wx+68, heroY+74, 76, wd.Icon)
	if wd.Condition != "" && wd.Condition != "离线" {
		c.DrawText(wx+134, heroY+22, fmt.Sprintf("%s°", formatTempInt(wd.TempC)), FontBold, 78, InkBlack)
		c.DrawText(wx+276, heroY+34, wd.City, FontBold, 28, InkBlack)
		c.DrawText(wx+276, heroY+72, wd.Condition, FontRegular, 24, InkDark)
		c.DrawText(wx+28, heroY+124, fmt.Sprintf("体感 %s°  ·  %s° / %s°  ·  湿度 %d%%  ·  风 %.0fkm/h",
			formatTempInt(wd.FeelsLikeC), formatTempInt(wd.TodayMin), formatTempInt(wd.TodayMax), wd.HumidityPct, wd.WindKmh), FontRegular, 20, InkDark)
	} else {
		c.DrawText(wx+134, heroY+38, "--°", FontBold, 72, InkBlack)
		c.DrawText(wx+260, heroY+44, wd.City, FontBold, 28, InkBlack)
		c.DrawText(wx+260, heroY+82, "等待 Wi-Fi 同步", FontRegular, 22, InkMid)
	}

	c.HLine(wx+24, heroY+164, ww-48, 1, InkRule)
	// 3-day mini forecast
	days := wd.Forecast
	if len(days) > 3 {
		days = days[1:4]
	}
	if len(days) > 0 {
		colW := (ww - 40) / len(days)
		for i, df := range days {
			fx := wx + 20 + i*colW
			c.DrawTextCentered(fx+colW/2, heroY+176, shortWeekdayCN(df.Date.Weekday()), FontBold, 20, InkDark)
			c.DrawTextCentered(fx+colW/2, heroY+208, df.Condition, FontRegular, 20, InkMid)
			c.DrawTextCentered(fx+colW/2, heroY+240, fmt.Sprintf("%s°/%s°", formatTempInt(df.TempMin), formatTempInt(df.TempMax)), FontMono, 20, InkBlack)
		}
	} else {
		c.DrawTextCentered(wx+ww/2, heroY+210, "Open-Meteo / 和风天气直连", FontRegular, 20, InkMid)
	}

	// 2. SCHEDULE & MINI WEEK CALENDAR (y: 386..668)
	calY, calH := 386, 282
	c.FillRoundedRect(pad, calY, w, calH, 18, InkWhite)
	c.StrokeRoundedRect(pad, calY, w, calH, 18, 2, InkBlack)

	c.DrawText(pad+24, calY+18, "日程与日历", FontBold, 26, InkBlack)
	c.DrawTextRight(pad+w-24, calY+22, "点击查看月历 →", FontRegular, 20, InkMid)
	c.AddHit("nav:calendar", pad+w-220, calY, 220, 56)

	// 7-day mini calendar strip (tap any day to jump directly to that day's agenda)
	weekStart := startOfWeekMonday(st.Now)
	cellW := (w - 48) / 7
	stripY := calY + 56
	for i := 0; i < 7; i++ {
		d := weekStart.AddDate(0, 0, i)
		cx := pad + 24 + i*cellW
		isToday := sameDay(d, st.Now)
		if isToday {
			c.FillRoundedRect(cx+6, stripY, cellW-12, 72, 12, InkBlack)
			c.DrawTextBoxCentered(cx+6, stripY+4, cellW-12, 24, shortWeekdayCN(d.Weekday()), FontRegular, 17, InkLight)
			c.DrawTextBoxCentered(cx+6, stripY+28, cellW-12, 32, fmt.Sprintf("%d", d.Day()), FontBold, 26, InkWhite)
		} else {
			c.FillRoundedRect(cx+6, stripY, cellW-12, 72, 12, InkTint)
			c.DrawTextBoxCentered(cx+6, stripY+4, cellW-12, 24, shortWeekdayCN(d.Weekday()), FontRegular, 17, InkMid)
			c.DrawTextBoxCentered(cx+6, stripY+28, cellW-12, 32, fmt.Sprintf("%d", d.Day()), FontBold, 26, InkBlack)
		}
		if hasEventOnDay(st.Snapshot.Events, d) {
			dotCol := InkBlack
			if isToday {
				dotCol = InkWhite
			}
			c.FillCircle(cx+cellW/2, stripY+63, 3, dotCol)
		}
		c.AddHit(fmt.Sprintf("cal:jump:%04d-%02d-%02d", d.Year(), d.Month(), d.Day()), cx+4, stripY, cellW-8, 72)
	}

	c.HLine(pad+24, calY+138, w-48, 1, InkRule)

	// Upcoming 3 events
	upcoming := upcomingEvents(st.Snapshot.Events, st.Now, 3)
	if len(upcoming) == 0 {
		c.DrawText(pad+28, calY+184, "今日暂无日程 · 可在 config.json 配置 .ics 日历订阅链接", FontRegular, 24, InkMid)
	} else {
		for i, ev := range upcoming {
			ey := calY + 150 + i*42
			dayTag := "今天"
			if sameDay(ev.Start, st.Now.AddDate(0, 0, 1)) {
				dayTag = "明天"
			} else if !sameDay(ev.Start, st.Now) {
				dayTag = ev.Start.Format("01/02")
			}
			timeStr := ev.Start.Format("15:04")
			if ev.AllDay {
				timeStr = "全天 "
			}
			c.FillRoundedRect(pad+24, ey, 146, 34, 8, InkBlack)
			c.DrawTextBoxCentered(pad+24, ey, 146, 34, dayTag+" "+timeStr, FontMono, 19, InkWhite)
			c.DrawTextTruncVCentered(pad+186, ey, 34, w-390, ev.Title, FontBold, 24, InkBlack)
			if ev.Location != "" {
				c.DrawTextRightVCentered(pad+w-26, ey, 34, c.Fonts.Truncate(FontRegular, 20, ev.Location, 175), FontRegular, 20, InkMid)
			}
		}
	}

	// 3. AI QUOTA MONITORS: DeepSeek · Codex · Antigravity (y: 688..982)
	qSectionY := 688
	c.DrawText(pad+4, qSectionY, "AI 额度与余额监控", FontBold, 26, InkBlack)
	c.DrawTextRight(pad+w-4, qSectionY+4, "详情 →", FontRegular, 20, InkMid)
	c.AddHit("nav:monitors", pad+w-140, qSectionY-6, 140, 42)

	qCardY, qCardH := qSectionY+40, 254
	quotas := st.Snapshot.Quotas
	if len(quotas) > 3 {
		quotas = quotas[:3]
	}
	if len(quotas) > 0 {
		gap := 18
		cardW := (w - gap*(len(quotas)-1)) / len(quotas)
		for i, q := range quotas {
			qx := pad + i*(cardW+gap)
			drawQuotaCard(c, qx, qCardY, cardW, qCardH, q)
			c.AddHit("nav:monitors", qx, qCardY, cardW, qCardH)
		}
	}

	// 4. SERVER PERFORMANCE MONITOR (y: 1002..1318)
	sSectionY := 1002
	c.DrawText(pad+4, sSectionY, "服务器性能监控", FontBold, 26, InkBlack)
	c.DrawTextRight(pad+w-4, sSectionY+4, "全部节点 →", FontRegular, 20, InkMid)
	c.AddHit("nav:monitors", pad+w-160, sSectionY-6, 160, 42)

	sCardY := sSectionY + 40
	servers := st.Snapshot.Servers
	if len(servers) > 2 {
		servers = servers[:2]
	}
	if len(servers) == 0 {
		c.FillRoundedRect(pad, sCardY, w, 120, 16, InkTint)
		c.DrawTextCentered(c.Width()/2, sCardY+48, "未配置服务器监控节点（支持 inkos_json / 哪吒 API）", FontRegular, 24, InkMid)
	} else {
		rowH := 130
		for i, sv := range servers {
			ry := sCardY + i*(rowH+16)
			drawServerRowCard(c, pad, ry, w, rowH, sv)
			c.AddHit("nav:monitors", pad, ry, w, rowH)
		}
	}
}

func drawQuotaCard(c *Canvas, x, y, w, h int, q providers.QuotaItem) {
	c.FillRoundedRect(x, y, w, h, 16, InkWhite)
	c.StrokeRoundedRect(x, y, w, h, 16, 2, InkBlack)

	// Header row: Label + status tag
	c.DrawTextTrunc(x+20, y+18, w-118, q.Label, FontBold, 26, InkBlack)
	badge := "直连"
	bg, fg := InkBlack, InkWhite
	switch q.Status {
	case "demo":
		badge = "示例"
		bg, fg = InkTint, InkDark
	case "error":
		badge = "异常"
		bg, fg = InkDark, InkWhite
	case "unconfigured":
		badge = "未配"
		bg, fg = InkTint, InkMid
	}
	bw := c.Fonts.MeasureString(FontBold, 17, badge) + 24
	c.FillRoundedRect(x+w-bw-16, y+18, bw, 30, 15, bg)
	c.DrawTextBoxCentered(x+w-bw-16, y+18, bw, 30, badge, FontBold, 17, fg)

	// Big primary metric
	c.DrawTextTrunc(x+20, y+62, w-40, q.PrimaryValue, FontBold, 54, InkBlack)

	// Progress bar
	if q.RemainingPct >= 0 {
		c.DrawProgressBar(x+20, y+134, w-40, 18, q.RemainingPct)
	} else {
		c.DashedHLine(x+20, y+143, w-40, 8, 6, InkMuted)
	}

	// Subtext + reset hint
	c.DrawTextTrunc(x+20, y+168, w-40, q.SubText, FontRegular, 20, InkDark)
	foot := q.ResetHint
	if foot == "" && q.Plan != "" {
		foot = q.Plan
	}
	c.DrawTextTrunc(x+20, y+206, w-40, foot, FontMono, 18, InkMid)
}

func drawServerRowCard(c *Canvas, x, y, w, h int, sv providers.ServerMetric) {
	c.FillRoundedRect(x, y, w, h, 16, InkWhite)
	c.StrokeRoundedRect(x, y, w, h, 16, 2, InkBlack)

	// Online dot + name + host/uptime
	dotShade := InkBlack
	statusStr := "ONLINE"
	if sv.Status == "demo" {
		statusStr = "DEMO"
		dotShade = InkMid
	} else if sv.Status == "offline" || sv.Status == "error" {
		statusStr = "OFFLINE"
		dotShade = InkMuted
	}
	c.FillCircle(x+28, y+30, 7, dotShade)
	c.DrawTextTrunc(x+46, y+16, 360, sv.Name, FontBold, 26, InkBlack)
	c.DrawText(x+416, y+20, fmt.Sprintf("[%s]  运行 %s  ·  Load %.2f", statusStr, providers.FormatUptime(sv.UptimeSec), sv.Load1), FontMono, 19, InkMid)
	c.DrawTextRight(x+w-22, y+20, fmt.Sprintf("↓%.0f  ↑%.0f KB/s", sv.NetRxKBps, sv.NetTxKBps), FontMono, 19, InkDark)

	c.HLine(x+20, y+56, w-40, 1, InkRule)

	// 3 horizontal gauges: CPU, RAM, Disk
	metricW := (w - 80) / 3
	// CPU
	mx := x + 22
	c.DrawText(mx, y+68, "CPU", FontBold, 20, InkDark)
	c.DrawTextRight(mx+metricW, y+68, fmt.Sprintf("%.1f%%", sv.CPUPct), FontMono, 20, InkBlack)
	c.DrawProgressBar(mx, y+98, metricW, 14, sv.CPUPct)

	// RAM
	mx = x + 40 + metricW
	c.DrawText(mx, y+68, "内存", FontBold, 20, InkDark)
	c.DrawTextRight(mx+metricW, y+68, fmt.Sprintf("%.1f/%.0fG", sv.MemUsedGB, sv.MemTotalGB), FontMono, 20, InkBlack)
	c.DrawProgressBar(mx, y+98, metricW, 14, sv.MemPct())

	// Disk
	mx = x + 58 + metricW*2
	c.DrawText(mx, y+68, "磁盘", FontBold, 20, InkDark)
	c.DrawTextRight(mx+metricW, y+68, fmt.Sprintf("%.0f%%", sv.DiskPct()), FontMono, 20, InkBlack)
	c.DrawProgressBar(mx, y+98, metricW, 14, sv.DiskPct())
}

// ============================================================================
// PAGE 1: COLLAPSIBLE CALENDAR (COMPACT SINGLE-ROW WEEK / FULL MONTH) & AGENDA
// ============================================================================

func drawCalendarPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2
	month := st.CalMonth
	if month.IsZero() {
		month = time.Date(st.Now.Year(), st.Now.Month(), 1, 0, 0, 0, 0, st.Now.Location())
	}
	weekAnchor := st.CalWeekAnchor
	if weekAnchor.IsZero() {
		weekAnchor = st.Now
	}

	// Header bar with Prev / Today / Next + Compact/Month Collapse Toggle
	hy := 80
	headTitle := fmt.Sprintf("%04d 年 %02d 月", month.Year(), month.Month())
	prevLbl, nextLbl, toggleLbl := "< 上月", "下月 >", "简洁折叠 ▲"
	if st.CalCompact {
		headTitle = fmt.Sprintf("%04d 年 %02d 月", weekAnchor.Year(), weekAnchor.Month())
		prevLbl, nextLbl, toggleLbl = "< 上周", "下周 >", "展开月历 ▼"
	}
	c.DrawTextVCentered(pad, hy, 48, headTitle, FontBold, 38, InkBlack)

	// Right-aligned pill controls cleanly spaced with exact optical vertical centering
	togW := c.DrawPill(pad+w-154, hy+6, toggleLbl, 19, InkBlack, InkWhite, false)
	c.AddHit("cal:toggle_compact", pad+w-158, hy, togW+8, 48)
	nextX := pad + w - 154 - 114
	c.DrawPill(nextX, hy+6, nextLbl, 19, InkTint, InkBlack, true)
	c.AddHit("cal:next", nextX-4, hy, 108, 48)
	todayX := nextX - 88
	c.DrawPill(todayX, hy+6, "今天", 19, InkTint, InkBlack, true)
	c.AddHit("cal:today", todayX-4, hy, 82, 48)
	prevX := todayX - 110
	c.DrawPill(prevX, hy+6, prevLbl, 19, InkTint, InkBlack, true)
	c.AddHit("cal:prev", prevX-4, hy, 106, 48)

	hasSel := !st.CalSelectedDay.IsZero()
	var listY int
	if st.CalCompact {
		// ---- COMPACT MODE: SINGLE ROW OF 7 DAYS (y: 144..242), HUGE AGENDA BELOW! ----
		stripY := 144
		weekStart := startOfWeekMonday(weekAnchor)
		cellW := w / 7
		c.FillRoundedRect(pad, stripY, w, 94, 14, InkWhite)
		c.StrokeRoundedRect(pad, stripY, w, 94, 14, 2, InkBlack)

		for i := 0; i < 7; i++ {
			d := weekStart.AddDate(0, 0, i)
			cx := pad + i*cellW
			isToday := sameDay(d, st.Now)
			isSel := hasSel && sameDay(d, st.CalSelectedDay)
			filled := isSel || (!hasSel && isToday)
			if filled {
				c.FillRoundedRect(cx+8, stripY+8, cellW-16, 78, 12, InkBlack)
				c.DrawTextBoxCentered(cx+8, stripY+10, cellW-16, 26, shortWeekdayCN(d.Weekday()), FontBold, 17, InkLight)
				c.DrawTextBoxCentered(cx+8, stripY+36, cellW-16, 36, fmt.Sprintf("%d", d.Day()), FontBold, 28, InkWhite)
			} else {
				c.FillRoundedRect(cx+8, stripY+8, cellW-16, 78, 12, InkTint)
				if isToday {
					c.StrokeRoundedRect(cx+8, stripY+8, cellW-16, 78, 12, 3, InkBlack)
				}
				c.DrawTextBoxCentered(cx+8, stripY+10, cellW-16, 26, shortWeekdayCN(d.Weekday()), FontRegular, 17, InkMid)
				c.DrawTextBoxCentered(cx+8, stripY+36, cellW-16, 36, fmt.Sprintf("%d", d.Day()), FontBold, 28, InkBlack)
			}
			if hasEventOnDay(st.Snapshot.Events, d) {
				dotCol := InkBlack
				if filled {
					dotCol = InkWhite
				}
				c.FillCircle(cx+cellW/2, stripY+78, 4, dotCol)
			}
			c.AddHit(fmt.Sprintf("cal:day:%04d-%02d-%02d", d.Year(), d.Month(), d.Day()), cx+4, stripY+4, cellW-8, 86)
		}
		listY = 260
	} else {
		// ---- EXPANDED FULL MONTH CALENDAR GRID (y: 146..686) ----
		gridY := 146
		colW := w / 7
		headers := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		c.FillRoundedRect(pad, gridY, w, 46, 10, InkTint)
		for i, hLabel := range headers {
			c.DrawTextBoxCentered(pad+i*colW, gridY, colW, 46, hLabel, FontBold, 22, InkDark)
		}

		firstDay := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, month.Location())
		offset := (int(firstDay.Weekday()) + 6) % 7 // Monday = 0
		gridStart := firstDay.AddDate(0, 0, -offset)
		rowH := 80

		for r := 0; r < 6; r++ {
			ry := gridY + 52 + r*rowH
			c.HLine(pad, ry, w, 1, InkRule)
			for col := 0; col < 7; col++ {
				d := gridStart.AddDate(0, 0, r*7+col)
				cx := pad + col*colW
				inMonth := d.Month() == month.Month()
				isToday := sameDay(d, st.Now)
				isSel := hasSel && sameDay(d, st.CalSelectedDay)
				filled := isSel || (!hasSel && isToday)

				if filled {
					c.FillCircle(cx+colW/2, ry+34, 24, InkBlack)
					c.DrawTextBoxCentered(cx, ry+10, colW, 48, fmt.Sprintf("%d", d.Day()), FontBold, 27, InkWhite)
				} else {
					if isToday {
						c.FillCircle(cx+colW/2, ry+34, 24, InkTint)
						c.StrokeRoundedRect(cx+colW/2-24, ry+10, 48, 48, 24, 3, InkBlack)
					}
					shade := InkBlack
					if !inMonth {
						shade = InkRule
					} else if col >= 5 && !isToday {
						shade = InkMid
					}
					c.DrawTextBoxCentered(cx, ry+10, colW, 48, fmt.Sprintf("%d", d.Day()), FontBold, 27, shade)
				}
				if hasEventOnDay(st.Snapshot.Events, d) {
					c.FillCircle(cx+colW/2, ry+66, 4, InkBlack)
				}
				c.AddHit(fmt.Sprintf("cal:day:%04d-%02d-%02d", d.Year(), d.Month(), d.Day()), cx, ry, colW, rowH)
			}
		}
		c.HLine(pad, gridY+52+6*rowH, w, 2, InkBlack)
		listY = 702
	}

	// Schedule List: Selected Day Events OR Upcoming Multi-Day Agenda
	maxItems := 14
	if !st.CalCompact {
		maxItems = 7
	}
	var evs []providers.CalendarEvent
	if hasSel {
		evs = eventsOnDay(st.Snapshot.Events, st.CalSelectedDay)
		dayPrefix := ""
		if sameDay(st.CalSelectedDay, st.Now) {
			dayPrefix = "今天 · "
		} else if sameDay(st.CalSelectedDay, st.Now.AddDate(0, 0, 1)) {
			dayPrefix = "明天 · "
		}
		dayHdr := fmt.Sprintf("%s%s %s（共 %d 项）", dayPrefix, formatCNDate(st.CalSelectedDay), weekdayCN(st.CalSelectedDay.Weekday()), len(evs))
		c.DrawTextVCentered(pad, listY, 38, dayHdr, FontBold, 28, InkBlack)
		allW := c.DrawPill(pad+w-162, listY+1, "显示全部日程", 19, InkTint, InkBlack, true)
		c.AddHit("cal:clear_day", pad+w-168, listY-5, allW+12, 46)
	} else {
		evs = upcomingEvents(st.Snapshot.Events, st.Now, maxItems)
		c.DrawTextVCentered(pad, listY, 38, fmt.Sprintf("未来 %d 天日程（共 %d 项）", st.Config.Calendar.MaxDaysAhead, len(st.Snapshot.Events)), FontBold, 28, InkBlack)
		c.DrawTextRightVCentered(pad+w, listY, 38, "点击日期查看当日", FontRegular, 19, InkMid)
	}

	if len(evs) == 0 {
		c.FillRoundedRect(pad, listY+50, w, 146, 16, InkTint)
		if hasSel {
			c.DrawTextBoxCentered(pad, listY+68, w, 46, fmt.Sprintf("%s %s 暂无日程安排", formatCNDate(st.CalSelectedDay), weekdayCN(st.CalSelectedDay.Weekday())), FontBold, 26, InkDark)
			c.DrawTextBoxCentered(pad, listY+118, w, 36, "点击其他带黑点的日期，或点右上角「显示全部日程」", FontRegular, 20, InkMid)
		} else {
			c.DrawTextBoxCentered(pad, listY+50, w, 146, "暂无即将到来的日程 · 可在扫码配网中心添加 .ics 日历订阅", FontRegular, 24, InkMid)
		}
		return
	}

	rowStep := 80
	for i, ev := range evs {
		ey := listY + 48 + i*rowStep
		if ey+70 > c.Height()-118 {
			break
		}
		c.FillRoundedRect(pad, ey, w, 70, 12, InkWhite)
		c.StrokeRoundedRect(pad, ey, w, 70, 12, 2, InkRule)

		pillText := ""
		if hasSel {
			if ev.AllDay {
				pillText = "全天日程"
			} else if !ev.End.IsZero() && ev.End.After(ev.Start) && sameDay(ev.Start, ev.End) {
				pillText = ev.Start.Format("15:04") + " - " + ev.End.Format("15:04")
			} else {
				pillText = ev.Start.Format("15:04") + " 开始"
			}
		} else {
			dateLabel := ev.Start.Format("01/02 ") + shortWeekdayCN(ev.Start.Weekday())
			timeLabel := ev.Start.Format("15:04")
			if ev.AllDay {
				timeLabel = "全天"
			}
			pillText = dateLabel + " " + timeLabel
		}
		c.FillRoundedRect(pad+14, ey+13, 206, 44, 10, InkBlack)
		c.DrawTextBoxCentered(pad+14, ey+13, 206, 44, pillText, FontMono, 19, InkWhite)
		c.DrawTextTruncVCentered(pad+236, ey+6, 34, w-264, ev.Title, FontBold, 24, InkBlack)
		meta := ev.Location
		if meta == "" {
			meta = "日历事件"
		}
		c.DrawTextTruncVCentered(pad+236, ey+40, 24, w-264, meta, FontRegular, 18, InkMid)
	}
}

// ============================================================================
// PAGE 2: DETAILED AI QUOTAS (5H + WEEKLY PROGRESS BARS) & SERVER MONITORS
// ============================================================================

func drawMonitorsPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2
	y := 78

	c.DrawText(pad, y, "AI 额度余额明细（5小时 / 周额度）", FontBold, 30, InkBlack)
	c.DrawPill(pad+w-146, y-2, "刷新全部", 20, InkBlack, InkWhite, false)
	c.AddHit("act:refresh", pad+w-154, y-8, 154, 46)
	y += 50

	barW := w - 48
	const quotaLimitY = 890
	for _, q := range st.Snapshot.Quotas {
		hasDualBuckets := hasDualWindowQuotas(q)

		if !hasDualBuckets {
			// Single-bar card (e.g. DeepSeek balance)
			cardH := 126
			if y+cardH > quotaLimitY {
				break
			}
			c.FillRoundedRect(pad, y, w, cardH, 16, InkWhite)
			c.StrokeRoundedRect(pad, y, w, cardH, 16, 2, InkBlack)

			c.DrawText(pad+24, y+16, q.Label, FontBold, 27, InkBlack)
			if q.Plan != "" {
				lw := c.Fonts.MeasureString(FontBold, 27, q.Label)
				c.DrawPill(pad+38+lw, y+15, q.Plan, 17, InkTint, InkDark, false)
			}
			c.DrawTextRight(pad+w-24, y+12, q.PrimaryValue, FontBold, 38, InkBlack)

			if q.RemainingPct >= 0 {
				c.DrawProgressBar(pad+24, y+62, barW, 16, q.RemainingPct)
			}
			c.DrawTextTrunc(pad+24, y+90, w-260, q.SubText, FontRegular, 20, InkDark)
			c.DrawTextRight(pad+w-24, y+92, q.ResetHint, FontMono, 18, InkMid)
			y += cardH + 18
			continue
		}

		// Dual-window or single-window quota card: relaxed single-column full-width progress bars
		if len(q.Buckets) == 0 {
			hasFH := q.FiveHourPct != nil
			hasWK := q.WeeklyPct != nil
			cardH := 194
			if hasFH != hasWK {
				cardH = 136
			}
			if y+cardH > quotaLimitY {
				break
			}
			c.FillRoundedRect(pad, y, w, cardH, 16, InkWhite)
			c.StrokeRoundedRect(pad, y, w, cardH, 16, 2, InkBlack)

			c.DrawText(pad+24, y+16, q.Label, FontBold, 27, InkBlack)
			if q.Plan != "" {
				lw := c.Fonts.MeasureString(FontBold, 27, q.Label)
				c.DrawPill(pad+38+lw, y+15, q.Plan, 17, InkTint, InkDark, false)
			}
			var rightHdr string
			switch {
			case hasFH && hasWK:
				rightHdr = fmt.Sprintf("5h %.0f%%  ·  周 %.0f%%", *q.FiveHourPct, *q.WeeklyPct)
			case hasWK:
				rightHdr = fmt.Sprintf("周 %.0f%%  ·  无 5h 限额", *q.WeeklyPct)
			case hasFH:
				rightHdr = fmt.Sprintf("5h %.0f%%", *q.FiveHourPct)
			default:
				rightHdr = q.PrimaryValue
			}
			c.DrawTextRight(pad+w-24, y+19, rightHdr, FontMono, 22, InkBlack)
			c.HLine(pad+20, y+58, w-40, 1, InkRule)

			barY := y + 70
			if hasFH {
				fhReset := q.FiveHourReset
				if fhReset == "" {
					fhReset = q.ResetHint
				}
				drawLabeledQuotaBar(c, pad+24, barY, barW, "5小时总额度", *q.FiveHourPct, fhReset)
				barY += 60
			}
			if hasWK {
				wkReset := q.WeeklyReset
				if wkReset == "" {
					wkReset = "每周重置"
				}
				drawLabeledQuotaBar(c, pad+24, barY, barW, "周总额度", *q.WeeklyPct, wkReset)
			}

			y += cardH + 18
			continue
		}

		buckets := q.Buckets
		bucketH := 148
		cardH := 64 + len(buckets)*bucketH + 10
		if y+cardH > quotaLimitY {
			maxRows := (quotaLimitY - y - 74) / bucketH
			if maxRows < 1 {
				break
			}
			if len(buckets) > maxRows {
				buckets = buckets[:maxRows]
			}
			cardH = 64 + len(buckets)*bucketH + 10
		}

		c.FillRoundedRect(pad, y, w, cardH, 16, InkWhite)
		c.StrokeRoundedRect(pad, y, w, cardH, 16, 2, InkBlack)

		c.DrawText(pad+24, y+16, q.Label, FontBold, 27, InkBlack)
		if q.Plan != "" {
			lw := c.Fonts.MeasureString(FontBold, 27, q.Label)
			c.DrawPill(pad+38+lw, y+15, q.Plan, 17, InkTint, InkDark, false)
		}
		rightSummary := q.PrimaryValue
		if q.Balance > 0 && q.Currency == "CR" {
			rightSummary = fmt.Sprintf("AI Credits %.0f  ·  %s", q.Balance, q.PrimaryValue)
		} else if q.FiveHourPct != nil && q.WeeklyPct != nil {
			rightSummary = fmt.Sprintf("5h %.0f%%  ·  周 %.0f%%", *q.FiveHourPct, *q.WeeklyPct)
		}
		c.DrawTextRight(pad+w-24, y+19, rightSummary, FontMono, 22, InkBlack)
		c.HLine(pad+20, y+58, w-40, 1, InkRule)

		for idx, b := range buckets {
			ry := y + 70 + idx*bucketH
			if idx > 0 {
				c.DashedHLine(pad+24, ry-12, w-48, 6, 5, InkRule)
			}
			c.DrawTextTrunc(pad+24, ry, barW, b.Name, FontBold, 22, InkBlack)

			fhPct := b.RemainingPct
			if b.FiveHourPct != nil {
				fhPct = *b.FiveHourPct
			}
			fhReset := b.FiveHourReset
			if fhReset == "" {
				fhReset = b.ResetHint
			}
			drawLabeledQuotaBar(c, pad+24, ry+32, barW, "5小时额度", fhPct, fhReset)

			wkPct := b.RemainingPct
			if b.WeeklyPct != nil {
				wkPct = *b.WeeklyPct
			}
			wkReset := b.WeeklyReset
			if wkReset == "" {
				wkReset = "每周重置"
			}
			drawLabeledQuotaBar(c, pad+24, ry+86, barW, "周额度", wkPct, wkReset)
		}

		y += cardH + 20
	}

	// Server detailed cards (exact space reserved for 2 servers below quotas)
	c.DrawText(pad, y, "服务器实时监控", FontBold, 28, InkBlack)
	y += 44

	for idx, sv := range st.Snapshot.Servers {
		if idx >= 2 {
			break
		}
		cardH := 186
		if y+cardH > c.Height()-114 {
			break
		}
		c.FillRoundedRect(pad, y, w, cardH, 16, InkWhite)
		c.StrokeRoundedRect(pad, y, w, cardH, 16, 2, InkBlack)

		c.DrawText(pad+24, y+16, sv.Name, FontBold, 26, InkBlack)
		c.DrawText(pad+310, y+19, sv.Host, FontMono, 19, InkMid)
		c.DrawTextRight(pad+w-24, y+19, fmt.Sprintf("UP %s", providers.FormatUptime(sv.UptimeSec)), FontMono, 19, InkDark)

		c.HLine(pad+20, y+54, w-40, 1, InkRule)

		colW := (w - 84) / 3
		c.DrawText(pad+24, y+66, fmt.Sprintf("CPU  %.1f%%", sv.CPUPct), FontBold, 21, InkBlack)
		c.DrawProgressBar(pad+24, y+98, colW, 15, sv.CPUPct)
		c.DrawText(pad+42+colW, y+66, fmt.Sprintf("内存  %.1f / %.0f GB", sv.MemUsedGB, sv.MemTotalGB), FontBold, 21, InkBlack)
		c.DrawProgressBar(pad+42+colW, y+98, colW, 15, sv.MemPct())
		c.DrawText(pad+60+colW*2, y+66, fmt.Sprintf("磁盘  %.0f / %.0f GB", sv.DiskUsedGB, sv.DiskTotalGB), FontBold, 21, InkBlack)
		c.DrawProgressBar(pad+60+colW*2, y+98, colW, 15, sv.DiskPct())

		c.DrawText(pad+24, y+138, fmt.Sprintf("负载 Load: %.2f / %.2f / %.2f    ·    网络: ↓ %.0f KB/s  ↑ %.0f KB/s",
			sv.Load1, sv.Load5, sv.Load15, sv.NetRxKBps, sv.NetTxKBps), FontMono, 19, InkDark)
		if sv.TempC > 0 {
			c.DrawTextRight(pad+w-24, y+138, fmt.Sprintf("温度 %.0f°C", sv.TempC), FontMono, 19, InkMid)
		}

		y += cardH + 16
	}
}

func drawLabeledQuotaBar(c *Canvas, x, y, w int, label string, pct float64, resetHint string) {
	c.DrawText(x, y, label, FontRegular, 19, InkDark)
	rightStr := fmt.Sprintf("%.0f%%", pct)
	if resetHint != "" {
		rightStr = fmt.Sprintf("%.0f%% (%s)", pct, resetHint)
	}
	c.DrawTextRight(x+w, y, rightStr, FontMono, 19, InkBlack)
	c.DrawProgressBar(x, y+26, w, 15, pct)
}

func hasDualWindowQuotas(q providers.QuotaItem) bool {
	if q.FiveHourPct != nil || q.WeeklyPct != nil {
		return true
	}
	for _, b := range q.Buckets {
		if b.FiveHourPct != nil || b.WeeklyPct != nil {
			return true
		}
	}
	return q.ID == "codex" || q.ID == "antigravity"
}

// ============================================================================
// PAGE 4: SETTINGS, HARDWARE & KOREADER BRIDGE
// ============================================================================

func drawSettingsPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2
	y := 78

	c.DrawText(pad, y, "KindleInkOS 系统与电源控制", FontBold, 34, InkBlack)
	y += 52

	// Card 1: Frontlight & Display Refresh (h: 200)
	c.FillRoundedRect(pad, y, w, 200, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 200, 16, 2, InkBlack)
	c.DrawText(pad+24, y+14, fmt.Sprintf("前光亮度 (%d / 24)", st.Frontlight), FontBold, 25, InkBlack)
	c.DrawProgressBar(pad+24, y+52, w-48, 20, float64(st.Frontlight)/24.0*100.0)

	btnY := y + 86
	drawActionBtn(c, pad+24, btnY, 220, 52, "关闭前光 (0)", false, "act:fl_off")
	drawActionBtn(c, pad+262, btnY, 220, 52, "亮度 - 3", false, "act:fl_down")
	drawActionBtn(c, pad+500, btnY, 220, 52, "亮度 + 3", false, "act:fl_up")
	drawActionBtn(c, pad+738, btnY, 246, 52, "全屏清残影", true, "act:full_refresh")

	c.DrawText(pad+24, y+154, fmt.Sprintf("累计刷屏: %d 次（全刷 %d 次） · 夜间自动使用 GL16_INV 无白闪波形",
		st.RefreshCount, st.FullRefreshCnt), FontRegular, 19, InkMid)
	y += 214

	// Card 2: Power-saving Cover, Auto-Lock Timeout, Backlight Auto-Off & Sync Interval (h: 266)
	c.FillRoundedRect(pad, y, w, 266, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 266, 16, 2, InkBlack)
	c.DrawText(pad+24, y+14, "省电封面 · 自动锁屏与背光管理", FontBold, 25, InkBlack)
	blLabel := fmt.Sprintf("%d秒后熄灯", st.CoverBacklightS)
	blBtn := fmt.Sprintf("封面熄灯: %d秒", st.CoverBacklightS)
	if st.CoverBacklightS < 0 {
		blLabel = "背光常亮"
		blBtn = "封面熄灯: 常亮"
	}
	lockLabel := formatIdleLockCN(st.IdleLockSec)
	c.DrawTextTrunc(pad+24, y+48, w-48, fmt.Sprintf("封面: %s  ·  自动锁屏: %s  ·  %s  ·  角标: %s",
		st.CoverName, lockLabel, blLabel, overlayLabelCN(st.OverlayMode)), FontRegular, 19, InkDark)

	btnW3 := 308
	btnY1 := y + 86
	drawActionBtn(c, pad+24, btnY1, btnW3, 52, "自动锁屏: "+lockLabel, false, "act:idle_lock_cycle")
	drawActionBtn(c, pad+24+btnW3+18, btnY1, btnW3, 52, blBtn, false, "act:cover_bl_cycle")
	drawActionBtn(c, pad+24+(btnW3+18)*2, btnY1, btnW3, 52, fmt.Sprintf("同步间隔: %d分钟", st.RefreshInterval), false, "act:interval_cycle")

	btnY2 := y + 150
	drawActionBtn(c, pad+24, btnY2, btnW3, 52, "下一张封面", false, "act:cover_next")
	drawActionBtn(c, pad+24+btnW3+18, btnY2, btnW3, 52, "切换角标样式", false, "act:cover_overlay")
	drawActionBtn(c, pad+24+(btnW3+18)*2, btnY2, btnW3, 52, "立即进入封面", true, "nav:cover")

	c.DrawText(pad+24, y+218, "无操作超时自动进入省电封面（阅读器自动延长 3 倍）；锁屏后每分钟准点刷新时间", FontRegular, 19, InkMid)
	y += 280

	// Card 3: Network Proxy (Clash / HTTP / SOCKS5) for Codex / Antigravity / Overseas APIs (h: 162)
	c.FillRoundedRect(pad, y, w, 162, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 162, 16, 2, InkBlack)
	proxyRaw := ""
	proxyOn := false
	if st.Config != nil {
		proxyRaw = st.Config.Network.ProxyURL
		proxyOn = st.Config.Network.EffectiveProxyURL() != ""
	}
	c.DrawText(pad+24, y+14, "网络代理（Clash / HTTP / SOCKS5）", FontBold, 25, InkBlack)
	proxyBadge, pBg, pFg := "未配置", InkTint, InkDark
	if proxyRaw != "" {
		if proxyOn {
			proxyBadge, pBg, pFg = "代理已开启", InkBlack, InkWhite
		} else {
			proxyBadge, pBg, pFg = "代理已关闭", InkTint, InkDark
		}
	}
	pbw := c.Fonts.MeasureString(FontBold, 18, proxyBadge) + 28
	c.DrawPill(pad+w-pbw-24, y+14, proxyBadge, 18, pBg, pFg, !proxyOn)

	proxyHint := "未配置代理地址（点击右侧「扫码修改代理」或编辑 config.json 填写 Clash 端口）"
	if proxyRaw != "" {
		proxyHint = fmt.Sprintf("代理地址: %s  ·  海外接口经代理，局域网自动直连", proxyRaw)
	}
	c.DrawTextTrunc(pad+24, y+52, w-48, proxyHint, FontMono, 18, InkDark)

	proxyToggleLbl := "开启网络代理"
	if proxyOn {
		proxyToggleLbl = "网络代理: 已开启"
	} else if proxyRaw != "" {
		proxyToggleLbl = "网络代理: 已关闭"
	}
	drawActionBtn(c, pad+24, y+90, btnW3, 52, proxyToggleLbl, proxyOn, "act:toggle_proxy")
	drawActionBtn(c, pad+24+btnW3+18, y+90, btnW3, 52, "立即测试并同步", false, "act:refresh")
	drawActionBtn(c, pad+24+(btnW3+18)*2, y+90, btnW3, 52, "扫码修改代理地址", false, "nav:server_config")
	y += 176

	// Card 4: Server Config, Standalone Boot, USB & Power Off / Reboot (h: 290)
	c.FillRoundedRect(pad, y, w, 290, 16, InkTint)
	c.StrokeRoundedRect(pad, y, w, 290, 16, 2, InkBlack)
	c.DrawText(pad+24, y+14, "服务器数据源 · 独立开机 · 电源管理", FontBold, 25, InkBlack)
	c.DrawText(pad+24, y+46, fmt.Sprintf("数据模式: %s  ·  关机后默认展示纯净无字封面图片（0 耗电）", hubModeLabelCN(st.Config.Hub.Mode)), FontRegular, 19, InkDark)

	drawActionBtn(c, pad+24, y+80, w-48, 54, "配置服务器与数据源（SSH / Codex / Antigravity 自动获取 / 扫码配网）", true, "nav:server_config")
	bootLabel := "开启开机直进系统"
	if st.StandaloneBoot {
		bootLabel = "开机直进: 已启用"
	}
	drawActionBtn(c, pad+24, y+148, 306, 52, bootLabel, st.StandaloneBoot, "act:toggle_standalone_boot")
	drawActionBtn(c, pad+344, y+148, 310, 52, "USB 传书存储模式", false, "cc:usb_mode")
	drawActionBtn(c, pad+668, y+148, 316, 52, "临时返回原厂系统", false, "act:restore_amazon")

	drawActionBtn(c, pad+24, y+214, 472, 54, "重启 Kindle 设备", false, "act:reboot")
	drawActionBtn(c, pad+512, y+214, 472, 54, "安全关机（显示纯净封面图）", true, "act:poweroff")
	y += 304

	// Card 5: Hardware & Runtime Telemetry (h: 152)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	c.FillRoundedRect(pad, y, w, 152, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 152, 16, 2, InkRule)
	c.DrawText(pad+24, y+12, "底层固件运行状态", FontBold, 22, InkBlack)
	c.DrawText(pad+24, y+44, fmt.Sprintf("目标设备: %s (1072×1448 · 300 PPI · EPDC Direct)", st.Config.Device.Name), FontMono, 18, InkDark)
	c.DrawText(pad+24, y+74, fmt.Sprintf("固件内存: Alloc %.1f MB / Sys %.1f MB  ·  Goroutines: %d",
		float64(mem.Alloc)/1024/1024, float64(mem.Sys)/1024/1024, runtime.NumGoroutine()), FontMono, 18, InkDark)
	c.DrawText(pad+24, y+104, fmt.Sprintf("Wi-Fi: %s (%s)  ·  上次数据同步: %s",
		wifiText(st.WiFi), st.WiFi.IP, formatTimeOrDash(st.Snapshot.SyncedAt)), FontMono, 18, InkDark)
}

// ============================================================================
// PAGE 5: IN-SETTINGS SERVER & DATA SOURCE CONFIGURATION (WITH QR PORTAL)
// ============================================================================

func drawServerConfigPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2
	y := 80

	c.DrawText(pad, y, "服务器与数据源配置", FontBold, 34, InkBlack)
	c.DrawPill(pad+w-142, y+2, "< 返回设置", 20, InkTint, InkBlack, true)
	c.AddHit("nav:settings", pad+w-150, y-4, 150, 48)
	y += 56

	// Card 1: Direct Mode vs Unified Server Mode vs Hybrid Mode
	c.FillRoundedRect(pad, y, w, 212, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 212, 16, 2, InkBlack)
	c.DrawText(pad+24, y+18, "数据获取架构（支持零第三方直连 或 自建聚合服务器）", FontBold, 24, InkBlack)

	mode := st.Config.Hub.Mode
	if mode == "" {
		mode = "hybrid"
	}
	btnW := (w - 48 - 28) / 3
	drawActionBtn(c, pad+24, y+62, btnW, 64, "纯 Kindle 直连", mode == "direct", "cfg:mode_direct")
	drawActionBtn(c, pad+24+btnW+14, y+62, btnW, 64, "统一聚合服务器", mode == "hub", "cfg:mode_hub")
	drawActionBtn(c, pad+24+(btnW+14)*2, y+62, btnW, 64, "混合模式 (推荐)", mode == "hybrid", "cfg:mode_hybrid")

	modeDesc := "直连优先：SSH 直连服务器 + 官方 DeepSeek/Codex API + ICS 日历，未配项自动由聚合服务器补充"
	if mode == "direct" {
		modeDesc = "零第三方直连：Kindle 通过 SSH 直接采集 Linux 服务器指标，并直连 DeepSeek / Codex / ICS 官方接口"
	} else if mode == "hub" {
		modeDesc = "统一服务器模式：由下方配置的自建服务器统一提供服务器监控、AI 额度（含 Antigravity）与日程"
	}
	c.DrawTextTrunc(pad+24, y+144, w-48, modeDesc, FontRegular, 20, InkDark)
	c.DrawTextTrunc(pad+24, y+174, w-48, "提示：点击上方按钮可即时切换并保存至 config.json", FontRegular, 18, InkMid)
	y += 230

	// Card 2: Current Configured Sources Overview
	c.FillRoundedRect(pad, y, w, 326, 16, InkWhite)
	c.StrokeRoundedRect(pad, y, w, 326, 16, 2, InkBlack)
	c.DrawText(pad+24, y+18, "当前服务器与数据源状态", FontBold, 25, InkBlack)
	c.DrawPill(pad+w-192, y+14, "立即测试并同步", 19, InkBlack, InkWhite, false)
	c.AddHit("act:refresh", pad+w-200, y+8, 200, 44)
	c.HLine(pad+20, y+58, w-40, 1, InkRule)

	hubURL := st.Config.Hub.BaseURL
	if hubURL == "" {
		hubURL = "未配置（手机扫码或在网页中填写统一服务器 URL）"
	}
	sshCount, httpCount := 0, 0
	for _, sv := range st.Config.Servers {
		if sv.Protocol == "ssh" && sv.SSHHost != "" {
			sshCount++
		} else if sv.URL != "" {
			httpCount++
		}
	}
	dsState := "未填 Key（示例）"
	if st.Config.Quotas.DeepSeek.APIKey != "" {
		dsState = "官方 API 直连"
	}
	cxState := "未填 Token（示例）"
	if st.Config.Quotas.Codex.BearerToken != "" || st.Config.Quotas.Codex.APIKey != "" {
		cxState = st.Config.Quotas.Codex.Mode + " 已配置"
	}
	agState := "未配置（示例）"
	if st.Config.Quotas.Antigravity.Mode == "antigravity_oauth" && (st.Config.Quotas.Antigravity.RefreshToken != "" || st.Config.Quotas.Antigravity.BearerToken != "") {
		agState = "OAuth 官方直连"
	} else if st.Config.Quotas.Antigravity.Mode == "ssh_agy" && sshCount > 0 {
		agState = "SSH agy usage --json"
	} else if st.Config.Quotas.Antigravity.APIURL != "" {
		agState = "标准 JSON URL"
	}
	calState := fmt.Sprintf("%d 条 .ics 订阅", len(st.Config.Calendar.ICSURLs))
	if len(st.Config.Calendar.ICSURLs) == 0 {
		calState = "本地示例日程（待填 .ics 订阅或聚合服务器）"
	}

	rows := []struct{ k, v string }{
		{"统一聚合服务器", hubURL},
		{"服务器监控直连", fmt.Sprintf("SSH 零安装直连: %d 台   ·   HTTP/哪吒接口: %d 台", sshCount, httpCount)},
		{"AI 额度数据源", fmt.Sprintf("DeepSeek: %s  |  Codex: %s", dsState, cxState)},
		{"Antigravity 额度", agState},
		{"日程日历数据源", calState},
	}
	for i, r := range rows {
		ry := y + 72 + i*48
		if i > 0 {
			c.DashedHLine(pad+24, ry-6, w-48, 5, 5, InkRule)
		}
		c.DrawText(pad+24, ry+4, r.k, FontBold, 21, InkDark)
		c.DrawTextTrunc(pad+230, ry+5, w-256, r.v, FontMono, 19, InkBlack)
	}
	y += 344

	// Card 3: Built-in Kindle Wi-Fi Web Config Portal + Scannable QR Code!
	c.FillRoundedRect(pad, y, w, 466, 16, InkTint)
	c.StrokeRoundedRect(pad, y, w, 466, 16, 2, InkBlack)
	c.DrawText(pad+24, y+20, "手机扫码 · Kindle 内置网页配网中心", FontBold, 26, InkBlack)

	portalState := "运行中"
	portalBg, portalFg := InkBlack, InkWhite
	if !st.PortalRunning {
		portalState = "已暂停"
		portalBg, portalFg = InkWhite, InkDark
	}
	c.DrawPill(pad+w-128, y+16, portalState, 19, portalBg, portalFg, !st.PortalRunning)

	portalURL := st.PortalURL
	if portalURL == "" && st.WiFi.Connected && st.WiFi.IP != "" {
		portalURL = fmt.Sprintf("http://%s:%d", st.WiFi.IP, st.Config.Portal.Port)
	}

	// Render real crisp QR code on left (never render a useless 127.0.0.1 QR when Wi-Fi is offline)
	qrX, qrY, qrSize := pad+34, y+78, 304
	if portalURL != "" {
		c.DrawQRCode(qrX, qrY, qrSize, portalURL)
	} else {
		c.FillRoundedRect(qrX, qrY, qrSize, qrSize, 12, InkWhite)
		c.StrokeRoundedRect(qrX, qrY, qrSize, qrSize, 12, 2, InkBlack)
		c.DrawTextCentered(qrX+qrSize/2, qrY+108, "Wi-Fi 未连接", FontBold, 26, InkBlack)
		c.DrawTextCentered(qrX+qrSize/2, qrY+152, "请先下拉开启 Wi-Fi", FontRegular, 20, InkMid)
		c.DrawTextCentered(qrX+qrSize/2, qrY+188, "获取局域网 IP 后自动生成", FontRegular, 18, InkMid)
	}

	// Instructions & toggle buttons on right
	rx := qrX + qrSize + 32
	rw := pad + w - rx - 24
	c.DrawText(rx, y+82, "访问地址（同一 Wi-Fi 手机/电脑打开）：", FontBold, 22, InkBlack)
	c.FillRoundedRect(rx, y+118, rw, 52, 10, InkWhite)
	c.StrokeRoundedRect(rx, y+118, rw, 52, 10, 2, InkBlack)
	urlDisplay := portalURL
	if urlDisplay == "" {
		urlDisplay = "等待 Wi-Fi 分配局域网 IP..."
	}
	c.DrawTextTrunc(rx+16, y+132, rw-32, urlDisplay, FontMono, 22, InkBlack)

	c.DrawText(rx, y+188, "在网页中可直接可视化配置：", FontBold, 21, InkBlack)
	c.DrawText(rx, y+220, "1. 统一聚合服务器地址、Token 与数据范围", FontRegular, 20, InkDark)
	c.DrawText(rx, y+250, "2. Linux 服务器 SSH 零安装直连（含一键测试）", FontRegular, 20, InkDark)
	c.DrawText(rx, y+280, "3. DeepSeek / Codex / Antigravity / 微信读书凭据", FontRegular, 20, InkDark)
	c.DrawText(rx, y+310, "4. .ics 日历订阅、代理与自定义封面图片上传", FontRegular, 20, InkDark)

	toggleLabel := "关闭网页配网（省电）"
	if !st.PortalRunning {
		toggleLabel = "启动网页配网并放行防火墙"
	} else if portalURL == "" {
		toggleLabel = "重新连接 Wi-Fi 并生成二维码"
	}
	drawActionBtn(c, rx, y+356, rw, 58, toggleLabel, !st.PortalRunning || portalURL == "", "cfg:toggle_portal")
	c.DrawTextCentered(qrX+qrSize/2, y+394, "微信/相机扫码直连 Kindle", FontRegular, 19, InkMid)
	c.DrawText(pad+24, y+430, "已自动放行 Kindle 防火墙端口并保持 Wi-Fi 唤醒；配置完成后退出可关闭以保持数周续航", FontRegular, 18, InkMid)
}

func hubModeLabelCN(mode string) string {
	switch mode {
	case "direct":
		return "纯 Kindle 直连"
	case "hub":
		return "统一聚合服务器"
	default:
		return "混合模式"
	}
}

func drawActionBtn(c *Canvas, x, y, w, h int, label string, primary bool, hitID string) {
	if primary {
		c.FillRoundedRect(x, y, w, h, 12, InkBlack)
		c.DrawTextBoxCentered(x, y, w, h, label, FontBold, 23, InkWhite)
	} else {
		c.FillRoundedRect(x, y, w, h, 12, InkWhite)
		c.StrokeRoundedRect(x, y, w, h, 12, 2, InkBlack)
		c.DrawTextBoxCentered(x, y, w, h, label, FontBold, 23, InkBlack)
	}
	c.AddHit(hitID, x, y, w, h)
}

// ============================================================================
// DATE & HELPER FUNCTIONS
// ============================================================================

func formatCNDate(t time.Time) string {
	return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
}

func weekdayCN(w time.Weekday) string {
	names := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return names[w]
}

func shortWeekdayCN(w time.Weekday) string {
	names := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	return names[w]
}

func startOfWeekMonday(t time.Time) time.Time {
	offset := (int(t.Weekday()) + 6) % 7
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	return d.AddDate(0, 0, -offset)
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func hasEventOnDay(events []providers.CalendarEvent, day time.Time) bool {
	return len(eventsOnDay(events, day)) > 0
}

func eventsOnDay(events []providers.CalendarEvent, day time.Time) []providers.CalendarEvent {
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	dayEnd := dayStart.AddDate(0, 0, 1)
	var res []providers.CalendarEvent
	for _, ev := range events {
		if ev.Start.Before(dayEnd) && (ev.End.After(dayStart) || sameDay(ev.Start, day)) {
			res = append(res, ev)
		}
	}
	return res
}

func upcomingEvents(events []providers.CalendarEvent, now time.Time, max int) []providers.CalendarEvent {
	var res []providers.CalendarEvent
	cutoff := now.Add(-30 * time.Minute)
	for _, ev := range events {
		if ev.End.After(cutoff) || ev.Start.After(cutoff) || (ev.AllDay && sameDay(ev.Start, now)) {
			res = append(res, ev)
			if len(res) >= max {
				break
			}
		}
	}
	return res
}

func findNextEvent(events []providers.CalendarEvent, now time.Time) *providers.CalendarEvent {
	list := upcomingEvents(events, now, 1)
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

func formatIdleLockCN(sec int) string {
	if sec <= 0 {
		return "从不"
	}
	if sec < 60 {
		return fmt.Sprintf("%d秒", sec)
	}
	if sec%60 == 0 {
		return fmt.Sprintf("%d分钟", sec/60)
	}
	return fmt.Sprintf("%d分%d秒", sec/60, sec%60)
}

func overlayLabelCN(mode string) string {
	switch mode {
	case "none":
		return "纯图无遮挡"
	case "statusbar":
		return "顶部信息条"
	default:
		return "极简底部卡片"
	}
}

func wifiText(w hal.WiFiStatus) string {
	if !w.Connected {
		return "离线"
	}
	if w.SSID != "" {
		return w.SSID
	}
	return "已连接"
}

func formatTimeOrDash(t time.Time) string {
	if t.IsZero() {
		return "--:--"
	}
	return t.Format("15:04:05")
}

func formatTempInt(v float64) string {
	r := math.Round(v)
	if r == 0 {
		r = 0 // avoid "-0"
	}
	return fmt.Sprintf("%.0f", r)
}
