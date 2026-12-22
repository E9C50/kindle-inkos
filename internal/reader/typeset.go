package reader

import (
	"math"
	"strings"
	"unicode"

	"kindle-inkos/internal/weread"
)

// Measurer measures string width in pixels without creating a circular dependency on internal/ui.
type Measurer interface {
	MeasureText(bold bool, sizePx int, text string) int
}

// StyleConfig holds Kindle-official style typography preferences for 300 PPI e-ink reading.
type StyleConfig struct {
	FontSize         int     `json:"font_size"`          // 30, 34, 38, 42, 46
	LineSpacing      float64 `json:"line_spacing"`       // 1.45, 1.65, 1.90
	MarginX          int     `json:"margin_x"`           // 44, 64, 92
	FullRefreshPages int     `json:"full_refresh_pages"` // 6, 12, 0 (off)
	InkWeight        int     `json:"ink_weight"`         // 1=标准, 2=浓墨(推荐默认), 3=特粗
	DarkMode         bool    `json:"dark_mode"`
}

func DefaultStyle() StyleConfig {
	return StyleConfig{
		FontSize:         38,
		LineSpacing:      1.65,
		MarginX:          64,
		FullRefreshPages: 6,
		InkWeight:        2,
		DarkMode:         false,
	}
}

func (s *StyleConfig) Normalize() {
	if s.FontSize < 24 || s.FontSize > 54 {
		s.FontSize = 38
	}
	if s.LineSpacing < 1.2 || s.LineSpacing > 2.4 {
		s.LineSpacing = 1.65
	}
	if s.MarginX < 24 || s.MarginX > 140 {
		s.MarginX = 64
	}
	if s.FullRefreshPages < 0 || s.FullRefreshPages > 30 {
		s.FullRefreshPages = 6
	}
	if s.InkWeight < 1 || s.InkWeight > 3 {
		s.InkWeight = 2
	}
}

type RenderedLine struct {
	Text       string
	Y          int
	SizePx     int
	Bold       bool
	IndentPx   int
	CharOffset int
	IsRule     bool // subtle decorative divider under chapter heading
}

type Page struct {
	Lines       []RenderedLine
	StartOffset int
	EndOffset   int
	Summary     string
}

// LayoutRect defines the vertical & horizontal text area on the 1072x1448 e-ink canvas.
type LayoutRect struct {
	Width  int
	Top    int
	Bottom int
}

func DefaultLayout(canvasW, canvasH int) LayoutRect {
	return LayoutRect{
		Width:  canvasW,
		Top:    112,
		Bottom: canvasH - 86,
	}
}

// TypesetChapter lays out a chapter's paragraphs into crisp 300 PPI pages with
// exact glyph measurement, 2-em CJK paragraph indentation, English word wrapping,
// and Chinese kinsoku (禁则) punctuation rules.
func TypesetChapter(m Measurer, rect LayoutRect, chTitle string, paras []weread.Paragraph, style StyleConfig) []Page {
	style.Normalize()
	if rect.Width <= 0 {
		rect.Width = 1072
	}
	if rect.Bottom <= rect.Top+100 {
		rect.Top = 96
		rect.Bottom = 1362
	}

	contentW := rect.Width - style.MarginX*2
	if contentW < 240 {
		contentW = 240
	}

	lineHeight := int(math.Round(float64(style.FontSize) * style.LineSpacing))
	if lineHeight < style.FontSize+10 {
		lineHeight = style.FontSize + 10
	}
	paraGap := int(math.Round(float64(style.FontSize) * 0.45))
	headSize := style.FontSize + 8
	headLineH := int(math.Round(float64(headSize) * 1.45))
	indentPx := style.FontSize * 2

	// If chapter title is non-empty and not already repeated as first heading, prepend it cleanly.
	workParas := make([]weread.Paragraph, 0, len(paras)+1)
	trimTitle := strings.TrimSpace(chTitle)
	if trimTitle != "" {
		hasSameHead := len(paras) > 0 && paras[0].IsHeading && strings.TrimSpace(paras[0].Text) == trimTitle
		if !hasSameHead {
			workParas = append(workParas, weread.Paragraph{Text: trimTitle, IsHeading: true})
		}
	}
	workParas = append(workParas, paras...)
	if len(workParas) == 0 {
		workParas = []weread.Paragraph{{Text: "（本章暂无内容）"}}
	}

	var pages []Page
	var cur Page
	y := rect.Top
	charOffset := 0

	flushPage := func() {
		if len(cur.Lines) == 0 {
			return
		}
		cur.StartOffset = cur.Lines[0].CharOffset
		cur.EndOffset = charOffset
		cur.Summary = buildPageSummary(cur.Lines)
		pages = append(pages, cur)
		cur = Page{}
		y = rect.Top
	}

	for pIdx, p := range workParas {
		txt := strings.TrimSpace(p.Text)
		if txt == "" {
			continue
		}

		if p.IsHeading {
			// Give headings breathing room if mid-page; avoid orphan headings at page bottom
			if len(cur.Lines) > 0 {
				if y+headLineH+lineHeight*2 > rect.Bottom {
					flushPage()
				} else {
					y += paraGap + 12
				}
			}
			wrapped := wrapLines(m, true, headSize, txt, contentW, 0)
			for _, wl := range wrapped {
				if y+headLineH > rect.Bottom && len(cur.Lines) > 0 {
					flushPage()
				}
				cur.Lines = append(cur.Lines, RenderedLine{
					Text:       wl.text,
					Y:          y,
					SizePx:     headSize,
					Bold:       true,
					CharOffset: charOffset,
				})
				charOffset += wl.runeLen
				y += headLineH
			}
			// Subtle editorial rule beneath the primary chapter heading
			if pIdx == 0 && y+28 < rect.Bottom {
				cur.Lines = append(cur.Lines, RenderedLine{
					Y:          y + 8,
					IsRule:     true,
					CharOffset: charOffset,
				})
				y += 30
			} else {
				y += paraGap
			}
			continue
		}

		// Normal paragraph with 2-em CJK first-line indent (skip indent for pure ASCII short lines? keep consistent for books)
		firstIndent := indentPx
		if isPureASCII(txt) {
			firstIndent = style.FontSize
		}
		wrapped := wrapLines(m, false, style.FontSize, txt, contentW, firstIndent)
		for i, wl := range wrapped {
			if y+lineHeight > rect.Bottom && len(cur.Lines) > 0 {
				flushPage()
			}
			ind := 0
			if i == 0 {
				ind = firstIndent
			}
			cur.Lines = append(cur.Lines, RenderedLine{
				Text:       wl.text,
				Y:          y,
				SizePx:     style.FontSize,
				Bold:       false,
				IndentPx:   ind,
				CharOffset: charOffset,
			})
			charOffset += wl.runeLen
			y += lineHeight
		}
		y += paraGap
	}

	flushPage()
	if len(pages) == 0 {
		pages = []Page{{Lines: []RenderedLine{{Text: "（空章节）", Y: rect.Top, SizePx: style.FontSize}}}}
	}
	return pages
}

