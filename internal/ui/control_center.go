package ui

import (
	"fmt"
	"image"
	"math"
)

// DrawControlCenter renders the official Kindle-grade Pull-Down Quick Actions Control Center
// over any page (including inside the full-screen WeRead reader).
func DrawControlCenter(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	const drawerH = 682

	// 1. Dim everything below the pull-down sheet & make tapping backdrop dismiss the drawer
	c.DimRect(0, drawerH, w, h-drawerH)
	c.AddHit("cc:close", 0, drawerH, w, h-drawerH)

	// 2. Crisp white pull-down sheet with thick bottom ink border
	c.FillRect(0, 0, w, drawerH, InkWhite)
	c.HLine(0, drawerH-3, w, 3, InkBlack)
	c.HLine(0, drawerH, w, 2, InkRule)

	// Swallow background taps inside the sheet before registering interactive tiles
	c.AddHit("cc:noop", 0, 0, w, drawerH)

	pad := 32
	cw := w - pad*2

	// Top header inside control center (optically vertically centered in 0..66)
	const headH = 66
	pw := c.DrawPill(pad, (headH-36)/2, "控制中心", 20, InkBlack, InkWhite, false)
	c.DrawTextVCentered(pad+pw+14, 0, headH, st.Now.Format("15:04")+"  ·  "+formatCNDate(st.Now)+" "+weekdayCN(st.Now.Weekday()), FontBold, 23, InkBlack)

	battStr := "--%"
	if st.Battery.Percent >= 0 {
		battStr = fmt.Sprintf("%d%%", st.Battery.Percent)
	}
	battTextW := c.Fonts.MeasureString(FontMono, 22, battStr)
	c.DrawTextRightVCentered(w-pad, 0, headH, battStr, FontMono, 22, InkBlack)
	battIconX := w - pad - battTextW - 10 - 50
	c.DrawBatteryIcon(battIconX, (headH-22)/2, st.Battery.Percent, st.Battery.Charging)

	netBadge := "离线"
	if st.AirplaneMode {
		netBadge = "飞行模式"
	} else if st.WiFi.Connected {
		if st.WiFi.SSID != "" {
			netBadge = st.WiFi.SSID
		} else {
			netBadge = "Wi-Fi 已连"
		}
	}
	c.DrawTextRightVCentered(battIconX-18, 0, headH, netBadge, FontMono, 20, InkMid)
	c.HLine(pad, headH, cw, 1, InkRule)

	// Row 1: 4 Official-style Quick Toggle Tiles with crisp vector monochrome icons (y: 86..218)
	tileY, tileH := 86, 132
	gap := 18
	tileW := (cw - gap*3) / 4

	wifiOn := st.WiFi.Connected && !st.AirplaneMode
	wifiSub := "已关闭"
	if wifiOn {
		if st.WiFi.SSID != "" {
			wifiSub = st.WiFi.SSID
		} else {
			wifiSub = "已连接"
		}
	}
	airSub := "已关闭"
	if st.AirplaneMode {
		airSub = "已开启"
	}
	darkSub := "白底黑字"
	if st.DarkMode {
		darkSub = "黑底反色"
	}

	toggles := []struct {
		id     string
		kind   string
		label  string
		sub    string
		active bool
	}{
		{"cc:airplane", "airplane", "飞行模式", airSub, st.AirplaneMode},
		{"cc:wifi", "wifi", "Wi-Fi", wifiSub, wifiOn},
		{"cc:dark_mode", "dark", "夜间模式", darkSub, st.DarkMode},
		{"cc:settings", "settings", "全部设置", "系统与配网", false},
	}

	for i, tg := range toggles {
		tx := pad + i*(tileW+gap)
		drawQuickToggleTile(c, tx, tileY, tileW, tileH, tg.kind, tg.label, tg.sub, tg.active, tg.id)
	}

	// Row 2: Tactile 24-Level Frontlight Brightness Slider Card (y: 238..448)
	flY, flH := 238, 210
	c.FillRoundedRect(pad, flY, cw, flH, 16, InkTint)
	c.StrokeRoundedRect(pad, flY, cw, flH, 16, 2, InkBlack)

	c.DrawText(pad+26, flY+20, "阅读前光亮度", FontBold, 25, InkBlack)
	c.DrawTextRight(pad+cw-26, flY+18, fmt.Sprintf("%d / 24", st.Frontlight), FontMono, 26, InkBlack)

	// Slider bar with [-] and [+] buttons
	barRowY := flY + 68
	btnSz := 54
	// [-] button
	c.FillRoundedRect(pad+24, barRowY, btnSz, btnSz, 12, InkWhite)
	c.StrokeRoundedRect(pad+24, barRowY, btnSz, btnSz, 12, 2, InkBlack)
	c.HLine(pad+24+15, barRowY+btnSz/2-2, btnSz-30, 4, InkBlack)
	c.AddHit("cc:fl_minus", pad+20, barRowY-4, btnSz+8, btnSz+8)

	// [+] button
	plusX := pad + cw - 24 - btnSz
	c.FillRoundedRect(plusX, barRowY, btnSz, btnSz, 12, InkWhite)
	c.StrokeRoundedRect(plusX, barRowY, btnSz, btnSz, 12, 2, InkBlack)
	c.HLine(plusX+15, barRowY+btnSz/2-2, btnSz-30, 4, InkBlack)
	c.VLine(plusX+btnSz/2-2, barRowY+15, btnSz-30, 4, InkBlack)
	c.AddHit("cc:fl_plus", plusX-4, barRowY-4, btnSz+8, btnSz+8)

	// Continuous interactive brightness bar between [-] and [+]
	sliderX := pad + 24 + btnSz + 18
	sliderW := plusX - 18 - sliderX
	sliderY := barRowY + 13
	sliderH := 28
	c.FillRoundedRect(sliderX, sliderY, sliderW, sliderH, 14, InkWhite)
	c.StrokeRoundedRect(sliderX, sliderY, sliderW, sliderH, 14, 2, InkBlack)

	fillW := 0
	if st.Frontlight > 0 {
		fillW = (sliderW - 4) * clampInt(st.Frontlight, 0, 24) / 24
		if fillW < 18 {
			fillW = 18
		}
		c.FillRoundedRect(sliderX+2, sliderY+2, fillW, sliderH-4, 12, InkBlack)
	}
	for step := 4; step < 24; step += 4 {
		tx := sliderX + sliderW*step/24
		col := InkRule
		if tx < sliderX+fillW {
			col = InkMid
		}
		c.VLine(tx, sliderY+5, sliderH-10, 1, col)
	}
	knobX := sliderX + sliderW*clampInt(st.Frontlight, 0, 24)/24
	knobX = clampInt(knobX, sliderX+16, sliderX+sliderW-16)
	c.FillCircle(knobX, sliderY+sliderH/2, 18, InkWhite)
	c.StrokeCircle(knobX, sliderY+sliderH/2, 18, 3, InkBlack)
	c.FillCircle(knobX, sliderY+sliderH/2, 6, InkBlack)
	c.AddHit("cc:fl_bar", sliderX, barRowY-6, sliderW, btnSz+12)

	// 5 Quick Brightness Preset Pills
	presets := []struct {
		id    string
		label string
		val   int
	}{
		{"cc:fl_0", "关闭 0", 0},
		{"cc:fl_6", "夜间 6", 6},
		{"cc:fl_12", "室内 12", 12},
		{"cc:fl_18", "明亮 18", 18},
		{"cc:fl_24", "最亮 24", 24},
	}
	pGap := 14
	pW := (cw - 48 - pGap*4) / 5
	pY := flY + 140
	for i, pr := range presets {
		px := pad + 24 + i*(pW+pGap)
		active := st.Frontlight == pr.val
		if active {
			c.FillRoundedRect(px, pY, pW, 48, 24, InkBlack)
			c.DrawTextBoxCentered(px, pY, pW, 48, pr.label, FontBold, 21, InkWhite)
		} else {
			c.FillRoundedRect(px, pY, pW, 48, 24, InkWhite)
			c.StrokeRoundedRect(px, pY, pW, 48, 24, 2, InkBlack)
			c.DrawTextBoxCentered(px, pY, pW, 48, pr.label, FontBold, 21, InkBlack)
		}
		c.AddHit(pr.id, px, pY, pW, 48)
	}

	// Row 3: 4 Standalone System Action Tiles (y: 470..574)
	actY, actH := 470, 102
	actW := (cw - gap*3) / 4
	actions := []struct {
		id    string
		label string
		sub   string
	}{
		{"cc:sync", "立即同步", "刷新全部数据"},
		{"cc:full_refresh", "全刷清残影", "GC16 净屏"},
		{"cc:usb_mode", "USB 传书", "导出存储盘"},
		{"cc:cover", "省电封面", "锁定并休眠"},
	}
	for i, ac := range actions {
		ax := pad + i*(actW+gap)
		c.FillRoundedRect(ax, actY, actW, actH, 14, InkWhite)
		c.StrokeRoundedRect(ax, actY, actW, actH, 14, 2, InkBlack)
		c.DrawTextBoxCentered(ax, actY+12, actW, 44, ac.label, FontBold, 24, InkBlack)
		c.DrawTextBoxCentered(ax, actY+54, actW, 34, ac.sub, FontRegular, 18, InkMid)
		c.AddHit(ac.id, ax, actY, actW, actH)
	}

	// Bottom pull-up close handle (y: 594..674)
	c.DrawTextBoxCentered(pad, 588, cw, 44, "上滑或轻触下方空白收起控制中心", FontRegular, 20, InkMid)
	c.FillRoundedRect(w/2-60, 646, 120, 8, 4, InkDark)
	c.AddHit("cc:close", pad, 586, cw, 92)
}

