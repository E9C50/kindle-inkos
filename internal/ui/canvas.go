package ui

import (
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"kindle-inkos/internal/providers"
)

// High-contrast 16-level E-Ink monochrome palette (tuned dark & bold for real 300 PPI Carta displays)
const (
	InkBlack uint8 = 0x00
	InkDark  uint8 = 0x10
	InkMid   uint8 = 0x2E
	InkMuted uint8 = 0x4A
	InkRule  uint8 = 0xA8
	InkLight uint8 = 0xD8
	InkTint  uint8 = 0xEE
	InkWhite uint8 = 0xFF
)

type HitRegion struct {
	ID   string
	Rect image.Rectangle
}

type Canvas struct {
	Img           *image.Gray
	Fonts         *FontBook
	Hits          []HitRegion
	NoInvertRects []image.Rectangle
	TextBoldBoost int // 0=normal, 1=e-ink medium ink boost (default), 2=extra bold
}

func NewCanvas(w, h int, fonts *FontBook) *Canvas {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = InkWhite
	}
	return &Canvas{
		Img:           img,
		Fonts:         fonts,
		TextBoldBoost: 1,
	}
}

func (c *Canvas) Width() int  { return c.Img.Bounds().Dx() }
func (c *Canvas) Height() int { return c.Img.Bounds().Dy() }

func (c *Canvas) Clear(v uint8) {
	for i := range c.Img.Pix {
		c.Img.Pix[i] = v
	}
	c.Hits = c.Hits[:0]
	c.NoInvertRects = c.NoInvertRects[:0]
}

func (c *Canvas) AddHit(id string, x, y, w, h int) {
	c.Hits = append(c.Hits, HitRegion{
		ID:   id,
		Rect: image.Rect(x, y, x+w, y+h),
	})
}

func (c *Canvas) HitTest(x, y int) string {
	pt := image.Pt(x, y)
	for i := len(c.Hits) - 1; i >= 0; i-- {
		if pt.In(c.Hits[i].Rect) {
			return c.Hits[i].ID
		}
	}
	return ""
}

func (c *Canvas) SetPx(x, y int, v uint8) {
	if x < 0 || y < 0 || x >= c.Width() || y >= c.Height() {
		return
	}
	c.Img.Pix[y*c.Img.Stride+x] = v
}

func (c *Canvas) FillRect(x, y, w, h int, v uint8) {
	if w <= 0 || h <= 0 {
		return
	}
	x0 := clampInt(x, 0, c.Width())
	y0 := clampInt(y, 0, c.Height())
	x1 := clampInt(x+w, 0, c.Width())
	y1 := clampInt(y+h, 0, c.Height())
	for py := y0; py < y1; py++ {
		off := py * c.Img.Stride
		for px := x0; px < x1; px++ {
			c.Img.Pix[off+px] = v
		}
	}
}

func (c *Canvas) HLine(x, y, w, thickness int, v uint8) {
	c.FillRect(x, y, w, thickness, v)
}

func (c *Canvas) VLine(x, y, h, thickness int, v uint8) {
	c.FillRect(x, y, thickness, h, v)
}

func (c *Canvas) DashedHLine(x, y, w, dash, gap int, v uint8) {
	for px := x; px < x+w; px += dash + gap {
		dw := dash
		if px+dw > x+w {
			dw = x + w - px
		}
		c.FillRect(px, y, dw, 1, v)
	}
}

func (c *Canvas) StrokeRect(x, y, w, h, thickness int, v uint8) {
	c.FillRect(x, y, w, thickness, v)
	c.FillRect(x, y+h-thickness, w, thickness, v)
	c.FillRect(x, y, thickness, h, v)
	c.FillRect(x+w-thickness, y, thickness, h, v)
}