type wrappedLine struct {
	text    string
	runeLen int
}

func wrapLines(m Measurer, bold bool, sizePx int, text string, maxW int, firstLineIndent int) []wrappedLine {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	var out []wrappedLine
	pos := 0
	lineIdx := 0

	for pos < len(runes) {
		availW := maxW
		if lineIdx == 0 {
			availW -= firstLineIndent
		}
		if availW < sizePx*2 {
			availW = sizePx * 2
		}

		// Estimate upper bound quickly then measure precisely via binary search / step
		end := findLineEnd(m, bold, sizePx, runes, pos, availW)
		if end <= pos {
			end = pos + 1
		}

		// If not at end of paragraph, apply English word boundary & CJK kinsoku rules
		if end < len(runes) {
			// 1. Avoid splitting inside an ASCII word
			if isWordRune(runes[end-1]) && isWordRune(runes[end]) {
				bt := end - 1
				minBT := pos + (end-pos)/2
				for bt > minBT && isWordRune(runes[bt-1]) {
					bt--
				}
				if bt > minBT && runes[bt-1] == ' ' {
					end = bt
				}
			}

			// 2. Kinsoku: avoid forbidden line-start punctuation at runes[end]
			if end < len(runes) && isNoLineStart(runes[end]) {
				// Prefer pulling 1 char back so punctuation stays attached to its preceding char,
				// OR push punctuation onto current line if it barely fits (within +0.6em overflow).
				candPlus := string(runes[pos : end+1])
				if m.MeasureText(bold, sizePx, candPlus) <= availW+sizePx/2 {
					end++
				} else if end-1 > pos && !isNoLineEnd(runes[end-2]) {
					end--
				}
			}

			// 3. Kinsoku: avoid forbidden line-end opening brackets/quotes at runes[end-1]
			if end-1 > pos && isNoLineEnd(runes[end-1]) {
				end--
			}
		}

		seg := strings.TrimRight(string(runes[pos:end]), " ")
		consumed := end - pos
		out = append(out, wrappedLine{text: seg, runeLen: consumed})

		pos = end
		// Trim leading ASCII spaces on wrapped continuation lines
		for pos < len(runes) && runes[pos] == ' ' {
			pos++
		}
		lineIdx++
	}
	return out
}

func findLineEnd(m Measurer, bold bool, sizePx int, runes []rune, start, maxW int) int {
	n := len(runes)
	if start >= n {
		return n
	}
	// Quick full check
	if m.MeasureText(bold, sizePx, string(runes[start:])) <= maxW {
		return n
	}
	// Binary search the longest fitting prefix in [start+1, n]
	lo := start + 1
	hi := n
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if m.MeasureText(bold, sizePx, string(runes[start:mid])) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func isNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', '；', '：', '》', '」', '』', '）', '】', '”', '’', '…', '—', '·',
		',', '.', '!', '?', ';', ':', ')', ']', '}':
		return true
	}
	return false
}

func isNoLineEnd(r rune) bool {
	switch r {
	case '《', '「', '『', '（', '【', '“', '‘', '(', '[':
		return true
	}
	return false
}

func isWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '\''
}

func isPureASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func buildPageSummary(lines []RenderedLine) string {
	var b strings.Builder
	count := 0
	for _, l := range lines {
		if l.IsRule || l.Text == "" {
			continue
		}
		for _, r := range l.Text {
			b.WriteRune(r)
			count++
			if count >= 28 {
				return b.String()
			}
		}
	}
	return b.String()
}
