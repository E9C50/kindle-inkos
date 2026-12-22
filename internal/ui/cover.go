package ui

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/hal"
	"kindle-inkos/internal/providers"
)

type CoverManager struct {
	dir   string
	files []string
}

func NewCoverManager(dir string) *CoverManager {
	cm := &CoverManager{dir: dir}
	cm.Rescan()
	return cm
}

func (cm *CoverManager) Rescan() {
	cm.files = nil
	if cm.dir == "" {
		return
	}
	entries, err := os.ReadDir(cm.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
			cm.files = append(cm.files, filepath.Join(cm.dir, e.Name()))
		}
	}
	sort.Strings(cm.files)
}

func (cm *CoverManager) Count() int {
	if len(cm.files) > 0 {
		return len(cm.files)
	}
	return 3 // 3 built-in high-craft e-ink clock covers
}

func (cm *CoverManager) SelectIndex(mode string, manualIdx int, now time.Time) int {
	total := cm.Count()
	if total <= 0 {
		return 0
	}
	switch mode {
	case "daily":
		// Default index 0 on start when manualIdx == 0? Keep deterministic daily rotation across covers
		// Use (YearDay + 1) so variant 0 (Chronograph) shows on Dec 22 by default, cycling through all 3
		idx := (now.YearDay() + 1 + manualIdx) % total
		if idx < 0 {
			idx += total
		}
		return idx
	case "hourly":
		idx := (now.YearDay()*24 + now.Hour() + manualIdx) % total
		if idx < 0 {
			idx += total
		}
		return idx
	default:
		idx := manualIdx % total
		if idx < 0 {
			idx += total
		}
		return idx
	}
}

func (cm *CoverManager) NameAt(idx int) string {
	total := cm.Count()
	i := ((idx % total) + total) % total
	if len(cm.files) > 0 {
		return filepath.Base(cm.files[i])
	}
	names := []string{"内置 · 瑞士机械表盘", "内置 · 经典机械翻页钟", "内置 · 水墨远山时钟"}
	return names[i]
}

func (cm *CoverManager) RenderCover(
	c *Canvas,
	cfg config.CoverConfig,
	snap providers.Snapshot,
	batt hal.BatteryStatus,
	now time.Time,
	idx int,
) {
	c.Clear(InkWhite)

	total := cm.Count()
	normIdx := ((idx % total) + total) % total

	isCustomPhoto := len(cm.files) > 0
	if isCustomPhoto {
		path := cm.files[normIdx]
		if f, err := os.Open(path); err == nil {
			img, _, decErr := image.Decode(f)
			_ = f.Close()
			if decErr == nil {
				c.DrawCoverImage(img, cfg.Dither)
			} else {
				isCustomPhoto = false
				drawBuiltinClockCover(c, 0, cfg, snap, batt, now)
			}
		} else {
			isCustomPhoto = false
			drawBuiltinClockCover(c, 0, cfg, snap, batt, now)
		}
	} else {
		drawBuiltinClockCover(c, normIdx, cfg, snap, batt, now)
	}

	// For custom user photos or ink-wash cover (variant 2), draw configurable overlay card
	if isCustomPhoto || normIdx == 2 {
		drawCoverOverlay(c, cfg, snap, batt, now)
	} else if cfg.Overlay == "statusbar" {
		drawCoverStatusBar(c, snap, batt, now)
	}

	// Hit zones on cover screen: left edge = prev cover, right edge = next cover, center = wake
	c.AddHit("cover:prev", 0, 0, 220, c.Height())
	c.AddHit("cover:next", c.Width()-220, 0, 220, c.Height())
	c.AddHit("cover:wake", 220, 0, c.Width()-440, c.Height())
}

// RenderPureShutdownCover renders a completely clean, text-free full-bleed artwork cover
// shown permanently after power-off (0 mW power consumption on E-Ink).
func (cm *CoverManager) RenderPureShutdownCover(c *Canvas, cfg config.CoverConfig, idx int) {
	c.Clear(InkWhite)
	if len(cm.files) > 0 {
		total := len(cm.files)
		normIdx := ((idx % total) + total) % total
		if f, err := os.Open(cm.files[normIdx]); err == nil {
			img, _, decErr := image.Decode(f)
			_ = f.Close()
			if decErr == nil && img != nil {
				c.DrawCoverImage(img, cfg.Dither)
				c.AddHit("cover:wake", 0, 0, c.Width(), c.Height())
				return
			}
		}
	}
	// Built-in pure full-bleed Ink-Wash Zen Mountain Landscape (ZERO text, ZERO overlays, ZERO borders)
	drawInkLandscapePure(c)
	c.AddHit("cover:wake", 0, 0, c.Width(), c.Height())
}