func (c *Canvas) FillRoundedRect(x, y, w, h, r int, v uint8) {
	if r <= 0 {
		c.FillRect(x, y, w, h, v)
		return
	}
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	c.FillRect(x+r, y, w-2*r, h, v)
	c.FillRect(x, y+r, r, h-2*r, v)
	c.FillRect(x+w-r, y+r, r, h-2*r, v)

	r2 := r * r
	for dy := 0; dy < r; dy++ {
		for dx := 0; dx < r; dx++ {
			ox := r - dx
			oy := r - dy
			if ox*ox+oy*oy <= r2 {
				c.SetPx(x+dx, y+dy, v)
				c.SetPx(x+w-1-dx, y+dy, v)
				c.SetPx(x+dx, y+h-1-dy, v)
				c.SetPx(x+w-1-dx, y+h-1-dy, v)
			}
		}
	}
}

func (c *Canvas) StrokeRoundedRect(x, y, w, h, r, thickness int, v uint8) {
	if r <= 0 {
		c.StrokeRect(x, y, w, h, thickness, v)
		return
	}
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	c.FillRect(x+r, y, w-2*r, thickness, v)
	c.FillRect(x+r, y+h-thickness, w-2*r, thickness, v)
	c.FillRect(x, y+r, thickness, h-2*r, v)
	c.FillRect(x+w-thickness, y+r, thickness, h-2*r, v)

	rOut := float64(r)
	rIn := float64(r - thickness)
	if rIn < 0 {
		rIn = 0
	}
	for dy := 0; dy <= r; dy++ {
		for dx := 0; dx <= r; dx++ {
			dist := math.Hypot(float64(r-dx), float64(r-dy))
			if dist <= rOut+0.3 && dist >= rIn-0.3 {
				c.SetPx(x+dx, y+dy, v)
				c.SetPx(x+w-1-dx, y+dy, v)
				c.SetPx(x+dx, y+h-1-dy, v)
				c.SetPx(x+w-1-dx, y+h-1-dy, v)
			}
		}
	}
}

func (c *Canvas) FillCircle(cx, cy, r int, v uint8) {
	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r2 {
				c.SetPx(cx+dx, cy+dy, v)
			}
		}
	}
}

func (c *Canvas) StrokeCircle(cx, cy, r, thickness int, v uint8) {
	rOut := float64(r)
	rIn := float64(r - thickness)
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			d := math.Hypot(float64(dx), float64(dy))
			if d <= rOut+0.3 && d >= rIn-0.3 {
				c.SetPx(cx+dx, cy+dy, v)
			}
		}
	}
}

func (c *Canvas) DrawLine(x0, y0, x1, y1, thickness int, v uint8) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	steps := int(math.Max(math.Abs(dx), math.Abs(dy)))
	if steps == 0 {
		c.FillCircle(x0, y0, thickness/2, v)
		return
	}
	rad := thickness / 2
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		px := int(math.Round(float64(x0) + dx*t))
		py := int(math.Round(float64(y0) + dy*t))
		if rad <= 0 {
			c.SetPx(px, py, v)
		} else {
			c.FillCircle(px, py, rad, v)
		}
	}
}

