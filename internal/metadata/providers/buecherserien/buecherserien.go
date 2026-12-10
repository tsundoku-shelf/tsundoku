// Package buecherserien is the metadata provider for Bücherserien.de (https://www.buecherserien.de), a
// small German site that lists book series in reading order, with the German titles of the volumes.
//
// The site is two WordPress installs:
//
//   - the main site has one page per author ("Romane von Brandon Sanderson in der richtigen
//     Reihenfolge") with a section for every series: a heading "<Name> in der richtigen Reihenfolge", an
//     <ol> with the numbered volumes (title, year, a note like "nicht erhältlich") and sometimes an <ul>
//     with extras (novellas, companion books), which are not numbered volumes;
//   - /de/ has one page per book ("Brandon Sanderson: Alcatraz und die dunkle Bibliothek") with the
//     publisher, pages, date, ISBN, the series and a short summary ("Inhaltsangabe").
//
// Both have a search over the WordPress REST API (JSON): /wp-json/wp/v2/search finds author pages and
// /de/wp-json/wp/v2/search finds book pages. The search is word based and finds neither series names nor
// long titles, so a series search goes through a book (whose page names its author and series) or the
// author, and reads the author page.
//
// External IDs. A series is "<author slug>#<anchor of its heading>" ("brandon-sanderson#Alcatraz-Serie_in_der_richtigen_Reihenfolge"),
// a book is the slug of its page under /de/ ("brandon-sanderson-alcatraz-und-die-dunkle-bibliothek").
//
// The site has no series status and no series description; the provider sets neither. The summary of a
// series is the "Inhaltsangabe" of its first volume (a blurb, like the publisher's text). Reading the
// pages is against the usual terms of use of such sites, so the provider is off by default. Answers that
// are not what we expect (a changed layout, an error page) are temporary errors that pause the provider
// and are never cached.
package buecherserien