func drawCoverStatusBar(c *Canvas, snap providers.Snapshot, batt hal.BatteryStatus, now time.Time) {
	c.FillRect(0, 0, c.Width(), 68, InkWhite)
	c.HLine(0, 68, c.Width(), 2, InkBlack)
	c.DrawText(36, 18, now.Format("15:04")+"  ·  "+formatCNDate(now)+" "+weekdayCN(now.Weekday()), FontBold, 26, InkBlack)
	if snap.Weather.Condition != "" && snap.Weather.Condition != "离线" {
		c.DrawTextRight(c.Width()-185, 20, fmt.Sprintf("%s %s° %s", snap.Weather.City, formatTempInt(snap.Weather.TempC), snap.Weather.Condition), FontRegular, 24, InkDark)
	}
	c.DrawBatteryIcon(c.Width()-154, 23, batt.Percent, batt.Charging)
	if batt.Percent >= 0 {
		c.DrawTextRight(c.Width()-36, 20, fmt.Sprintf("%d%%", batt.Percent), FontMono, 24, InkBlack)
	}
}

func drawCoverOverlay(c *Canvas, cfg config.CoverConfig, snap providers.Snapshot, batt hal.BatteryStatus, now time.Time) {
	switch cfg.Overlay {
	case "none":
		return
	case "statusbar":
		drawCoverStatusBar(c, snap, batt, now)
		return
	default: // "minimal" refined bottom card
		cardX, cardY, cardW, cardH := 44, c.Height()-316, c.Width()-88, 270
		c.FillRoundedRect(cardX+7, cardY+7, cardW, cardH, 22, InkBlack)
		c.FillRoundedRect(cardX, cardY, cardW, cardH, 22, InkWhite)
		c.StrokeRoundedRect(cardX, cardY, cardW, cardH, 22, 3, InkBlack)
		c.StrokeRoundedRect(cardX+8, cardY+8, cardW-16, cardH-16, 16, 1, InkRule)

		// Giant crisp time + date
		c.DrawText(cardX+38, cardY+24, now.Format("15:04"), FontBold, 98, InkBlack)
		c.DrawText(cardX+328, cardY+38, fmt.Sprintf("%04d.%02d.%02d", now.Year(), now.Month(), now.Day()), FontMono, 28, InkBlack)
		c.DrawText(cardX+328, cardY+80, weekdayCN(now.Weekday())+"  ·  "+dayProgressText(now), FontRegular, 22, InkMid)

		// Battery + Weather at top-right of card
		c.DrawBatteryIcon(cardX+cardW-158, cardY+40, batt.Percent, batt.Charging)
		if batt.Percent >= 0 {
			c.DrawTextRight(cardX+cardW-36, cardY+38, fmt.Sprintf("%d%%", batt.Percent), FontMono, 24, InkBlack)
		}
		if snap.Weather.Condition != "" && snap.Weather.Condition != "离线" {
			c.DrawTextRight(cardX+cardW-36, cardY+80, fmt.Sprintf("%s %s° %s", snap.Weather.City, formatTempInt(snap.Weather.TempC), snap.Weather.Condition), FontRegular, 24, InkDark)
		}

		c.HLine(cardX+34, cardY+146, cardW-68, 1, InkRule)

		nextEv := findNextEvent(snap.Events, now)
		if nextEv != nil {
			timeTag := nextEv.Start.Format("15:04")
			if nextEv.AllDay {
				timeTag = "全天"
			} else if !sameDay(nextEv.Start, now) {
				timeTag = nextEv.Start.Format("01/02 15:04")
			}
			pw := c.DrawPill(cardX+34, cardY+168, "下一日程 "+timeTag, 20, InkBlack, InkWhite, false)
			c.DrawTextTrunc(cardX+48+pw, cardY+172, cardW-pw-96, nextEv.Title, FontBold, 26, InkBlack)
		} else if cfg.Quote != "" {
			c.DrawTextTrunc(cardX+36, cardY+174, cardW-72, cfg.Quote, FontRegular, 28, InkDark)
		}

		c.DrawText(cardX+36, cardY+222, "< 上一封面", FontRegular, 18, InkMuted)
		c.DrawTextCentered(cardX+cardW/2, cardY+222, "轻触中间唤醒仪表盘 · 省电待机中", FontRegular, 18, InkMid)
		c.DrawTextRight(cardX+cardW-36, cardY+222, "下一封面 >", FontRegular, 18, InkMuted)
	}
}

func drawBuiltinClockCover(
	c *Canvas,
	variant int,
	cfg config.CoverConfig,
	snap providers.Snapshot,
	batt hal.BatteryStatus,
	now time.Time,
) {
	switch variant {
	case 0:
		drawChronographClockCover(c, cfg, snap, batt, now)
	case 1:
		drawFlipClockCover(c, cfg, snap, batt, now)
	default:
		drawInkLandscapeCover(c, cfg, now)
	}
}

// ============================================================================
// BUILT-IN COVER 0: SWISS CHRONOGRAPH HOROLOGY DIAL (瑞士精密机械表盘)
// ============================================================================