// FillPolygon rasterizes a convex or concave polygon cleanly via scanline fill.
func (c *Canvas) FillPolygon(pts []image.Point, v uint8) {
	n := len(pts)
	if n < 3 {
		return
	}
	minY, maxY := pts[0].Y, pts[0].Y
	for _, p := range pts[1:] {
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	minY = clampInt(minY, 0, c.Height()-1)
	maxY = clampInt(maxY, 0, c.Height()-1)

	xs := make([]int, 0, n)
	for y := minY; y <= maxY; y++ {
		xs = xs[:0]
		fy := float64(y) + 0.5
		for i := 0; i < n; i++ {
			p1 := pts[i]
			p2 := pts[(i+1)%n]
			y1, y2 := float64(p1.Y), float64(p2.Y)
			if (y1 <= fy && y2 > fy) || (y2 <= fy && y1 > fy) {
				ix := float64(p1.X) + (fy-y1)*(float64(p2.X)-float64(p1.X))/(y2-y1)
				xs = append(xs, int(math.Round(ix)))
			}
		}
		// Insertion sort small intersection slice
		for i := 1; i < len(xs); i++ {
			key := xs[i]
			j := i - 1
			for j >= 0 && xs[j] > key {
				xs[j+1] = xs[j]
				j--
			}
			xs[j+1] = key
		}
		for i := 0; i+1 < len(xs); i += 2 {
			x0 := clampInt(xs[i], 0, c.Width()-1)
			x1 := clampInt(xs[i+1], 0, c.Width()-1)
			off := y * c.Img.Stride
			for x := x0; x <= x1; x++ {
				c.Img.Pix[off+x] = v
			}
		}
	}
}

// DrawArc draws a crisp circular arc from startDeg to endDeg (degrees, 0 = 3 o'clock, -90 = 12 o'clock).
func (c *Canvas) DrawArc(cx, cy, r, thickness int, startDeg, endDeg float64, v uint8) {
	if endDeg < startDeg {
		startDeg, endDeg = endDeg, startDeg
	}
	steps := int(math.Max(24, (endDeg-startDeg)*float64(r)/60.0))
	rad := thickness / 2
	for i := 0; i <= steps; i++ {
		deg := startDeg + (endDeg-startDeg)*float64(i)/float64(steps)
		a := deg * math.Pi / 180.0
		px := cx + int(math.Round(math.Cos(a)*float64(r)))
		py := cy + int(math.Round(math.Sin(a)*float64(r)))
		if rad <= 0 {
			c.SetPx(px, py, v)
		} else {
			c.FillCircle(px, py, rad, v)
		}
	}
}

// DrawText draws text with top-left alignment at (x, y), with automatic per-rune CJK fallback
// and subpixel E-Ink ink-weight boosting so strokes stay rich and legible on real 300 PPI Carta screens.
func (c *Canvas) DrawText(x, y int, text string, style FontStyle, sizePx int, shade uint8) {
	if text == "" {
		return
	}
	effStyle := style
	if c.TextBoldBoost >= 2 && style == FontRegular {
		effStyle = FontBold
	}
	primaryFace := c.Fonts.Face(effStyle, sizePx)
	ascent := primaryFace.Metrics().Ascent
	c.drawTextAtBaseline(x, fixed.I(y)+ascent, text, style, sizePx, shade)
}

func (c *Canvas) drawTextAtBaseline(x int, baseY fixed.Int26_6, text string, style FontStyle, sizePx int, shade uint8) {
	if text == "" {
		return
	}
	effStyle := style
	if c.TextBoldBoost >= 2 && style == FontRegular {
		effStyle = FontBold
	}
	dot := fixed.Point26_6{X: fixed.I(x), Y: baseY}
	src := image.NewUniform(color.Gray{Y: shade})

	for _, run := range c.Fonts.SplitRuns(effStyle, text) {
		face := c.Fonts.Face(run.style, sizePx)
		d := &font.Drawer{
			Dst:  c.Img,
			Src:  src,
			Face: face,
			Dot:  dot,
		}
		d.DrawString(run.text)

		// Subpixel ink-boost pass (~0.56px horizontal micro-offset) deepens anti-aliased thin strokes
		// cleanly on reflective E-Ink without changing line metrics or causing jaggedness.
		if c.TextBoldBoost >= 1 && sizePx >= 18 {
			shiftX := fixed.Int26_6(36)
			if c.TextBoldBoost >= 2 {
				shiftX = fixed.Int26_6(56)
			}
			d2 := &font.Drawer{
				Dst:  c.Img,
				Src:  src,
				Face: face,
				Dot:  fixed.Point26_6{X: dot.X + shiftX, Y: dot.Y},
			}
			d2.DrawString(run.text)
		}
		dot = d.Dot
	}
}

// opticalCenterBaseline computes the exact glyph baseline Y that visually centers ink inside [boxY, boxY+boxH],
// compensating for font-specific Ascent/Descent inflation (such as Microsoft YaHei).
func (c *Canvas) opticalCenterBaseline(style FontStyle, sizePx int, text string, boxY, boxH int) fixed.Int26_6 {
	effStyle := style
	if c.TextBoldBoost >= 2 && style == FontRegular {
		effStyle = FontBold
	}
	face := c.Fonts.Face(effStyle, sizePx)
	sample := "国H"
	allASCII := text != ""
	for _, r := range text {
		if r > 127 {
			allASCII = false
			break
		}
	}
	if allASCII {
		sample = text
	}
	b, _ := font.BoundString(face, sample)
	boxMid := fixed.I(boxY) + fixed.I(boxH)/2
	inkMid := (b.Min.Y + b.Max.Y) / 2
	return boxMid - inkMid
}

// DrawTextVCentered draws left-aligned text optically vertically centered inside [boxY, boxY+boxH].
func (c *Canvas) DrawTextVCentered(x, boxY, boxH int, text string, style FontStyle, sizePx int, shade uint8) {
	if text == "" {
		return
	}
	baseY := c.opticalCenterBaseline(style, sizePx, text, boxY, boxH)
	c.drawTextAtBaseline(x, baseY, text, style, sizePx, shade)
}

// DrawTextRightVCentered draws right-aligned text optically vertically centered inside [boxY, boxY+boxH].
func (c *Canvas) DrawTextRightVCentered(rightX, boxY, boxH int, text string, style FontStyle, sizePx int, shade uint8) {
	if text == "" {
		return
	}
	w := c.Fonts.MeasureString(style, sizePx, text)
	baseY := c.opticalCenterBaseline(style, sizePx, text, boxY, boxH)
	c.drawTextAtBaseline(rightX-w, baseY, text, style, sizePx, shade)
}

// DrawTextBoxCentered draws text optically centered BOTH horizontally and vertically inside (boxX, boxY, boxW, boxH).
func (c *Canvas) DrawTextBoxCentered(boxX, boxY, boxW, boxH int, text string, style FontStyle, sizePx int, shade uint8) {
	if text == "" {
		return
	}
	w := c.Fonts.MeasureString(style, sizePx, text)
	baseY := c.opticalCenterBaseline(style, sizePx, text, boxY, boxH)
	c.drawTextAtBaseline(boxX+(boxW-w)/2, baseY, text, style, sizePx, shade)
}

// DrawTextTruncVCentered draws truncated text optically vertically centered inside [boxY, boxY+boxH].
func (c *Canvas) DrawTextTruncVCentered(x, boxY, boxH, maxW int, text string, style FontStyle, sizePx int, shade uint8) {
	t := c.Fonts.Truncate(style, sizePx, text, maxW)
	c.DrawTextVCentered(x, boxY, boxH, t, style, sizePx, shade)
}

func (c *Canvas) DrawTextRight(rightX, y int, text string, style FontStyle, sizePx int, shade uint8) {
	w := c.Fonts.MeasureString(style, sizePx, text)
	c.DrawText(rightX-w, y, text, style, sizePx, shade)
}

func (c *Canvas) DrawTextCentered(centerX, y int, text string, style FontStyle, sizePx int, shade uint8) {
	w := c.Fonts.MeasureString(style, sizePx, text)
	c.DrawText(centerX-w/2, y, text, style, sizePx, shade)
}

func (c *Canvas) DrawTextTrunc(x, y, maxW int, text string, style FontStyle, sizePx int, shade uint8) {
	t := c.Fonts.Truncate(style, sizePx, text, maxW)
	c.DrawText(x, y, t, style, sizePx, shade)
}

// DrawPill draws a crisp rounded tag pill with optical vertical+horizontal centering and returns its width.
func (c *Canvas) DrawPill(x, y int, text string, sizePx int, bg, fg uint8, border bool) int {
	tw := c.Fonts.MeasureString(FontBold, sizePx, text)
	padX := 16
	h := sizePx + 16
	w := tw + padX*2
	c.FillRoundedRect(x, y, w, h, h/2, bg)
	if border {
		c.StrokeRoundedRect(x, y, w, h, h/2, 2, InkBlack)
	}
	c.DrawTextBoxCentered(x, y, w, h, text, FontBold, sizePx, fg)
	return w
}

// DrawProgressBar draws an editorial high-contrast E-Ink progress bar.
func (c *Canvas) DrawProgressBar(x, y, w, h int, pct float64) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	r := h / 2
	c.FillRoundedRect(x, y, w, h, r, InkTint)
	c.StrokeRoundedRect(x, y, w, h, r, 2, InkDark)
	fillW := int(math.Round(float64(w-4) * pct / 100.0))
	if fillW > 2 {
		c.FillRoundedRect(x+2, y+2, fillW, h-4, (h-4)/2, InkBlack)
	}
}

