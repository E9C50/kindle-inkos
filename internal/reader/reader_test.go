package reader

import (
	"strings"
	"testing"
	"unicode"

	"kindle-inkos/internal/weread"
)

// fixedMeasurer simulates a deterministic proportional CJK/ASCII font for unit tests.
type fixedMeasurer struct{}

func (fixedMeasurer) MeasureText(bold bool, sizePx int, text string) int {
	w := 0
	for _, r := range text {
		if r <= unicode.MaxASCII {
			w += sizePx * 55 / 100
		} else {
			w += sizePx
		}
	}
	return w
}

func TestTypesetChapterKinsokuAndPagination(t *testing.T) {
	m := fixedMeasurer{}
	paras := []weread.Paragraph{
		{Text: "第一章 墨水屏排版测试", IsHeading: true},
		{Text: "在电子纸设备上阅读长文，最重要的是清晰的黑白对比度、舒适的行间距，以及符合中文出版规范的避头尾标点禁则处理。我们希望每一页都如同纸质书般自然优雅。"},
		{Text: strings.Repeat("这是用于验证自动分页与字号重排的长段落文本，包含英文单词 KindleInkOS 和中文标点。", 30)},
	}

	style34 := DefaultStyle()
	pages34 := TypesetChapter(m, DefaultLayout(1072, 1448), "第一章 墨水屏排版测试", paras, style34)
	if len(pages34) < 2 {
		t.Fatalf("expected multiple pages at 34px, got %d", len(pages34))
	}

	// Verify CJK kinsoku: no body line starts with forbidden punctuation
	for pi, pg := range pages34 {
		for li, line := range pg.Lines {
			if line.IsRule || line.Text == "" {
				continue
			}
			first := []rune(line.Text)[0]
			if isNoLineStart(first) {
				t.Fatalf("kinsoku violation on page %d line %d: starts with %q (%q)", pi, li, string(first), line.Text)
			}
		}
	}

	// Larger font must reflow into more (or equal) pages
	style42 := style34
	style42.FontSize = 42
	pages42 := TypesetChapter(m, DefaultLayout(1072, 1448), "第一章 墨水屏排版测试", paras, style42)
	if len(pages42) <= len(pages34) {
		t.Fatalf("expected larger font (42px) to produce more pages than 34px: got %d vs %d", len(pages42), len(pages34))
	}
}
