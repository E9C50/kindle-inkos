package ui

import (
	"fmt"
	"os"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type FontStyle int

const (
	FontRegular FontStyle = iota
	FontBold
	FontMono
)

type fontKey struct {
	style FontStyle
	size  int
}

type FontBook struct {
	mu      sync.Mutex
	regular *opentype.Font
	bold    *opentype.Font
	mono    *opentype.Font
	cache   map[fontKey]font.Face
	Loaded  map[string]string
}

func NewFontBook(regularPaths, boldPaths, monoPaths []string) *FontBook {
	fb := &FontBook{
		cache:  make(map[fontKey]font.Face),
		Loaded: make(map[string]string),
	}
	parsed := make(map[string]*opentype.Font)
	fb.regular, fb.Loaded["regular"] = loadFirstFont(regularPaths, parsed)
	fb.bold, fb.Loaded["bold"] = loadFirstFont(boldPaths, parsed)
	fb.mono, fb.Loaded["mono"] = loadFirstFont(monoPaths, parsed)

	if fb.bold == nil {
		fb.bold = fb.regular
	}
	if fb.mono == nil {
		fb.mono = fb.regular
	}
	return fb
}

func loadFirstFont(paths []string, parsed map[string]*opentype.Font) (*opentype.Font, string) {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if f, ok := parsed[p]; ok {
			return f, p
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if f, err := opentype.Parse(data); err == nil {
			parsed[p] = f
			return f, p
		}
		// Handle TTC font collections cleanly
		if col, err := opentype.ParseCollection(data); err == nil && col.NumFonts() > 0 {
			if f, err := col.Font(0); err == nil {
				parsed[p] = f
				return f, p
			}
		}
	}
	return nil, "fallback(basic7x13)"
}

func (fb *FontBook) rawFont(style FontStyle) *opentype.Font {
	switch style {
	case FontBold:
		return fb.bold
	case FontMono:
		return fb.mono
	default:
		return fb.regular
	}
}

func (fb *FontBook) hasGlyph(style FontStyle, r rune) bool {
	otf := fb.rawFont(style)
	if otf == nil {
		return false
	}
	var buf sfnt.Buffer
	idx, err := otf.GlyphIndex(&buf, r)
	return err == nil && idx != 0
}

func (fb *FontBook) Face(style FontStyle, sizePx int) font.Face {
	fb.mu.Lock()
	defer fb.mu.Unlock()

	key := fontKey{style: style, size: sizePx}
	if f, ok := fb.cache[key]; ok {
		return f
	}

	otf := fb.rawFont(style)
	if otf == nil {
		return basicfont.Face7x13
	}

	face, err := opentype.NewFace(otf, &opentype.FaceOptions{
		Size:    float64(sizePx),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return basicfont.Face7x13
	}
	fb.cache[key] = face
	return face
}

type textRun struct {
	style FontStyle
	text  string
}

// SplitRuns partitions mixed Latin/CJK strings into contiguous runs with automatic fallback
// to FontRegular whenever a rune (e.g. Chinese glyphs in FontMono) is missing from the primary font.
func (fb *FontBook) SplitRuns(style FontStyle, text string) []textRun {
	if style == FontRegular || fb.regular == nil || text == "" {
		return []textRun{{style: style, text: text}}
	}
	var runs []textRun
	var cur []rune
	curStyle := style
	hasCur := false

	for _, r := range text {
		chosen := style
		if !fb.hasGlyph(style, r) && fb.hasGlyph(FontRegular, r) {
			chosen = FontRegular
		}
		if !hasCur {
			curStyle = chosen
			hasCur = true
		} else if chosen != curStyle {
			runs = append(runs, textRun{style: curStyle, text: string(cur)})
			cur = cur[:0]
			curStyle = chosen
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		runs = append(runs, textRun{style: curStyle, text: string(cur)})
	}
	return runs
}

func (fb *FontBook) MeasureString(style FontStyle, sizePx int, text string) int {
	var total fixed.Int26_6
	for _, run := range fb.SplitRuns(style, text) {
		face := fb.Face(run.style, sizePx)
		total += font.MeasureString(face, run.text)
	}
	return total.Round()
}

// MeasureText implements reader.Measurer without coupling internal/reader to internal/ui.
func (fb *FontBook) MeasureText(bold bool, sizePx int, text string) int {
	style := FontRegular
	if bold {
		style = FontBold
	}
	return fb.MeasureString(style, sizePx, text)
}

func (fb *FontBook) Truncate(style FontStyle, sizePx int, text string, maxWidth int) string {
	if maxWidth <= 0 || fb.MeasureString(style, sizePx, text) <= maxWidth {
		return text
	}
	runes := []rune(text)
	ellipsis := "…"
	ew := fb.MeasureString(style, sizePx, ellipsis)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		if fb.MeasureString(style, sizePx, string(runes))+ew <= maxWidth {
			return string(runes) + ellipsis
		}
	}
	return ""
}

func (fb *FontBook) Summary() string {
	return fmt.Sprintf("reg=%s bold=%s mono=%s", fb.Loaded["regular"], fb.Loaded["bold"], fb.Loaded["mono"])
}