// DrawWeatherIcon renders crisp monochrome vector icons tuned for 300 PPI e-ink.
func (c *Canvas) DrawWeatherIcon(cx, cy, size int, icon providers.WeatherIcon) {
	r := size / 4
	switch icon {
	case providers.IconSunny:
		c.FillCircle(cx, cy, r, InkBlack)
		c.FillCircle(cx, cy, r-4, InkWhite)
		c.FillCircle(cx, cy, r-9, InkBlack)
		for i := 0; i < 8; i++ {
			ang := float64(i) * math.Pi / 4
			x0 := cx + int(math.Cos(ang)*float64(r+6))
			y0 := cy + int(math.Sin(ang)*float64(r+6))
			x1 := cx + int(math.Cos(ang)*float64(r+16))
			y1 := cy + int(math.Sin(ang)*float64(r+16))
			c.DrawLine(x0, y0, x1, y1, 3, InkBlack)
		}
	case providers.IconPartlyCloudy:
		// Sun tucked behind cloud
		sx, sy := cx-size/6, cy-size/6
		c.StrokeCircle(sx, sy, r-3, 3, InkDark)
		for i := 0; i < 6; i++ {
			ang := float64(i)*math.Pi/3 - math.Pi/6
			c.DrawLine(sx+int(math.Cos(ang)*float64(r+1)), sy+int(math.Sin(ang)*float64(r+1)),
				sx+int(math.Cos(ang)*float64(r+8)), sy+int(math.Sin(ang)*float64(r+8)), 2, InkDark)
		}
		c.drawCloud(cx+4, cy+8, size*7/10, InkWhite, InkBlack)
	case providers.IconCloudy:
		c.drawCloud(cx, cy+4, size*4/5, InkTint, InkBlack)
	case providers.IconFog:
		c.drawCloud(cx, cy-6, size*3/4, InkTint, InkBlack)
		for i := 0; i < 3; i++ {
			ly := cy + size/4 + i*9
			c.HLine(cx-size/3+i*6, ly, size*2/3-i*10, 3, InkDark)
		}
	case providers.IconRain:
		c.drawCloud(cx, cy-8, size*3/4, InkTint, InkBlack)
		for i := -1; i <= 1; i++ {
			rx := cx + i*16
			c.DrawLine(rx, cy+16, rx-6, cy+30, 3, InkBlack)
		}
	case providers.IconStorm:
		c.drawCloud(cx, cy-10, size*3/4, InkDark, InkBlack)
		// Lightning bolt
		c.DrawLine(cx+4, cy+10, cx-6, cy+24, 4, InkBlack)
		c.DrawLine(cx-6, cy+24, cx+4, cy+24, 4, InkBlack)
		c.DrawLine(cx+4, cy+24, cx-4, cy+38, 4, InkBlack)
	case providers.IconSnow:
		c.drawCloud(cx, cy-8, size*3/4, InkWhite, InkBlack)
		for i := -1; i <= 1; i++ {
			c.FillCircle(cx+i*16, cy+22+(i&1)*5, 4, InkBlack)
		}
	default:
		c.drawCloud(cx, cy+4, size*3/4, InkWhite, InkBlack)
	}
}