func drawChronographClockCover(
	c *Canvas,
	cfg config.CoverConfig,
	snap providers.Snapshot,
	batt hal.BatteryStatus,
	now time.Time,
) {
	w, h := c.Width(), c.Height()
	c.Clear(InkWhite)

	// Fine architectural dot background
	for y := 44; y < h-44; y += 28 {
		for x := 44; x < w-44; x += 28 {
			c.SetPx(x, y, InkRule)
		}
	}

	// Crisp museum-grade double outer border
	c.FillRect(30, 30, w-60, h-60, InkWhite)
	c.StrokeRoundedRect(26, 26, w-52, h-52, 24, 3, InkBlack)
	c.StrokeRoundedRect(38, 38, w-76, h-76, 18, 1, InkRule)

	// Top Editorial Header Band
	c.DrawText(68, 66, "KINDLE INK·OS  //  CHRONOGRAPH", FontMono, 20, InkMid)
	c.DrawText(68, 98, fmt.Sprintf("%04d 年 %02d 月 %02d 日  ·  %s", now.Year(), now.Month(), now.Day(), weekdayCN(now.Weekday())), FontBold, 28, InkBlack)
	c.DrawBatteryIcon(w-188, 74, batt.Percent, batt.Charging)
	if batt.Percent >= 0 {
		c.DrawTextRight(w-68, 72, fmt.Sprintf("%d%%", batt.Percent), FontMono, 24, InkBlack)
	}
	if snap.Weather.Condition != "" && snap.Weather.Condition != "离线" {
		c.DrawTextRight(w-68, 108, fmt.Sprintf("%s  %s°C  %s", snap.Weather.City, formatTempInt(snap.Weather.TempC), snap.Weather.Condition), FontRegular, 22, InkDark)
	}
	c.HLine(64, 152, w-128, 2, InkBlack)

	// ---- MAIN PRECISION CHRONOGRAPH DIAL ----
	cx, cy := w/2, 578
	outerR := 374
	bezelR := 358
	chapterOutR := 342
	chapterInR := 294

	// Subtle bezel shadow + outer metallic double ring
	c.FillCircle(cx+4, cy+6, outerR, InkLight)
	c.FillCircle(cx, cy, outerR, InkBlack)
	c.FillCircle(cx, cy, outerR-5, InkWhite)
	c.StrokeCircle(cx, cy, bezelR, 3, InkBlack)

	// Subtle tinted chapter ring for minute track
	c.FillCircle(cx, cy, chapterOutR, InkTint)
	c.FillCircle(cx, cy, chapterInR, InkWhite)
	c.StrokeCircle(cx, cy, chapterOutR, 2, InkDark)
	c.StrokeCircle(cx, cy, chapterInR, 1, InkMuted)

	// Inner guilloché decorative hairline
	c.StrokeCircle(cx, cy, 222, 1, InkLight)

	// 60 precision railroad minute/hour ticks
	for i := 0; i < 60; i++ {
		ang := float64(i)*math.Pi/30.0 - math.Pi/2.0
		cosA, sinA := math.Cos(ang), math.Sin(ang)
		if i%15 == 0 {
			// Bold baton markers at 12, 3, 6, 9
			drawRadialBaton(c, cx, cy, float64(chapterInR+4), float64(chapterOutR-4), 10, ang, InkBlack)
		} else if i%5 == 0 {
			drawRadialBaton(c, cx, cy, float64(chapterInR+8), float64(chapterOutR-5), 6, ang, InkBlack)
		} else {
			x0 := cx + int(math.Round(cosA*float64(chapterOutR-16)))
			y0 := cy + int(math.Round(sinA*float64(chapterOutR-16)))
			x1 := cx + int(math.Round(cosA*float64(chapterOutR-4)))
			y1 := cy + int(math.Round(sinA*float64(chapterOutR-4)))
			c.DrawLine(x0, y0, x1, y1, 2, InkDark)
		}
	}

	// Clean Horology Numerals around inner dial
	numerals := []struct {
		hour int
		text string
	}{
		{12, "12"}, {1, "1"}, {2, "2"}, {3, "3"},
		{4, "4"}, {5, "5"}, {6, "6"}, {7, "7"},
		{8, "8"}, {9, "9"}, {10, "10"}, {11, "11"},
	}
	for _, nm := range numerals {
		ang := float64(nm.hour%12)*math.Pi/6.0 - math.Pi/2.0
		nr := 258.0
		nx := cx + int(math.Round(math.Cos(ang)*nr))
		ny := cy + int(math.Round(math.Sin(ang)*nr))
		sz := 26
		st := FontRegular
		if nm.hour%3 == 0 {
			sz = 38
			st = FontBold
		}
		c.DrawTextCentered(nx, ny-sz/2-2, nm.text, st, sz, InkBlack)
	}

	// Brand signature under 12 o'clock
	c.DrawTextCentered(cx, cy-174, "INK·OS", FontBold, 22, InkBlack)
	c.DrawTextCentered(cx, cy-146, "E-PAPER AUTOMATIC", FontMono, 13, InkMid)

	// ---- SUB-DIAL 1 (LEFT): POWER RESERVE GAUGE ----
	sdL := image.Pt(cx-122, cy+16)
	sdR := 66
	c.FillCircle(sdL.X, sdL.Y, sdR, InkTint)
	c.StrokeCircle(sdL.X, sdL.Y, sdR, 2, InkBlack)
	c.DrawArc(sdL.X, sdL.Y, sdR-10, 4, 140, 400, InkRule)
	battPct := batt.Percent
	if battPct < 0 {
		battPct = 85
	}
	c.DrawArc(sdL.X, sdL.Y, sdR-10, 5, 140, 140+260*float64(battPct)/100.0, InkBlack)
	c.DrawTextCentered(sdL.X, sdL.Y-22, "PWR", FontMono, 13, InkMid)
	c.DrawTextCentered(sdL.X, sdL.Y-2, fmt.Sprintf("%d%%", battPct), FontBold, 24, InkBlack)

	// ---- SUB-DIAL 2 (RIGHT): DATE WINDOW ----
	sdRight := image.Pt(cx+122, cy+16)
	c.FillCircle(sdRight.X, sdRight.Y, sdR, InkTint)
	c.StrokeCircle(sdRight.X, sdRight.Y, sdR, 2, InkBlack)
	c.DrawTextCentered(sdRight.X, sdRight.Y-34, strings.ToUpper(now.Format("Jan")), FontMono, 15, InkMid)
	c.FillRoundedRect(sdRight.X-30, sdRight.Y-12, 60, 38, 6, InkBlack)
	c.DrawTextCentered(sdRight.X, sdRight.Y-6, fmt.Sprintf("%02d", now.Day()), FontBold, 26, InkWhite)
	c.DrawTextCentered(sdRight.X, sdRight.Y+30, shortWeekdayCN(now.Weekday()), FontRegular, 15, InkDark)

	// ---- SUB-DIAL 3 (BOTTOM): WEATHER & DAY PROGRESS ----
	sdBot := image.Pt(cx, cy+136)
	c.FillCircle(sdBot.X, sdBot.Y, 64, InkWhite)
	c.StrokeCircle(sdBot.X, sdBot.Y, 64, 2, InkDark)
	if snap.Weather.Condition != "" && snap.Weather.Condition != "离线" {
		c.DrawWeatherIcon(sdBot.X, sdBot.Y-14, 42, snap.Weather.Icon)
		c.DrawTextCentered(sdBot.X, sdBot.Y+18, fmt.Sprintf("%s° %s", formatTempInt(snap.Weather.TempC), snap.Weather.Condition), FontBold, 17, InkBlack)
	} else {
		c.DrawTextCentered(sdBot.X, sdBot.Y-12, dayProgressText(now), FontMono, 17, InkBlack)
	}

	// ---- DAUPHINE / SWORD MECHANICAL HANDS ----
	hourAng := (float64(now.Hour()%12)+float64(now.Minute())/60.0)*math.Pi/6.0 - math.Pi/2.0
	minAng := float64(now.Minute())*math.Pi/30.0 - math.Pi/2.0

	// Hour sword hand (length 195, tail 42, max half-width 15)
	drawSwordHand(c, cx, cy, hourAng, 195, 44, 15, InkBlack, InkWhite)
	// Minute lance hand (length 286, tail 54, max half-width 10)
	drawSwordHand(c, cx, cy, minAng, 286, 54, 10, InkBlack, InkTint)

	// Layered center pinion cap
	c.FillCircle(cx, cy, 18, InkBlack)
	c.FillCircle(cx, cy, 10, InkWhite)
	c.FillCircle(cx, cy, 5, InkBlack)

	// ---- BOTTOM ARCHITECTURAL DIGITAL & AGENDA PANEL ----
	panelX, panelY, panelW, panelH := 64, 994, w-128, 366
	c.FillRoundedRect(panelX+5, panelY+5, panelW, panelH, 18, InkBlack)
	c.FillRoundedRect(panelX, panelY, panelW, panelH, 18, InkWhite)
	c.StrokeRoundedRect(panelX, panelY, panelW, panelH, 18, 2, InkBlack)

	// Left: Crisp Digital Time + Day Progress Bar
	c.DrawText(panelX+34, panelY+22, now.Format("15:04"), FontBold, 96, InkBlack)
	pctDay := dayProgressPct(now)
	c.DrawText(panelX+330, panelY+36, fmt.Sprintf("今日进度  %.0f%%", pctDay), FontBold, 24, InkBlack)
	c.DrawProgressBar(panelX+330, panelY+74, panelW-366, 16, pctDay)
	c.DrawTextTrunc(panelX+330, panelY+104, panelW-366, cfg.Quote, FontRegular, 22, InkMid)

	c.HLine(panelX+30, panelY+148, panelW-60, 1, InkRule)

	// Upcoming schedule + live AI quota mini strip
	nextEv := findNextEvent(snap.Events, now)
	if nextEv != nil {
		timeTag := nextEv.Start.Format("15:04")
		if nextEv.AllDay {
			timeTag = "全天"
		} else if !sameDay(nextEv.Start, now) {
			timeTag = nextEv.Start.Format("01/02 15:04")
		}
		pw := c.DrawPill(panelX+30, panelY+168, "下一日程 "+timeTag, 20, InkBlack, InkWhite, false)
		c.DrawTextTrunc(panelX+44+pw, panelY+172, panelW-pw-80, nextEv.Title, FontBold, 26, InkBlack)
	} else {
		c.DrawText(panelX+32, panelY+172, "今日日程已全部完成 · 保持专注", FontBold, 24, InkDark)
	}

	// Compact AI Quota & Server glance bar at bottom of panel
	c.HLine(panelX+30, panelY+226, panelW-60, 1, InkRule)
	drawCoverGlanceStrip(c, panelX+30, panelY+242, panelW-60, snap)

	// Bottom micro navigation hint
	c.DrawText(panelX+30, panelY+324, "< 切换封面", FontRegular, 18, InkMuted)
	c.DrawTextCentered(w/2, panelY+324, "轻触屏幕唤醒仪表盘  ·  深度省电待机", FontRegular, 18, InkMid)
	c.DrawTextRight(panelX+panelW-30, panelY+324, "切换封面 >", FontRegular, 18, InkMuted)
}