import (
	"context"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

const (
	// ID is the provider ID.
	ID = "buecherserien"
	// DefaultBaseURL is the site.
	DefaultBaseURL = "https://www.buecherserien.de"

	maxResults = 10
	pause      = time.Hour
	acceptLang = "de-DE,de;q=0.9,en;q=0.5"
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Bücherserien.de", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities: metadata.Capabilities{SeriesSearch: true, BookSearch: true},
		Description:  "Reads buecherserien.de: German book series in reading order with the German titles and years of the volumes, and per book the publisher, pages, ISBN and a summary. No series status. Off by default; can break when the site changes and may be against its terms.",
		Scraper:      true,
		Rate:         metadata.Rate{PerSecond: 0.5, Burst: 1},
		CacheTTL:     30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider reads Bücherserien.de.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server. The client refuses answers that are not
// pages or JSON of the site; HTTP 403 pauses the provider for an hour. The Tsundoku User-Agent is kept.
func New(c *metadata.Client, baseURL string) *Provider {
	c.Check = check
	c.Classify = scrape.PauseOnForbidden(pause)
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/")}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

func blocked(reason string) error { return scrape.Blocked("Bücherserien.de", reason, pause) }

// check refuses answers that are not the site's before they are cached.
func check(r *metadata.Response) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil
	}
	switch {
	case strings.Contains(u.Path, "/wp-json/"):
		if !strings.HasPrefix(strings.TrimSpace(string(r.Body)), "[") {
			return blocked("the search answer is not a JSON list (changed API or an error page)")
		}
	case strings.HasPrefix(u.Path, "/de/"):
		if !scrape.Contains(r.Body, "Infos über das Buch") {
			return blocked("the book page has no \"Infos über das Buch\" (changed layout or an error page)")
		}
	case strings.Trim(u.Path, "/") != "" && strings.Count(strings.Trim(u.Path, "/"), "/") == 0:
		if !scrape.Contains(r.Body, "in der richtigen Reihenfolge") {
			return blocked("the author page has no \"in der richtigen Reihenfolge\" (changed layout or an error page)")
		}
	}
	return nil
}

var (
	reSlug   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~%-]*$`)
	reAnchor = regexp.MustCompile(`^[A-Za-z0-9_.~%-]+$`)
)

// validSlug is true for what is allowed in a page slug; IDs are checked before they become URLs.
func validSlug(s string) bool {
	return len(s) <= 200 && reSlug.MatchString(s) && !strings.Contains(s, "..")
}

// slugOf returns the single path segment of a page address, below prefix ("" for the main site, "/de" for
// books). Only the path is looked at, so the address may be relative or point to a test server.
func slugOf(href, prefix string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	if u.Host != "" && !strings.HasSuffix(u.Host, "buecherserien.de") && !strings.HasPrefix(u.Host, "127.0.0.1") && !strings.HasPrefix(u.Host, "localhost") {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	if prefix != "" {
		rest, ok := strings.CutPrefix(path, strings.Trim(prefix, "/")+"/")
		if !ok {
			return ""
		}
		path = rest
	}
	if strings.Contains(path, "/") || !validSlug(path) {
		return ""
	}
	return path
}

// hit is a search result.
type hit struct{ title, url string }

// search asks one of the two WordPress search endpoints. The main site answers a list of objects, /de/ a
// list of [title, address] pairs; both are read. Titles are unescaped; reviews ("Rezension zu ...") are
// dropped.
func (p *Provider) search(ctx context.Context, prefix, term string) ([]hit, error) {
	u := p.base + prefix + "/wp-json/wp/v2/search?search=" + url.QueryEscape(term) + "&per_page=10"
	resp, err := p.c.Do(ctx, metadata.Request{URL: u, TTL: p.c.SearchTTL(), Header: map[string][]string{"Accept": {"application/json"}, "Accept-Language": {acceptLang}}})
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(resp.Body, &raw); err != nil {
		return nil, blocked("the search answer is not a JSON list")
	}
	var out []hit
	for _, r := range raw {
		var h hit
		var pair []string
		var obj struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		}
		switch {
		case json.Unmarshal(r, &pair) == nil && len(pair) >= 2:
			h = hit{pair[0], pair[1]}
		case json.Unmarshal(r, &obj) == nil:
			h = hit{obj.Title, obj.URL}
		}
		h.title = scrape.Clean(html.UnescapeString(h.title))
		if h.title == "" || h.url == "" || strings.HasPrefix(strings.ToLower(h.title), "rezension") {
			continue
		}
		out = append(out, h)
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

// searchBooks searches the book pages with the title; a long title that finds nothing is tried again with
// its first two words (the search is word based and fails on long titles).
func (p *Provider) searchBooks(ctx context.Context, title string) ([]hit, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, nil
	}
	hits, err := p.search(ctx, "/de", title)
	if err != nil || len(hits) > 0 {
		return hits, err
	}
	if words := strings.Fields(title); len(words) > 3 {
		return p.search(ctx, "/de", strings.Join(words[:2], " "))
	}
	return nil, nil
}

// splitBookTitle splits "Author: Title" at the first ": ".
func splitBookTitle(s string) (author, title string) {
	if a, t, ok := strings.Cut(s, ": "); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(t) != "" {
		return strings.TrimSpace(a), strings.TrimSpace(t)
	}
	return "", strings.TrimSpace(s)
}

// SearchBook implements metadata.Provider: the book pages that the site's search finds for the title. The
// candidates have no series (that needs the book's page; GetBook reads it).
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	hits, err := p.searchBooks(ctx, q.Title)
	if err != nil {
		return nil, err
	}
	var out []metadata.Candidate
	seen := map[string]bool{}
	for _, h := range hits {
		slug := slugOf(h.url, "/de")
		author, title := splitBookTitle(h.title)
		if slug == "" || seen[slug] || title == "" {
			continue
		}
		seen[slug] = true
		c := metadata.Candidate{Provider: ID, ExternalID: slug, Title: title, Language: "de", URL: p.base + "/de/" + slug + "/"}
		if author != "" {
			c.Authors = []string{author}
		}
		out = append(out, c)
	}
	return out, nil
}

// tokens are the words of a title for comparing names of series: lower case, split at everything that is
// not a letter or digit, without the words that every name has.
func tokens(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch w {
		case "die", "der", "das", "ein", "eine", "und", "the", "of", "a", "serie", "reihe", "series", "saga", "zyklus", "trilogie", "romane", "in":
		default:
			out = append(out, w)
		}
	}
	return out
}

// subset is true if every word of a is a word of b (and a has words).
func subset(a, b []string) bool {
	if len(a) == 0 {
		return false
	}
	set := map[string]bool{}
	for _, w := range b {
		set[w] = true
	}
	for _, w := range a {
		if !set[w] {
			return false
		}
	}
	return true
}

// sameName is true if one name has all the words of the other ("Alcatraz" and "Alcatraz-Serie",
// "Harry Potter und der Stein der Weisen" and "Harry Potter").
func sameName(a, b string) bool {
	ta, tb := tokens(a), tokens(b)
	return subset(ta, tb) || subset(tb, ta)
}

// samePerson compares names of authors by their words ("J. K. Rowling" and "J.K. Rowling").
func samePerson(a, b string) bool {
	norm := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	ta, tb := norm(a), norm(b)
	return subset(ta, tb) || subset(tb, ta)
}