func (c *Canvas) drawCloud(cx, cy, w int, fill, stroke uint8) {
	r1 := w / 4
	r2 := w / 3
	r3 := w / 5
	// Outer silhouette
	c.FillCircle(cx-w/4, cy+4, r1+3, stroke)
	c.FillCircle(cx, cy-4, r2+3, stroke)
	c.FillCircle(cx+w/4, cy+6, r3+3, stroke)
	c.FillRect(cx-w/4, cy+4, w/2, r1+3, stroke)
	// Inner fill
	c.FillCircle(cx-w/4, cy+4, r1, fill)
	c.FillCircle(cx, cy-4, r2, fill)
	c.FillCircle(cx+w/4, cy+6, r3, fill)
	c.FillRect(cx-w/4, cy+4, w/2, r1, fill)
}

func (c *Canvas) DrawBatteryIcon(x, y, pct int, charging bool) {
	w, h := 46, 22
	c.StrokeRoundedRect(x, y, w, h, 4, 2, InkBlack)
	c.FillRect(x+w, y+6, 4, 10, InkBlack)
	if pct >= 0 {
		fillW := (w - 8) * clampInt(pct, 0, 100) / 100
		if fillW > 0 {
			c.FillRect(x+4, y+4, fillW, h-8, InkBlack)
		}
	}
	if charging {
		// Small crisp lightning indicator inside/over battery
		c.DrawLine(x+w/2+2, y-2, x+w/2-4, y+h/2, 2, InkWhite)
		c.DrawLine(x+w/2-4, y+h/2, x+w/2+2, y+h/2, 2, InkWhite)
		c.DrawLine(x+w/2+2, y+h/2, x+w/2-2, y+h+1, 2, InkWhite)
	}
}