func drawQuickToggleTile(c *Canvas, x, y, w, h int, kind, label, sub string, active bool, hitID string) {
	fg := InkBlack
	subCol := InkMid
	bg := InkWhite
	if active {
		bg = InkBlack
		fg = InkWhite
		subCol = InkLight
		c.FillRoundedRect(x, y, w, h, 16, InkBlack)
	} else {
		c.FillRoundedRect(x, y, w, h, 16, InkWhite)
		c.StrokeRoundedRect(x, y, w, h, 16, 2, InkBlack)
	}

	drawCCVectorIcon(c, x+w/2, y+34, kind, fg, bg)
	c.DrawTextBoxCentered(x, y+60, w, 34, label, FontBold, 24, fg)
	c.DrawTextBoxCentered(x, y+94, w, 28, c.Fonts.Truncate(FontRegular, 18, sub, w-20), FontRegular, 18, subCol)
	c.AddHit(hitID, x, y, w, h)
}

// drawCCVectorIcon renders crisp 300 PPI monochrome vector icons with zero font-emoji dependency.
func drawCCVectorIcon(c *Canvas, cx, cy int, kind string, fg, bg uint8) {
	switch kind {
	case "airplane":
		// Fuselage
		c.DrawLine(cx, cy-17, cx, cy+16, 4, fg)
		// Swept main wings
		c.FillPolygon([]image.Point{
			{X: cx, Y: cy - 6},
			{X: cx + 18, Y: cy + 5},
			{X: cx + 18, Y: cy + 9},
			{X: cx, Y: cy + 2},
			{X: cx - 18, Y: cy + 9},
			{X: cx - 18, Y: cy + 5},
		}, fg)
		// Tail fin
		c.DrawLine(cx-8, cy+15, cx+8, cy+15, 3, fg)
	case "wifi":
		c.FillCircle(cx, cy+12, 3, fg)
		for _, r := range []int{9, 15, 21} {
			for deg := -135; deg <= -45; deg += 4 {
				rad := float64(deg) * math.Pi / 180.0
				px := cx + int(math.Round(math.Cos(rad)*float64(r)))
				py := cy + 12 + int(math.Round(math.Sin(rad)*float64(r)))
				c.FillCircle(px, py, 1, fg)
			}
		}
	case "dark":
		// Crisp half-contrast moon icon
		c.StrokeCircle(cx, cy, 15, 3, fg)
		c.FillCircle(cx-4, cy, 13, fg)
		c.FillCircle(cx+4, cy-2, 11, bg)
	case "settings":
		// 3 crisp equalizer / control sliders icon
		for i, knobOff := range []int{-7, 7, -3} {
			ly := cy - 11 + i*11
			c.HLine(cx-16, ly, 32, 3, fg)
			c.FillCircle(cx+knobOff, ly+1, 5, fg)
			c.FillCircle(cx+knobOff, ly+1, 2, bg)
		}
	}
}
