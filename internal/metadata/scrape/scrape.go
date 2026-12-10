// Package scrape has the helpers of the metadata providers that read web pages (Goodreads, Amazon,
// Kobo) instead of an API: a browser User-Agent, a small tree-search API on top of
// golang.org/x/net/html, text and date helpers, and the error for pages that are not what we
// expected (captcha, consent walls, a changed layout).
//
// There is no CSS selector engine: providers combine predicates (ID, Class, Attr, Tag ...) with
// Find and FindAll, so the structure of a page stays readable in code.
package scrape

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// BrowserUserAgent is sent by web page providers only (the sites serve nothing but a bot check to
// an unknown client). API providers keep the Tsundoku User-Agent.
const BrowserUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// PageHeader returns the request headers of a page request.
func PageHeader(acceptLanguage string) map[string][]string {
	return map[string][]string{
		"Accept":          {"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"},
		"Accept-Language": {acceptLanguage},
	}
}

// BlockedError is an answer that is not the page we asked for: a captcha, a consent or sign-in wall,
// or a page without the markers we parse (the site changed). It is temporary and unwraps to a
// metadata.RateLimitedError, so the job is queued again after Pause and the provider is left alone
// that long instead of being asked again by every job.
type BlockedError struct {
	Site   string
	Reason string
	Pause  time.Duration
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("%s: %s; the provider is paused for %s and will be tried again later", e.Site, e.Reason, e.Pause.Round(time.Minute))
}

// Unwrap makes the job runner and the client treat it like a long Retry-After.
func (e *BlockedError) Unwrap() error {
	return &metadata.RateLimitedError{URL: e.Site, RetryAfter: e.Pause}
}

// Blocked returns a BlockedError.
func Blocked(site, reason string, pause time.Duration) error {
	return &BlockedError{Site: site, Reason: reason, Pause: pause}
}

// Parse parses an HTML document.
func Parse(b []byte) (*html.Node, error) { return html.Parse(bytes.NewReader(b)) }

// Pred is a condition on a node.
type Pred func(*html.Node) bool

// Find returns the first element (in document order, below n) that satisfies all predicates.
func Find(n *html.Node, preds ...Pred) *html.Node {
	if n == nil {
		return nil
	}
	var found *html.Node
	walk(n, func(c *html.Node) bool {
		if c != n && c.Type == html.ElementNode && all(c, preds) {
			found = c
			return false
		}
		return true
	})
	return found
}

// FindAll returns all elements below n that satisfy all predicates. Matches inside a match are
// included.
func FindAll(n *html.Node, preds ...Pred) []*html.Node {
	if n == nil {
		return nil
	}
	var out []*html.Node
	walk(n, func(c *html.Node) bool {
		if c != n && c.Type == html.ElementNode && all(c, preds) {
			out = append(out, c)
		}
		return true
	})
	return out
}

func all(n *html.Node, preds []Pred) bool {
	for _, p := range preds {
		if !p(n) {
			return false
		}
	}
	return true
}

func walk(n *html.Node, fn func(*html.Node) bool) bool {
	if !fn(n) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !walk(c, fn) {
			return false
		}
	}
	return true
}

// Tag matches an element name.
func Tag(name string) Pred { return func(n *html.Node) bool { return n.Data == name } }

// ID matches the id attribute.
func ID(id string) Pred { return AttrIs("id", id) }