// ============================================================================
// BUILT-IN COVER 1: BRAUN / TWEMCO SPLIT-FLAP FLIP CLOCK (经典机械翻页钟)
// ============================================================================

func drawFlipClockCover(
	c *Canvas,
	cfg config.CoverConfig,
	snap providers.Snapshot,
	batt hal.BatteryStatus,
	now time.Time,
) {
	w, h := c.Width(), c.Height()
	c.Clear(InkTint)

	// Subtle horizontal desk-clock casing frame
	c.FillRoundedRect(32, 32, w-64, h-64, 28, InkWhite)
	c.StrokeRoundedRect(32, 32, w-64, h-64, 28, 3, InkBlack)

	// Top Header Bar
	c.DrawPill(68, 66, "FLIP·CLOCK", 18, InkBlack, InkWhite, false)
	c.DrawText(224, 70, fmt.Sprintf("%04d年%02d月%02d日  %s", now.Year(), now.Month(), now.Day(), weekdayCN(now.Weekday())), FontBold, 26, InkBlack)
	c.DrawBatteryIcon(w-188, 72, batt.Percent, batt.Charging)
	if batt.Percent >= 0 {
		c.DrawTextRight(w-68, 70, fmt.Sprintf("%d%%", batt.Percent), FontMono, 24, InkBlack)
	}
	c.HLine(64, 126, w-128, 2, InkBlack)

	// ---- GIANT MECHANICAL SPLIT-FLAP TILES (HH : MM) ----
	tileW, tileH := 442, 510
	tileY := 174
	leftX := 68
	rightX := w - 68 - tileW

	hourStr := fmt.Sprintf("%02d", now.Hour())
	minStr := fmt.Sprintf("%02d", now.Minute())
	_, isoWeek := now.ISOWeek()
	ampm := "AM"
	if now.Hour() >= 12 {
		ampm = "PM"
	}

	drawSplitFlapTile(c, leftX, tileY, tileW, tileH, hourStr, ampm+" · 24H")
	drawSplitFlapTile(c, rightX, tileY, tileW, tileH, minStr, fmt.Sprintf("W%02d · D%03d", isoWeek, now.YearDay()))

	// Crisp center colon dots between HH and MM
	midX := w / 2
	c.FillCircle(midX, tileY+tileH/2-56, 11, InkBlack)
	c.FillCircle(midX, tileY+tileH/2+56, 11, InkBlack)

	// ---- DAY PROGRESS BAR ----
	progY := tileY + tileH + 46
	pctDay := dayProgressPct(now)
	c.DrawText(68, progY, fmt.Sprintf("今日时间进度  ·  已过 %.0f%%", pctDay), FontBold, 24, InkBlack)
	c.DrawTextRight(w-68, progY+2, fmt.Sprintf("剩余 %dh %dm", 23-now.Hour(), 59-now.Minute()), FontMono, 22, InkMid)
	c.DrawProgressBar(68, progY+40, w-136, 20, pctDay)

	// ---- WEATHER + SCHEDULE DUAL CARDS ----
	cardY := progY + 88
	cardH := 258
	leftCW := 396
	rightCW := w - 136 - leftCW - 22

	// Weather tile
	c.FillRoundedRect(68, cardY, leftCW, cardH, 18, InkTint)
	c.StrokeRoundedRect(68, cardY, leftCW, cardH, 18, 2, InkBlack)
	wd := snap.Weather
	c.DrawWeatherIcon(68+74, cardY+76, 74, wd.Icon)
	if wd.Condition != "" && wd.Condition != "离线" {
		c.DrawText(68+136, cardY+24, fmt.Sprintf("%s°", formatTempInt(wd.TempC)), FontBold, 74, InkBlack)
		c.DrawText(68+270, cardY+36, wd.City, FontBold, 26, InkBlack)
		c.DrawText(68+270, cardY+72, wd.Condition, FontRegular, 22, InkDark)
		c.HLine(68+24, cardY+136, leftCW-48, 1, InkRule)
		c.DrawText(68+24, cardY+154, fmt.Sprintf("最低 %s°  ·  最高 %s°", formatTempInt(wd.TodayMin), formatTempInt(wd.TodayMax)), FontBold, 22, InkBlack)
		c.DrawText(68+24, cardY+194, fmt.Sprintf("体感 %s°  ·  湿度 %d%%  ·  风 %.0fkm/h", formatTempInt(wd.FeelsLikeC), wd.HumidityPct, wd.WindKmh), FontRegular, 20, InkMid)
	} else {
		c.DrawText(68+136, cardY+44, "--°", FontBold, 68, InkBlack)
		c.DrawText(68+260, cardY+54, wd.City, FontBold, 26, InkBlack)
		c.DrawText(68+24, cardY+166, "等待 Wi-Fi 同步天气数据", FontRegular, 22, InkMid)
	}

	// Schedule tile
	rx := 68 + leftCW + 22
	c.FillRoundedRect(rx, cardY, rightCW, cardH, 18, InkWhite)
	c.StrokeRoundedRect(rx, cardY, rightCW, cardH, 18, 2, InkBlack)
	c.DrawText(rx+24, cardY+20, "即将到来日程", FontBold, 24, InkBlack)
	c.HLine(rx+24, cardY+58, rightCW-48, 1, InkRule)

	evs := upcomingEvents(snap.Events, now, 3)
	if len(evs) == 0 {
		c.DrawText(rx+24, cardY+116, "暂无即将到来的日程", FontRegular, 24, InkMid)
		if cfg.Quote != "" {
			c.DrawTextTrunc(rx+24, cardY+170, rightCW-48, cfg.Quote, FontBold, 24, InkBlack)
		}
	} else {
		for i, ev := range evs {
			ey := cardY + 74 + i*56
			tag := ev.Start.Format("15:04")
			if ev.AllDay {
				tag = "全天"
			} else if !sameDay(ev.Start, now) {
				tag = ev.Start.Format("01/02")
			}
			c.FillRoundedRect(rx+24, ey, 86, 34, 8, InkBlack)
			c.DrawTextCentered(rx+67, ey+6, tag, FontMono, 19, InkWhite)
			c.DrawTextTrunc(rx+124, ey+4, rightCW-148, ev.Title, FontBold, 23, InkBlack)
		}
	}

	// ---- QUOTA & SERVER GLANCE FOOTER ----
	footY := cardY + cardH + 26
	c.FillRoundedRect(68, footY, w-136, 174, 18, InkWhite)
	c.StrokeRoundedRect(68, footY, w-136, 174, 18, 2, InkRule)
	drawCoverGlanceStrip(c, 92, footY+18, w-184, snap)

	c.HLine(92, footY+112, w-184, 1, InkRule)
	c.DrawText(92, footY+128, "< 切换封面", FontRegular, 19, InkMuted)
	c.DrawTextCentered(w/2, footY+128, cfg.Quote+"  ·  轻触唤醒", FontRegular, 19, InkDark)
	c.DrawTextRight(w-92, footY+128, "切换封面 >", FontRegular, 19, InkMuted)
}