func (c *Canvas) DrawWiFiIcon(cx, bottomY int, connected bool) {
	col := InkBlack
	if !connected {
		col = InkMuted
	}
	c.FillCircle(cx, bottomY-3, 3, col)
	for _, r := range []int{9, 15, 21} {
		for deg := -135; deg <= -45; deg += 4 {
			rad := float64(deg) * math.Pi / 180.0
			px := cx + int(math.Round(math.Cos(rad)*float64(r)))
			py := bottomY - 3 + int(math.Round(math.Sin(rad)*float64(r)))
			c.FillCircle(px, py, 1, col)
		}
	}
	if !connected {
		c.DrawLine(cx-12, bottomY-20, cx+12, bottomY, 2, InkBlack)
	}
}

// DrawCoverImage aspect-fills an arbitrary image into the canvas with optional 16-level Floyd-Steinberg dithering.
func (c *Canvas) DrawCoverImage(src image.Image, dither bool) {
	dstW, dstH := c.Width(), c.Height()
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if srcW <= 0 || srcH <= 0 {
		return
	}

	// Center-crop to target aspect ratio
	dstRatio := float64(dstW) / float64(dstH)
	srcRatio := float64(srcW) / float64(srcH)
	crop := sb
	if srcRatio > dstRatio {
		newW := int(math.Round(float64(srcH) * dstRatio))
		off := (srcW - newW) / 2
		crop = image.Rect(sb.Min.X+off, sb.Min.Y, sb.Min.X+off+newW, sb.Max.Y)
	} else {
		newH := int(math.Round(float64(srcW) / dstRatio))
		off := (srcH - newH) / 2
		crop = image.Rect(sb.Min.X, sb.Min.Y+off, sb.Max.X, sb.Min.Y+off+newH)
	}

	scaled := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, crop, draw.Over, nil)

	buf := make([]float64, dstW*dstH)
	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			off := scaled.PixOffset(x, y)
			r := float64(scaled.Pix[off])
			g := float64(scaled.Pix[off+1])
			b := float64(scaled.Pix[off+2])
			// Perceptual luma + subtle e-ink S-curve contrast boost
			luma := 0.299*r + 0.587*g + 0.114*b
			buf[y*dstW+x] = luma
		}
	}

	if dither {
		// 16-level (4-bit) Floyd-Steinberg dithering tailored for 300 PPI Carta displays
		for y := 0; y < dstH; y++ {
			for x := 0; x < dstW; x++ {
				idx := y*dstW + x
				oldVal := clampFloat(buf[idx], 0, 255)
				newVal := math.Round(oldVal/17.0) * 17.0
				errVal := oldVal - newVal
				c.Img.Pix[y*c.Img.Stride+x] = uint8(clampFloat(newVal, 0, 255))

				if x+1 < dstW {
					buf[idx+1] += errVal * 7.0 / 16.0
				}
				if y+1 < dstH {
					if x > 0 {
						buf[idx+dstW-1] += errVal * 3.0 / 16.0
					}
					buf[idx+dstW] += errVal * 5.0 / 16.0
					if x+1 < dstW {
						buf[idx+dstW+1] += errVal * 1.0 / 16.0
					}
				}
			}
		}
		return
	}

	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			v := math.Round(clampFloat(buf[y*dstW+x], 0, 255)/17.0) * 17.0
			c.Img.Pix[y*c.Img.Stride+x] = uint8(clampFloat(v, 0, 255))
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DrawQRCode renders a razor-sharp monochrome QR code directly onto the e-ink canvas.
func (c *Canvas) DrawQRCode(x, y, size int, content string) {
	if content == "" || size <= 0 {
		return
	}
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return
	}
	qr.DisableBorder = false
	bm := qr.Bitmap()
	n := len(bm)
	if n == 0 {
		return
	}
	c.FillRect(x, y, size, size, InkWhite)
	cell := size / n
	if cell < 1 {
		cell = 1
	}
	drawSize := cell * n
	ox := x + (size-drawSize)/2
	oy := y + (size-drawSize)/2
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			if bm[row][col] {
				c.FillRect(ox+col*cell, oy+row*cell, cell, cell, InkBlack)
			}
		}
	}
	c.StrokeRect(x, y, size, size, 2, InkBlack)
	// Preserve QR code polarity in Global Dark Mode so phone cameras/WeChat scan reliably
	c.NoInvertRects = append(c.NoInvertRects, image.Rect(x-6, y-6, x+size+6, y+size+6))
}

