package metadata

import (
	"html"
	"regexp"
	"strings"
)

// Summaries from all providers have the same shape: plain text, paragraphs separated by one blank
// line, no markup, no trailing spaces. PlainText produces it.

var (
	reComment  = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHidden   = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)\s*>`)
	reBreakTag = regexp.MustCompile(`(?i)<\s*(?:br|/?p|/?div|/?h[1-6]|/?ul|/?ol|/?blockquote|/?table|/?tr|hr)\b[^>]*>`)
	reItemTag  = regexp.MustCompile(`(?i)<\s*li\b[^>]*>`)
	reAnyTag   = regexp.MustCompile(`(?s)</?[a-zA-Z][^>]*>`)
	reBlanks   = regexp.MustCompile(`[ \t\f\v\x{a0}]+`)
	reNewlines = regexp.MustCompile(`\n[ \n]*\n`)
)

// PlainText converts a summary with HTML (<p>, <br>, <i>, entities ...) to plain text with
// paragraphs: block tags and <br> become paragraph breaks, other tags vanish, entities are decoded and
// white space is collapsed. List items become lines starting with "- ". Text without markup is only
// tidied.
func PlainText(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if strings.ContainsAny(s, "<&") {
		s = reComment.ReplaceAllString(s, "")
		s = reHidden.ReplaceAllString(s, "")
		s = reItemTag.ReplaceAllString(s, "\n\x00")
		s = reBreakTag.ReplaceAllString(s, "\n\n")
		s = reAnyTag.ReplaceAllString(s, "")
		s = html.UnescapeString(s)
	}
	// Inside a paragraph a single line break is just white space; a blank line separates paragraphs.
	var out []string
	for _, block := range reNewlines.Split(s, -1) {
		parts := strings.Split(block, "\x00")
		if p := tidy(parts[0]); p != "" {
			out = append(out, p)
		}
		var items []string
		for _, it := range parts[1:] {
			if it = tidy(it); it != "" {
				items = append(items, "- "+it)
			}
		}
		if len(items) > 0 {
			out = append(out, strings.Join(items, "\n"))
		}
	}
	return strings.Join(out, "\n\n")
}

func tidy(s string) string {
	return strings.TrimSpace(reBlanks.ReplaceAllString(strings.ReplaceAll(s, "\n", " "), " "))
}

// Excerpt shortens a summary for search results at a word boundary.
func Excerpt(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexByte(cut, ' '); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-") + "…"
}