func drawSplitFlapTile(c *Canvas, x, y, w, h int, digits, cornerTag string) {
	// Layered mechanical shadow stack (gives real flip-card depth on e-ink)
	c.FillRoundedRect(x+8, y+10, w, h, 26, InkDark)
	c.FillRoundedRect(x+4, y+5, w, h, 26, InkMid)
	c.FillRoundedRect(x, y, w, h, 26, InkBlack)

	// Subtle lighter charcoal upper flap for tactile split contrast
	c.FillRoundedRect(x+4, y+4, w-8, h/2-6, 22, 0x1A)
	c.StrokeRoundedRect(x, y, w, h, 26, 3, InkBlack)

	// Corner micro label
	c.DrawText(x+26, y+22, cornerTag, FontMono, 20, InkMuted)

	// Huge crisp tabular digits centered vertically on the split hinge
	fontSize := 268
	tw := c.Fonts.MeasureString(FontBold, fontSize, digits)
	tx := x + (w-tw)/2
	ty := y + (h-fontSize)/2 + 12
	c.DrawText(tx, ty, digits, FontBold, fontSize, InkWhite)

	// Mechanical center split-hinge gap cutting cleanly through digits
	midY := y + h/2
	c.FillRect(x, midY-4, w, 8, InkWhite)
	c.HLine(x+4, midY-5, w-8, 1, InkBlack)
	c.HLine(x+4, midY+4, w-8, 1, InkBlack)

	// Left & right cylindrical hinge pins
	c.FillRoundedRect(x+10, midY-26, 16, 52, 6, InkWhite)
	c.StrokeRoundedRect(x+10, midY-26, 16, 52, 6, 2, InkBlack)
	c.FillRoundedRect(x+w-26, midY-26, 16, 52, 6, InkWhite)
	c.StrokeRoundedRect(x+w-26, midY-26, 16, 52, 6, 2, InkBlack)
}