// HitRect returns the bounding rectangle of the latest registered hit region matching id.
func (c *Canvas) HitRect(id string) (image.Rectangle, bool) {
	for i := len(c.Hits) - 1; i >= 0; i-- {
		if c.Hits[i].ID == id {
			return c.Hits[i].Rect, true
		}
	}
	return image.Rectangle{}, false
}

// DimRect applies a subtle 300 PPI e-ink checkerboard dim scrim behind drawers and overlays.
func (c *Canvas) DimRect(x, y, w, h int) {
	x0 := clampInt(x, 0, c.Width())
	y0 := clampInt(y, 0, c.Height())
	x1 := clampInt(x+w, 0, c.Width())
	y1 := clampInt(y+h, 0, c.Height())
	for py := y0; py < y1; py++ {
		off := py * c.Img.Stride
		for px := x0; px < x1; px++ {
			if (px+py)&1 == 0 {
				v := int(c.Img.Pix[off+px])
				c.Img.Pix[off+px] = uint8(v * 5 / 10)
			}
		}
	}
}

// ApplyDarkMode cleanly inverts the entire monochrome e-ink framebuffer into night mode
// (white text on deep black background) while keeping registered QR codes black-on-white.
func (c *Canvas) ApplyDarkMode() {
	w, h := c.Width(), c.Height()
	keep := c.NoInvertRects
	for py := 0; py < h; py++ {
		off := py * c.Img.Stride
		for px := 0; px < w; px++ {
			skip := false
			for _, r := range keep {
				if px >= r.Min.X && px < r.Max.X && py >= r.Min.Y && py < r.Max.Y {
					skip = true
					break
				}
			}
			if !skip {
				c.Img.Pix[off+px] = 255 - c.Img.Pix[off+px]
			}
		}
	}
	// Draw a crisp white quiet border around preserved QR codes on dark background
	for _, r := range keep {
		c.StrokeRect(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 4, InkWhite)
	}
}

