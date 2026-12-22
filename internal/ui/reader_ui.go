package ui

import (
	"fmt"

	"kindle-inkos/internal/reader"
	"kindle-inkos/internal/weread"
)

// ============================================================================
// PAGE 6: NATIVE WEREAD BOOKSHELF + LOCAL BOOKS + OFFICIAL QR LOGIN MODAL
// ============================================================================

func drawWeReadShelfPage(c *Canvas, st RenderState) {
	pad := 32
	w := c.Width() - pad*2
	y := 78

	// 1. Header bar: Title + Login Status + Primary Buttons
	c.DrawText(pad, y, "微信读书", FontBold, 36, InkBlack)
	if st.WeReadLoggedIn {
		userLabel := st.WeReadUserName
		if userLabel == "" {
			userLabel = "已登录"
		}
		c.DrawPill(pad+164, y+5, "已登录 · "+userLabel, 18, InkBlack, InkWhite, false)
		c.DrawPill(pad+w-280, y+4, "同步书架", 20, InkBlack, InkWhite, false)
		c.AddHit("weread:sync", pad+w-286, y-2, 134, 48)
		c.DrawPill(pad+w-138, y+4, "退出登录", 20, InkTint, InkBlack, true)
		c.AddHit("weread:logout", pad+w-144, y-2, 144, 48)
	} else {
		c.DrawPill(pad+164, y+5, "未登录 · 内置样章/本地书", 18, InkTint, InkDark, true)
		c.DrawPill(pad+w-322, y+4, "微信扫码登录", 20, InkBlack, InkWhite, false)
		c.AddHit("weread:qr_start", pad+w-328, y-2, 178, 48)
		c.DrawPill(pad+w-136, y+4, "刷新本地", 20, InkTint, InkBlack, true)
		c.AddHit("weread:sync", pad+w-142, y-2, 142, 48)
	}
	y += 60

	// 2. Continue Reading Quick Ribbon (if any book exists)
	if len(st.WeReadBooks) > 0 {
		resumeIdx := 0
		if st.LastReadBookID != "" {
			for i, b := range st.WeReadBooks {
				if b.BookID == st.LastReadBookID {
					resumeIdx = i
					break
				}
			}
		}
		rb := st.WeReadBooks[resumeIdx]
		c.FillRoundedRect(pad, y, w, 74, 14, InkTint)
		c.StrokeRoundedRect(pad, y, w, 74, 14, 2, InkBlack)
		c.DrawPill(pad+18, y+18, "最近阅读", 18, InkBlack, InkWhite, false)
		c.DrawTextTrunc(pad+136, y+16, w-340, "《"+rb.Title+"》", FontBold, 25, InkBlack)
		c.DrawText(pad+136, y+46, fmt.Sprintf("%s  ·  已读 %d%%", rb.Author, rb.ProgressPct), FontRegular, 18, InkMid)
		c.DrawPill(pad+w-166, y+18, "继续阅读 →", 20, InkBlack, InkWhite, false)
		c.AddHit(fmt.Sprintf("book:open:%d", resumeIdx), pad, y, w, 74)
		y += 92
	}

	// 3. 3x2 Editorial Cover Grid (6 books per page)
	const perPage = 6
	totalBooks := len(st.WeReadBooks)
	totalPages := (totalBooks + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	curPage := clampInt(st.WeReadShelfPage, 0, totalPages-1)
	startIdx := curPage * perPage
	endIdx := startIdx + perPage
	if endIdx > totalBooks {
		endIdx = totalBooks
	}

	if totalBooks == 0 {
		c.FillRoundedRect(pad, y+40, w, 360, 18, InkTint)
		c.StrokeRoundedRect(pad, y+40, w, 360, 18, 2, InkRule)
		c.DrawTextCentered(c.Width()/2, y+170, "书架为空 · 请点击右上角「微信扫码登录」同步您的微信读书", FontBold, 26, InkDark)
		c.DrawTextCentered(c.Width()/2, y+224, "或通过 USB 将 .epub / .txt 电子书拷入 /mnt/us/documents/", FontRegular, 22, InkMid)
	} else {
		cols := 3
		colGap := 24
		rowGap := 24
		cardW := (w - colGap*(cols-1)) / cols
		cardH := 472

		for i := startIdx; i < endIdx; i++ {
			local := i - startIdx
			row := local / cols
			col := local % cols
			cx := pad + col*(cardW+colGap)
			cy := y + row*(cardH+rowGap)
			bk := st.WeReadBooks[i]

			c.FillRoundedRect(cx, cy, cardW, cardH, 16, InkWhite)
			c.StrokeRoundedRect(cx, cy, cardW, cardH, 16, 2, InkRule)

			covW, covH := cardW-32, 340
			c.DrawBookCoverThumb(cx+16, cy+14, covW, covH, bk.CoverPath, bk.Title, bk.Author, bk.Format)

			// Title + Author + Progress bar
			c.DrawTextTrunc(cx+16, cy+368, cardW-32, bk.Title, FontBold, 23, InkBlack)
			c.DrawTextTrunc(cx+16, cy+402, cardW-108, bk.Author, FontRegular, 18, InkMid)

			progStr := fmt.Sprintf("%d%%", bk.ProgressPct)
			if bk.Format == "local" && bk.ProgressPct == 0 {
				progStr = "本地"
			}
			c.DrawTextRight(cx+cardW-16, cy+402, progStr, FontMono, 18, InkDark)

			// Subtle book reading progress bar at bottom of card
			c.DrawProgressBar(cx+16, cy+436, cardW-32, 12, float64(bk.ProgressPct))

			c.AddHit(fmt.Sprintf("book:open:%d", i), cx, cy, cardW, cardH)
		}
	}

	// 4. Shelf Pagination Footer (y: 1244..1320)
	footY := c.Height() - 196
	c.FillRoundedRect(pad, footY, w, 66, 14, InkWhite)
	c.StrokeRoundedRect(pad, footY, w, 66, 14, 2, InkRule)

	prevPrimary := curPage > 0
	nextPrimary := curPage+1 < totalPages
	drawSmallNavBtn(c, pad+14, footY+11, 150, 44, "< 上一页", prevPrimary, "shelf:prev")
	c.DrawTextBoxCentered(pad+170, footY, w-340, 66, fmt.Sprintf("第 %d / %d 页  ·  共 %d 本书（官方直连 + 本地 EPUB/TXT）", curPage+1, totalPages, totalBooks), FontRegular, 20, InkDark)
	drawSmallNavBtn(c, pad+w-164, footY+11, 150, 44, "下一页 >", nextPrimary, "shelf:next")

	// 5. Optional Official WeRead QR Login Modal Overlay
	if st.WeReadQRActive {
		drawWeReadQRModal(c, st)
	}
}

func drawWeReadQRModal(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	c.DimRect(0, 64, w, h-64)
	c.AddHit("weread:qr_close", 0, 64, w, h-64)

	mw, mh := 780, 860
	mx := (w - mw) / 2
	my := 230
	c.FillRoundedRect(mx+10, my+10, mw, mh, 24, InkDark)
	c.FillRoundedRect(mx, my, mw, mh, 24, InkWhite)
	c.StrokeRoundedRect(mx, my, mw, mh, 24, 3, InkBlack)
	c.AddHit("weread:qr_noop", mx, my, mw, mh)

	c.DrawTextCentered(w/2, my+38, "微信读书 · 官方扫码登录", FontBold, 34, InkBlack)
	c.DrawTextCentered(w/2, my+88, "直连 weread.qq.com 官方接口 · 零第三方中转", FontRegular, 22, InkMid)
	c.HLine(mx+40, my+134, mw-80, 1, InkRule)

	qrSize := 380
	qrX := w/2 - qrSize/2
	qrY := my + 164
	if st.WeReadQRURL != "" {
		c.DrawQRCode(qrX, qrY, qrSize, st.WeReadQRURL)
	} else {
		c.FillRoundedRect(qrX, qrY, qrSize, qrSize, 12, InkTint)
		c.StrokeRoundedRect(qrX, qrY, qrSize, qrSize, 12, 2, InkBlack)
		c.DrawTextCentered(w/2, qrY+qrSize/2-14, "正在获取官方登录二维码...", FontBold, 24, InkDark)
	}

	hint := st.WeReadQRHint
	if hint == "" {
		hint = "请打开手机微信「扫一扫」扫描上方二维码"
	}
		c.FillRoundedRect(mx+48, my+574, mw-96, 62, 12, InkTint)
		c.DrawTextBoxCentered(mx+48, my+574, mw-96, 62, c.Fonts.Truncate(FontBold, 22, hint, mw-124), FontBold, 22, InkBlack)

	c.DrawTextCentered(w/2, my+658, "扫码确认后自动获取书架、章节与云端阅读进度", FontRegular, 20, InkDark)
	c.DrawTextCentered(w/2, my+690, "也可在「设置 → 配网中心」手动粘贴 Skill API Key / Cookie", FontRegular, 19, InkMid)

	btnW := (mw - 120) / 2
	drawActionBtn(c, mx+48, my+752, btnW, 64, "刷新二维码", false, "weread:qr_refresh")
	drawActionBtn(c, mx+mw-48-btnW, my+752, btnW, 64, "关闭窗口", true, "weread:qr_close")
}

// ============================================================================
// PAGE 7: NATIVE 300 PPI FULL-SCREEN E-INK READER (OFFICIAL KINDLE UX)
// ============================================================================

func drawReaderPage(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	c.Clear(InkWhite)

	style := st.ReaderStyle
	style.Normalize()

	// 1. Subtle Kindle-official top running header (y: 0..70)
	bookTitle := st.ReaderBook.Title
	if bookTitle == "" {
		bookTitle = "微信读书"
	}
	chapTitle := st.ReaderChapTitle
	c.DrawTextTrunc(style.MarginX, 28, (w-style.MarginX*2)/2-12, bookTitle, FontRegular, 20, InkMid)
	if chapTitle != "" {
		c.DrawTextRight(w-style.MarginX, 28, c.Fonts.Truncate(FontRegular, 20, chapTitle, (w-style.MarginX*2)/2), FontRegular, 20, InkMid)
	}
	c.HLine(style.MarginX, 66, w-style.MarginX*2, 1, InkLight)

	// 2. Typeset Body Lines (300 PPI crisp dark ink on pure white paper, honoring Aa InkWeight: 1=标准, 2=浓墨, 3=特粗)
	prevBoost := c.TextBoldBoost
	c.TextBoldBoost = style.InkWeight - 1
	for _, line := range st.ReaderPage.Lines {
		if line.IsRule {
			c.HLine(style.MarginX, line.Y, 96, 3, InkBlack)
			continue
		}
		fs := FontRegular
		if line.Bold || style.InkWeight >= 3 {
			fs = FontBold
		}
		c.DrawText(style.MarginX+line.IndentPx, line.Y, line.Text, fs, line.SizePx, InkBlack)
	}
	c.TextBoldBoost = prevBoost

	// 3. Subtle Kindle-official bottom running footer (y: h-64..h)
	c.HLine(style.MarginX, h-66, w-style.MarginX*2, 1, InkLight)
	pageInfo := fmt.Sprintf("第 %d / %d 页", st.ReaderPageIdx+1, maxInt(st.ReaderTotalPages, 1))
	c.DrawText(style.MarginX, h-46, pageInfo, FontMono, 20, InkMid)

	c.DrawTextCentered(w/2, h-46, fmt.Sprintf("全书 %d%%", clampInt(st.ReaderBookPct, 0, 100)), FontMono, 20, InkMid)

	battStr := "--%"
	if st.Battery.Percent >= 0 {
		battStr = fmt.Sprintf("%d%%", st.Battery.Percent)
	}
	c.DrawTextRight(w-style.MarginX, h-46, fmt.Sprintf("%s  ·  %s", st.Now.Format("15:04"), battStr), FontMono, 20, InkMid)

	// 4. Official Kindle Paperwhite Touch Zones (active when no overlay is blocking)
	// Top strip tap opens menu; swipe-down anywhere opens Global Control Center!
	c.AddHit("reader:toggle_menu", 0, 0, w, 108)
	c.AddHit("reader:prev", 0, 108, 280, h-216)
	c.AddHit("reader:toggle_menu", 280, 108, 340, h-216)
	c.AddHit("reader:next", 620, 108, w-620, h-216)
	c.AddHit("reader:toggle_menu", 0, h-108, w, 108)

	// 5. Overlays: Floating Reader Toolbar / Paginated TOC / Official Aa Typography Sheet
	if st.ReaderTOCOpen {
		drawReaderTOCOverlay(c, st)
	} else if st.ReaderAaOpen {
		drawReaderAaSheet(c, st)
	} else if st.ReaderMenuOpen {
		drawReaderFloatingBars(c, st)
	}
}

func drawReaderFloatingBars(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	pad := 28

	// Center area taps dismiss floating bars back to pure reading
	c.AddHit("reader:close_overlays", 0, 108, w, h-108-238)

	// TOP FLOATING BAR (y: 0..104, sits cleanly above chapter title at y=112)
	c.FillRect(0, 0, w, 104, InkWhite)
	c.HLine(0, 102, w, 3, InkBlack)
	c.AddHit("reader:noop", 0, 0, w, 104)

	leftBtnEnd := pad + 176
	rightBtnStart := w - pad - 286
	midCenter := (leftBtnEnd + rightBtnStart) / 2
	midMaxW := rightBtnStart - leftBtnEnd - 24

	drawActionBtn(c, pad, 20, 176, 60, "< 返回书架", false, "reader:back")

	c.DrawTextCentered(midCenter, 20, c.Fonts.Truncate(FontBold, 25, st.ReaderBook.Title, midMaxW), FontBold, 25, InkBlack)
	c.DrawTextCentered(midCenter, 56, c.Fonts.Truncate(FontRegular, 19, st.ReaderChapTitle, midMaxW), FontRegular, 19, InkMid)

	drawActionBtn(c, rightBtnStart, 20, 120, 60, "目录", false, "reader:open_toc")
	drawActionBtn(c, w-pad-152, 20, 152, 60, "控制中心", true, "cc:open")

	// BOTTOM FLOATING BAR (y: h-236..h)
	barY := h - 236
	c.FillRect(0, barY, w, 236, InkWhite)
	c.HLine(0, barY, w, 3, InkBlack)
	c.AddHit("reader:noop", 0, barY, w, 236)

	chapCount := maxInt(len(st.ReaderChapters), 1)
	c.DrawText(pad, barY+24, fmt.Sprintf("第 %d / %d 章  ·  本章第 %d / %d 页",
		st.ReaderChapIdx+1, chapCount, st.ReaderPageIdx+1, maxInt(st.ReaderTotalPages, 1)), FontBold, 22, InkBlack)
	c.DrawTextRight(w-pad, barY+24, fmt.Sprintf("全书进度 %d%%", clampInt(st.ReaderBookPct, 0, 100)), FontMono, 22, InkDark)

	// Progress track
	c.DrawProgressBar(pad, barY+66, w-pad*2, 18, float64(st.ReaderBookPct))

	// 4 Official Bottom Controls
	btnY := barY + 114
	gap := 16
	btnW := (w - pad*2 - gap*3) / 4
	drawActionBtn(c, pad, btnY, btnW, 66, "< 上一章", false, "reader:prev_chap")
	drawActionBtn(c, pad+btnW+gap, btnY, btnW, 66, "Aa 排版设置", true, "reader:open_aa")
	darkLabel := "夜间反色"
	if st.DarkMode {
		darkLabel = "日间白底"
	}
	drawActionBtn(c, pad+(btnW+gap)*2, btnY, btnW, 66, darkLabel, st.DarkMode, "cc:dark_mode")
	drawActionBtn(c, pad+(btnW+gap)*3, btnY, btnW, 66, "下一章 >", false, "reader:next_chap")

	c.DrawTextCentered(w/2, barY+196, "提示：左右轻触或滑动翻页 · 顶部下滑随时拉出全局控制中心", FontRegular, 18, InkMid)
}

func drawReaderTOCOverlay(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	drawerW := 860
	c.DimRect(drawerW, 0, w-drawerW, h)
	c.AddHit("toc:close", drawerW, 0, w-drawerW, h)

	c.FillRect(0, 0, drawerW, h, InkWhite)
	c.VLine(drawerW-3, 0, h, 3, InkBlack)
	c.AddHit("toc:noop", 0, 0, drawerW, h)

	pad := 32
	c.DrawText(pad, 34, "章节目录", FontBold, 34, InkBlack)
	c.DrawText(pad+164, 42, fmt.Sprintf("共 %d 章", len(st.ReaderChapters)), FontMono, 22, InkMid)
	drawActionBtn(c, drawerW-pad-134, 24, 134, 56, "关闭", true, "toc:close")
	c.HLine(pad, 98, drawerW-pad*2, 2, InkBlack)

	const perPage = 13
	total := len(st.ReaderChapters)
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	tocPage := clampInt(st.ReaderTOCPage, 0, totalPages-1)
	start := tocPage * perPage
	end := start + perPage
	if end > total {
		end = total
	}

	rowH := 86
	for i := start; i < end; i++ {
		ch := st.ReaderChapters[i]
		ry := 118 + (i-start)*rowH
		isCur := i == st.ReaderChapIdx
		if isCur {
			c.FillRoundedRect(pad, ry+4, drawerW-pad*2, rowH-10, 12, InkBlack)
			c.DrawTextTrunc(pad+22, ry+26, drawerW-pad*2-120, ch.Title, FontBold, 24, InkWhite)
			c.DrawTextRight(drawerW-pad-22, ry+28, "当前", FontBold, 20, InkLight)
		} else {
			c.DrawTextTrunc(pad+18, ry+26, drawerW-pad*2-60, ch.Title, FontRegular, 24, InkBlack)
			c.HLine(pad, ry+rowH-2, drawerW-pad*2, 1, InkLight)
		}
		c.AddHit(fmt.Sprintf("toc:jump:%d", i), pad, ry, drawerW-pad*2, rowH)
	}

	// TOC Pagination Footer
	footY := h - 104
	c.HLine(pad, footY-12, drawerW-pad*2, 1, InkRule)
	drawSmallNavBtn(c, pad, footY, 150, 52, "< 上一页", tocPage > 0, "toc:prev")
	c.DrawTextCentered(drawerW/2, footY+14, fmt.Sprintf("第 %d / %d 页", tocPage+1, totalPages), FontMono, 22, InkDark)
	drawSmallNavBtn(c, drawerW-pad-150, footY, 150, 52, "下一页 >", tocPage+1 < totalPages, "toc:next")
}

func drawReaderAaSheet(c *Canvas, st RenderState) {
	w, h := c.Width(), c.Height()
	sheetH := 750
	sheetY := h - sheetH

	c.DimRect(0, 0, w, sheetY)
	c.AddHit("aa:close", 0, 0, w, sheetY)

	c.FillRect(0, sheetY, w, sheetH, InkWhite)
	c.HLine(0, sheetY, w, 3, InkBlack)
	c.AddHit("aa:noop", 0, sheetY, w, sheetH)

	pad := 36
	cw := w - pad*2
	style := st.ReaderStyle
	style.Normalize()

	// Header
	c.DrawText(pad, sheetY+24, "Aa  排版与显示设置", FontBold, 32, InkBlack)
	drawActionBtn(c, w-pad-130, sheetY+16, 130, 52, "完成", true, "aa:close")
	c.HLine(pad, sheetY+82, cw, 1, InkRule)

	// 1. Font Size (30 / 34 / 38 / 42 / 46)
	y := sheetY + 100
	c.DrawText(pad, y, fmt.Sprintf("字号大小（当前 %d px）", style.FontSize), FontBold, 23, InkDark)
	sizes := []struct {
		label string
		val   int
	}{
		{"较小 30", 30},
		{"适中 34", 34},
		{"标准 38", 38},
		{"较大 42", 42},
		{"特大 46", 46},
	}
	gap := 14
	bw := (cw - gap*4) / 5
	for i, s := range sizes {
		bx := pad + i*(bw+gap)
		drawActionBtn(c, bx, y+36, bw, 54, s.label, style.FontSize == s.val, fmt.Sprintf("aa:size:%d", s.val))
	}

	// 2. Ink Weight / Boldness (1=标准 / 2=浓墨加深 / 3=特粗加黑)
	y += 112
	c.DrawText(pad, y, "字体粗细与墨色深浅（推荐浓墨/特粗）", FontBold, 23, InkDark)
	bw3 := (cw - gap*2) / 3
	drawActionBtn(c, pad, y+36, bw3, 54, "标准细墨", style.InkWeight == 1, "aa:weight:1")
	drawActionBtn(c, pad+bw3+gap, y+36, bw3, 54, "浓墨加深 (推荐)", style.InkWeight == 2, "aa:weight:2")
	drawActionBtn(c, pad+(bw3+gap)*2, y+36, bw3, 54, "特粗加黑", style.InkWeight == 3, "aa:weight:3")

	// 3. Line Spacing (1.45 / 1.65 / 1.90)
	y += 112
	c.DrawText(pad, y, "行间距", FontBold, 23, InkDark)
	lhs := []struct {
		label string
		id    string
		match bool
	}{
		{"紧凑 (1.45×)", "aa:lh:145", style.LineSpacing < 1.55},
		{"标准 (1.65×)", "aa:lh:165", style.LineSpacing >= 1.55 && style.LineSpacing < 1.78},
		{"宽松 (1.90×)", "aa:lh:190", style.LineSpacing >= 1.78},
	}
	for i, l := range lhs {
		bx := pad + i*(bw3+gap)
		drawActionBtn(c, bx, y+36, bw3, 54, l.label, l.match, l.id)
	}

	// 4. Horizontal Margins (44 / 64 / 92)
	y += 112
	c.DrawText(pad, y, "页面留白边距", FontBold, 23, InkDark)
	mgs := []struct {
		label string
		id    string
		match bool
	}{
		{"窄边距", "aa:margin:44", style.MarginX <= 52},
		{"适中边距", "aa:margin:64", style.MarginX > 52 && style.MarginX < 80},
		{"宽边距", "aa:margin:92", style.MarginX >= 80},
	}
	for i, m := range mgs {
		bx := pad + i*(bw3+gap)
		drawActionBtn(c, bx, y+36, bw3, 54, m.label, m.match, m.id)
	}

	// 5. Full-Refresh Interval & Global Dark Mode
	y += 112
	c.DrawText(pad, y, "抗残影全刷频率 & 夜间反色", FontBold, 23, InkDark)
	bw4 := (cw - gap*3) / 4
	drawActionBtn(c, pad, y+36, bw4, 54, "每 6 页全刷", style.FullRefreshPages == 6 || style.FullRefreshPages == 8, "aa:fr:6")
	drawActionBtn(c, pad+bw4+gap, y+36, bw4, 54, "每 12 页全刷", style.FullRefreshPages == 12, "aa:fr:12")
	drawActionBtn(c, pad+(bw4+gap)*2, y+36, bw4, 54, "仅手动全刷", style.FullRefreshPages == 0, "aa:fr:0")
	darkBtnLabel := "夜间黑底"
	if st.DarkMode {
		darkBtnLabel = "夜间: 已开启"
	}
	drawActionBtn(c, pad+(bw4+gap)*3, y+36, bw4, 54, darkBtnLabel, st.DarkMode, "cc:dark_mode")
}

func drawSmallNavBtn(c *Canvas, x, y, w, h int, label string, enabled bool, hitID string) {
	if enabled {
		c.FillRoundedRect(x, y, w, h, 10, InkBlack)
		c.DrawTextBoxCentered(x, y, w, h, label, FontBold, 21, InkWhite)
		c.AddHit(hitID, x, y, w, h)
	} else {
		c.FillRoundedRect(x, y, w, h, 10, InkTint)
		c.StrokeRoundedRect(x, y, w, h, 10, 1, InkRule)
		c.DrawTextBoxCentered(x, y, w, h, label, FontRegular, 21, InkMuted)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Compile-time check that types match reader & weread packages cleanly.
var (
	_ reader.Page
	_ weread.Book
)