// ============================================================================
// BUILT-IN COVER 2: INK-WASH ZEN MOUNTAIN LANDSCAPE (水墨远山时钟)
// ============================================================================

func drawInkLandscapeCover(c *Canvas, cfg config.CoverConfig, now time.Time) {
	drawInkLandscapePure(c)
	w, h := c.Width(), c.Height()
	// Crisp outer gallery border + vertical Chinese seal & quote at top-left
	c.StrokeRect(28, 28, w-56, h-56, 2, InkBlack)
	c.FillRoundedRect(76, 80, 56, 56, 6, InkBlack)
	c.DrawTextBoxCentered(76, 80, 56, 56, "墨", FontBold, 32, InkWhite)
	c.DrawText(152, 86, "INK·OS  ·  "+fmt.Sprintf("%02d月%02d日", now.Month(), now.Day()), FontMono, 22, InkDark)
	if cfg.Quote != "" {
		c.DrawText(152, 120, cfg.Quote, FontBold, 32, InkBlack)
	}
}

// drawInkLandscapePure draws the pure full-bleed 16-level dithered ink-wash mountain artwork with ZERO text or borders.
func drawInkLandscapePure(c *Canvas) {
	w, h := c.Width(), c.Height()
	c.Clear(InkWhite)

	// Render atmospheric ink-wash landscape into float buffer and apply 16-level Floyd-Steinberg dithering!
	buf := make([]float64, w*h)
	// Soft paper sky gradient (pure white -> very light mist near horizon)
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		sky := 255.0 - 20.0*math.Pow(t, 1.5)
		for x := 0; x < w; x++ {
			buf[y*w+x] = sky
		}
	}

	// Distant glowing sun halo in upper-right
	sunX, sunY, sunR := float64(w-240), 270.0, 76.0
	for y := int(sunY - sunR*2.2); y < int(sunY+sunR*2.2); y++ {
		if y < 0 || y >= h {
			continue
		}
		for x := int(sunX - sunR*2.2); x < int(sunX+sunR*2.2); x++ {
			if x < 0 || x >= w {
				continue
			}
			d := math.Hypot(float64(x)-sunX, float64(y)-sunY)
			if d < sunR {
				buf[y*w+x] = 248
			} else if d < sunR*1.04 {
				buf[y*w+x] = 150
			} else if d < sunR*2.0 {
				halo := (d - sunR) / sunR
				buf[y*w+x] = math.Min(buf[y*w+x], 235+20*halo)
			}
		}
	}

	// 5 layered ink-wash mountain ranges with soft vertical mist fade at ridge bases
	layers := []struct {
		baseY, amp, freq, phase float64
		topShade, mistShade     float64
	}{
		{460, 120, 0.0036, 0.4, 210, 248},
		{590, 155, 0.0049, 1.9, 168, 236},
		{735, 160, 0.0062, 3.4, 120, 212},
		{885, 130, 0.0078, 5.1, 74, 178},
		{1025, 95, 0.0094, 0.9, 34, 120},
	}
	for _, ly := range layers {
		for x := 0; x < w; x++ {
			fx := float64(x)
			ridge := ly.baseY -
				math.Sin(fx*ly.freq+ly.phase)*ly.amp*0.55 -
				math.Sin(fx*ly.freq*2.3+ly.phase*1.7)*ly.amp*0.26 -
				math.Cos(fx*ly.freq*0.48-ly.phase)*ly.amp*0.19
			ry := clampInt(int(ridge), 0, h-1)
			for y := ry; y < h; y++ {
				depth := math.Min(1.0, float64(y-ry)/220.0)
				shade := ly.topShade + (ly.mistShade-ly.topShade)*depth
				if y-ry < 3 {
					shade -= 18 // crisp ink ridge edge
				}
				buf[y*w+x] = clampFloat(shade, 0, 255)
			}
		}
	}

	// Floyd-Steinberg 16-level e-ink dithering for silky mist gradients
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			oldVal := clampFloat(buf[idx], 0, 255)
			newVal := math.Round(oldVal/17.0) * 17.0
			errVal := oldVal - newVal
			c.Img.Pix[y*c.Img.Stride+x] = uint8(clampFloat(newVal, 0, 255))
			if x+1 < w {
				buf[idx+1] += errVal * 7.0 / 16.0
			}
			if y+1 < h {
				if x > 0 {
					buf[idx+w-1] += errVal * 3.0 / 16.0
				}
				buf[idx+w] += errVal * 5.0 / 16.0
				if x+1 < w {
					buf[idx+w+1] += errVal * 1.0 / 16.0
				}
			}
		}
	}
}