// DrawImageRect aspect-fills an image into (x, y, w, h) with 16-level Floyd-Steinberg dithering.
func (c *Canvas) DrawImageRect(x, y, w, h int, src image.Image) {
	if src == nil || w <= 0 || h <= 0 {
		return
	}
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if srcW <= 0 || srcH <= 0 {
		return
	}
	dstRatio := float64(w) / float64(h)
	srcRatio := float64(srcW) / float64(srcH)
	crop := sb
	if srcRatio > dstRatio {
		newW := int(math.Round(float64(srcH) * dstRatio))
		off := (srcW - newW) / 2
		crop = image.Rect(sb.Min.X+off, sb.Min.Y, sb.Min.X+off+newW, sb.Max.Y)
	} else {
		newH := int(math.Round(float64(srcW) / dstRatio))
		off := (srcH - newH) / 2
		crop = image.Rect(sb.Min.X, sb.Min.Y+off, sb.Max.X, sb.Min.Y+off+newH)
	}
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, crop, draw.Over, nil)

	buf := make([]float64, w*h)
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			off := scaled.PixOffset(px, py)
			buf[py*w+px] = 0.299*float64(scaled.Pix[off]) + 0.587*float64(scaled.Pix[off+1]) + 0.114*float64(scaled.Pix[off+2])
		}
	}
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			idx := py*w + px
			oldVal := clampFloat(buf[idx], 0, 255)
			newVal := math.Round(oldVal/17.0) * 17.0
			errVal := oldVal - newVal
			c.SetPx(x+px, y+py, uint8(clampFloat(newVal, 0, 255)))
			if px+1 < w {
				buf[idx+1] += errVal * 7.0 / 16.0
			}
			if py+1 < h {
				if px > 0 {
					buf[idx+w-1] += errVal * 3.0 / 16.0
				}
				buf[idx+w] += errVal * 5.0 / 16.0
				if px+1 < w {
					buf[idx+w+1] += errVal * 1.0 / 16.0
				}
			}
		}
	}
}

// DrawBookCoverThumb renders a dithered WeRead cover image if cached on disk,
// or an editorial publisher-grade typographic jacket fallback for demo/local books.
func (c *Canvas) DrawBookCoverThumb(x, y, w, h int, imgPath, title, author, format string) {
	// Subtle paper-stack shadow
	c.FillRoundedRect(x+6, y+6, w, h, 8, InkRule)
	c.FillRoundedRect(x, y, w, h, 8, InkWhite)

	if imgPath != "" {
		if f, err := os.Open(imgPath); err == nil {
			img, _, decErr := image.Decode(f)
			_ = f.Close()
			if decErr == nil && img != nil {
				c.DrawImageRect(x+2, y+2, w-4, h-4, img)
				c.StrokeRect(x, y, w, h, 2, InkBlack)
				return
			}
		}
	}

	// Editorial monochrome book jacket fallback
	c.FillRect(x, y, w, h, InkTint)
	c.FillRect(x, y, 16, h, InkDark) // book spine
	c.VLine(x+22, y+8, h-16, 1, InkRule)
	c.StrokeRect(x, y, w, h, 2, InkBlack)

	// Top editorial band
	tag := "微信读书"
	if format == "local" {
		tag = "本地电子书"
	} else if format == "demo" {
		tag = "精选样章"
	}
	c.FillRect(x+32, y+22, w-52, 28, InkBlack)
	c.DrawTextBoxCentered(x+32, y+22, w-52, 28, tag, FontBold, 17, InkWhite)

	// Wrapped bold title inside jacket
	tx, ty, maxW := x+34, y+70, w-56
	runes := []rune(title)
	lineCount := 0
	for len(runes) > 0 && lineCount < 4 {
		cut := len(runes)
		for cut > 1 && c.Fonts.MeasureString(FontBold, 25, string(runes[:cut])) > maxW {
			cut--
		}
		c.DrawText(tx, ty+lineCount*34, string(runes[:cut]), FontBold, 25, InkBlack)
		runes = runes[cut:]
		lineCount++
	}

	c.HLine(x+34, y+h-62, w-56, 2, InkBlack)
	c.DrawTextTrunc(x+34, y+h-46, w-56, author, FontRegular, 19, InkDark)
}