// Class matches an element that has the class (all of them if several, separated by spaces).
func Class(classes string) Pred {
	want := strings.Fields(classes)
	return func(n *html.Node) bool {
		have := strings.Fields(Attr(n, "class"))
		for _, w := range want {
			found := false
			for _, h := range have {
				if h == w {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
}

// AttrIs matches an attribute value exactly.
func AttrIs(key, val string) Pred { return func(n *html.Node) bool { return Attr(n, key) == val } }

// AttrHas matches an element that has the attribute, whatever its value.
func AttrHas(key string) Pred {
	return func(n *html.Node) bool {
		for _, a := range n.Attr {
			if a.Key == key {
				return true
			}
		}
		return false
	}
}

// AttrContains matches an attribute value that contains the string (like [href*="/dp/"]).
func AttrContains(key, sub string) Pred {
	return func(n *html.Node) bool { return strings.Contains(Attr(n, key), sub) }
}

// AttrPrefix matches an attribute value that starts with the string (like [data-testid^="x-"]).
func AttrPrefix(key, prefix string) Pred {
	return func(n *html.Node) bool { return strings.HasPrefix(Attr(n, key), prefix) }
}

// TestID matches data-testid.
func TestID(id string) Pred { return AttrIs("data-testid", id) }

// Attr returns an attribute value, "" if missing.
func Attr(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// Within reports whether n is below an element that satisfies the predicate.
func Within(n *html.Node, p Pred) bool {
	for a := n.Parent; a != nil; a = a.Parent {
		if a.Type == html.ElementNode && p(a) {
			return true
		}
	}
	return false
}

var reSpace = regexp.MustCompile(`[\s\x{a0}\x{200e}\x{200f}\x{202a}-\x{202e}]+`)

// Clean collapses white space and removes the invisible direction marks Amazon puts around labels.
func Clean(s string) string { return strings.TrimSpace(reSpace.ReplaceAllString(s, " ")) }

// Text returns the text below n with white space collapsed. Block elements and <br> separate words;
// inline elements do not add a space, so "<b>a</b>b" is "ab". Use TextParts for text that is split
// into cells.
func Text(n *html.Node) string {
	if n == nil {
		return ""
	}
	var sb strings.Builder
	var rec func(*html.Node)
	rec = func(c *html.Node) {
		switch c.Type {
		case html.TextNode:
			sb.WriteString(c.Data)
		case html.ElementNode:
			if c.Data == "script" || c.Data == "style" {
				return
			}
			blk := isBlock(c.Data)
			if blk {
				sb.WriteByte(' ')
			}
			for k := c.FirstChild; k != nil; k = k.NextSibling {
				rec(k)
			}
			if blk {
				sb.WriteByte(' ')
			}
			return
		}
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			rec(k)
		}
	}
	rec(n)
	return Clean(sb.String())
}

func isBlock(tag string) bool {
	switch tag {
	case "div", "p", "br", "li", "ul", "ol", "dd", "dt", "dl", "tr", "td", "th", "table", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article":
		return true
	}
	return false
}

// TextParts returns the cleaned text of every non-empty text node below n, in order.
func TextParts(n *html.Node) []string {
	if n == nil {
		return nil
	}
	var out []string
	walk(n, func(c *html.Node) bool {
		if c.Type == html.ElementNode && (c.Data == "script" || c.Data == "style") {
			return false
		}
		if c.Type == html.TextNode {
			if t := Clean(c.Data); t != "" {
				out = append(out, t)
			}
		}
		return true
	})
	return out
}

// InnerHTML renders the children of n.
func InnerHTML(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b bytes.Buffer
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		_ = html.Render(&b, c)
	}
	return b.String()
}

// Contains reports whether the body contains the marker (case-insensitive); it is the cheap test
// providers use in Client.Check before a page is parsed and cached.
func Contains(body []byte, markers ...string) bool {
	low := bytes.ToLower(body)
	for _, m := range markers {
		if bytes.Contains(low, []byte(strings.ToLower(m))) {
			return true
		}
	}
	return false
}

// StripSize removes the size modifier of Amazon and Goodreads image URLs
// ("A1tq._AC_UY218_.jpg" becomes "A1tq.jpg") so the original size is requested.
func StripSize(u string) string { return reImageSize.ReplaceAllString(u, "$1") }

var reImageSize = regexp.MustCompile(`\._[A-Za-z0-9,_\-]*_(\.[A-Za-z]+)$`)

// PauseOnForbidden returns a Client.Classify that leaves the provider alone for d after HTTP 403, the
// answer of a bot protection to an address it does not like. Without it a 403 would just fail the job
// and the next job would ask again at once.
func PauseOnForbidden(d time.Duration) func(int, []byte, time.Time) time.Duration {
	return func(status int, _ []byte, _ time.Time) time.Duration {
		if status == 403 {
			return d
		}
		return 0
	}
}