// ============================================================================
// COVER HELPER GEOMETRY & GLANCE BAR
// ============================================================================

func drawRadialBaton(c *Canvas, cx, cy int, rIn, rOut, width float64, ang float64, shade uint8) {
	cosA, sinA := math.Cos(ang), math.Sin(ang)
	px, py := -sinA*(width/2.0), cosA*(width/2.0)
	pts := []image.Point{
		{X: cx + int(math.Round(cosA*rIn+px)), Y: cy + int(math.Round(sinA*rIn+py))},
		{X: cx + int(math.Round(cosA*rOut+px)), Y: cy + int(math.Round(sinA*rOut+py))},
		{X: cx + int(math.Round(cosA*rOut-px)), Y: cy + int(math.Round(sinA*rOut-py))},
		{X: cx + int(math.Round(cosA*rIn-px)), Y: cy + int(math.Round(sinA*rIn-py))},
	}
	c.FillPolygon(pts, shade)
}

func drawSwordHand(c *Canvas, cx, cy int, ang, tipLen, tailLen, halfW float64, bodyShade, facetShade uint8) {
	cosA, sinA := math.Cos(ang), math.Sin(ang)
	nx, ny := -sinA, cosA
	// Outer silhouette: tapered tail -> wide waist -> sharp sword tip
	waistDist := tipLen * 0.16
	pts := []image.Point{
		{X: cx + int(math.Round(-cosA*tailLen+nx*(halfW*0.42))), Y: cy + int(math.Round(-sinA*tailLen+ny*(halfW*0.42)))},
		{X: cx + int(math.Round(cosA*waistDist+nx*halfW)), Y: cy + int(math.Round(sinA*waistDist+ny*halfW))},
		{X: cx + int(math.Round(cosA*tipLen)), Y: cy + int(math.Round(sinA*tipLen))},
		{X: cx + int(math.Round(cosA*waistDist-nx*halfW)), Y: cy + int(math.Round(sinA*waistDist-ny*halfW))},
		{X: cx + int(math.Round(-cosA*tailLen-nx*(halfW*0.42))), Y: cy + int(math.Round(-sinA*tailLen-ny*(halfW*0.42)))},
	}
	c.FillPolygon(pts, bodyShade)

	// Inner bright facet along half of the blade (classic Dauphine watchmaker highlight)
	facetPts := []image.Point{
		{X: cx + int(math.Round(cosA*waistDist)), Y: cy + int(math.Round(sinA*waistDist))},
		{X: cx + int(math.Round(cosA*waistDist+nx*(halfW*0.55))), Y: cy + int(math.Round(sinA*waistDist+ny*(halfW*0.55)))},
		{X: cx + int(math.Round(cosA*(tipLen*0.82))), Y: cy + int(math.Round(sinA*(tipLen*0.82)))},
	}
	c.FillPolygon(facetPts, facetShade)
}

