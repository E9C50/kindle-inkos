package weread

import (
	"html"
	"regexp"
	"strings"
)

type Paragraph struct {
	Text      string `json:"text"`
	IsHeading bool   `json:"is_heading,omitempty"`
}

var (
	reStyleScript = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>`)
	reHeading     = regexp.MustCompile(`(?is)<h[1-6][^>]*>(.*?)</h[1-6]>`)
	reBlockEnd    = regexp.MustCompile(`(?i)</?(p|div|li|blockquote|section|article|tr|br|hr)[^>]*>`)
	reAnyTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`[ \t\f\r]+`)
)

// ExtractParagraphs converts WeRead XHTML or plain text into clean structured paragraphs
// tailored for native 300 PPI e-ink Chinese/English typesetting.
func ExtractParagraphs(raw string, isPlainText bool) []Paragraph {
	if isPlainText {
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
		raw = strings.ReplaceAll(raw, "\r", "\n")
		var out []Paragraph
		for _, line := range strings.Split(raw, "\n") {
			t := strings.TrimSpace(line)
			if t == "" {
				continue
			}
			out = append(out, Paragraph{Text: t})
		}
		return out
	}

	cleaned := reStyleScript.ReplaceAllString(raw, "\n")
	// Mark headings with a sentinel so they render bold & distinct
	cleaned = reHeading.ReplaceAllStringFunc(cleaned, func(match string) string {
		inner := reAnyTag.ReplaceAllString(match, "")
		inner = strings.TrimSpace(html.UnescapeString(inner))
		if inner == "" {
			return "\n"
		}
		return "\n@@HEADING@@" + inner + "\n"
	})
	cleaned = reBlockEnd.ReplaceAllString(cleaned, "\n")
	cleaned = reAnyTag.ReplaceAllString(cleaned, "")
	cleaned = html.UnescapeString(cleaned)
	cleaned = strings.ReplaceAll(cleaned, "\u00a0", " ")

	var out []Paragraph
	for _, line := range strings.Split(cleaned, "\n") {
		line = reMultiSpace.ReplaceAllString(line, " ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@@HEADING@@") {
			t := strings.TrimSpace(strings.TrimPrefix(line, "@@HEADING@@"))
			if t != "" {
				out = append(out, Paragraph{Text: t, IsHeading: true})
			}
			continue
		}
		out = append(out, Paragraph{Text: line})
	}
	return out
}