func drawCoverGlanceStrip(c *Canvas, x, y, w int, snap providers.Snapshot) {
	// Up to 3 AI quotas + 1 server glance pill cleanly arranged in 4 columns
	type chip struct {
		title string
		val   string
		pct   float64
	}
	var chips []chip
	for _, q := range snap.Quotas {
		if len(chips) >= 3 {
			break
		}
		chips = append(chips, chip{title: q.Label, val: q.PrimaryValue, pct: q.RemainingPct})
	}
	if len(snap.Servers) > 0 {
		sv := snap.Servers[0]
		chips = append(chips, chip{title: "CPU " + sv.Name, val: fmt.Sprintf("%.0f%%", sv.CPUPct), pct: sv.CPUPct})
	}
	if len(chips) == 0 {
		return
	}
	gap := 18
	cw := (w - gap*(len(chips)-1)) / len(chips)
	for i, ch := range chips {
		cx := x + i*(cw+gap)
		c.DrawTextTrunc(cx, y, cw-88, ch.title, FontRegular, 19, InkMid)
		c.DrawTextRight(cx+cw, y-2, ch.val, FontBold, 22, InkBlack)
		if ch.pct >= 0 {
			c.DrawProgressBar(cx, y+34, cw, 12, ch.pct)
		}
	}
}

func dayProgressPct(now time.Time) float64 {
	mins := float64(now.Hour()*60 + now.Minute())
	return mins / 1440.0 * 100.0
}

func dayProgressText(now time.Time) string {
	return fmt.Sprintf("今日 %.0f%%", dayProgressPct(now))
}
