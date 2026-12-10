// Package kobo is the metadata provider for the Kobo store (https://www.kobo.com). Kobo has no
// public API, so it reads the web pages: a search by title and author, and the product page of the
// e-book, whose server-rendered HTML carries data-testid attributes.
//
// Kobo lists e-books. Their ISBN differs from the print ISBN of the same title, so Kobo is never a
// source of the book's ISBN, and searching by ISBN is not attempted (print ISBNs usually do not
// match). Reading the pages is against Kobo's terms of use; the provider is off by default.
//
// The store is a setting ("store", "us/en" by default, "de/de" for German libraries). The labels
// of the details panel are read in English and German; other stores still give title, authors,
// series, summary, categories and cover.
package kobo

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

const (
	// ID is the provider ID.
	ID = "kobo"
	// SettingStore names the store, "country/language" as in the URL; DefaultStore is used while it
	// is unset.
	SettingStore = "store"
	DefaultStore = "us/en"

	siteURL    = "https://www.kobo.com"
	maxResults = 10
	pause      = time.Hour
)

var stores = []string{"us/en", "gb/en", "ca/en", "au/en", "de/de", "fr/fr", "it/it", "es/es", "nl/nl"}

// Info describes the provider.
func Info() metadata.Info {
	f := metadata.SettingField{Name: SettingStore, Default: DefaultStore}
	for _, s := range stores {
		f.Options = append(f.Options, metadata.SettingOption{Value: s, Label: s})
	}
	return metadata.Info{
		ID: ID, Name: "Kobo", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:  metadata.Capabilities{BookSearch: true},
		Description:   "Reads the Kobo store: summaries, categories, series and covers of e-books. Never sets the ISBN. Off by default; can break when the site changes and may be against its terms.",
		Scraper:       true,
		SettingFields: []metadata.SettingField{f},
		Rate:          metadata.Rate{PerSecond: 1.0 / 3, Burst: 1},
		CacheTTL:      30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		store, _ := env.Settings[SettingStore].(string)
		if !slices.Contains(stores, store) {
			store = DefaultStore
		}
		return New(env.Client, siteURL+"/"+store, store), nil
	}}
}

// Provider reads one Kobo store.
type Provider struct {
	c    *metadata.Client
	base string // https://www.kobo.com/de/de
	lang string
}

// New creates the provider for a store; baseURL includes the store ("https://www.kobo.com/de/de")
// and can point to a test server. It makes the client send a browser User-Agent and refuse pages
// that are not Kobo's.
func New(c *metadata.Client, baseURL, store string) *Provider {
	c.UserAgent = scrape.BrowserUserAgent
	c.Check = check
	c.Classify = scrape.PauseOnForbidden(pause)
	cc, lang, _ := strings.Cut(store, "/")
	al := lang + "-" + strings.ToUpper(cc) + "," + lang + ";q=0.9"
	if lang != "en" {
		al += ",en;q=0.5"
	}
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/"), lang: al}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetSeries implements metadata.Provider.
func (p *Provider) GetSeries(context.Context, string) (*metadata.SeriesMetadata, error) {
	return nil, metadata.ErrUnsupported
}

func blocked(reason string) error { return scrape.Blocked("Kobo", reason, pause) }

// check refuses pages without Kobo's data-testid markup (bot check, access denied, consent wall).
func check(r *metadata.Response) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil
	}
	switch {
	case strings.Contains(u.Path, "/ebook/"):
		if !scrape.Contains(r.Body, `data-testid="book-title"`) {
			return blocked("the book page has none of the expected markers (bot check or changed layout)")
		}
	case strings.HasSuffix(u.Path, "/search"):
		if !scrape.Contains(r.Body, `data-testid=`) {
			return blocked("the search page has none of the expected markers (bot check or changed layout)")
		}
	}
	return nil
}

var reSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~%-]*$`)

// SearchBook implements metadata.Provider: by title and first author. An ISBN alone is not searched.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	term := strings.TrimSpace(q.Title)
	if term == "" {
		return nil, nil
	}
	if len(q.Authors) > 0 {
		term += " " + q.Authors[0]
	}
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/search?query=" + url.QueryEscape(term), TTL: p.c.SearchTTL(), Header: scrape.PageHeader(p.lang)})
	if err != nil {
		return nil, err
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the search page is not readable HTML")
	}
	var out []metadata.Candidate
	seen := map[string]bool{}
	for _, a := range scrape.FindAll(doc, scrape.Tag("a"), scrape.TestID("title")) {
		id := slugOf(scrape.Attr(a, "href"))
		title := scrape.Text(a)
		if id == "" || title == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, metadata.Candidate{Provider: ID, ExternalID: id, Title: title, URL: p.base + "/ebook/" + id})
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

// slugOf returns the slug of an /ebook/ link without its query string; "" for other links
// (audiobooks, authors).
func slugOf(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	_, slug, ok := strings.Cut(u.Path, "/ebook/")
	slug = strings.Trim(slug, "/")
	if !ok || !reSlug.MatchString(slug) {
		return ""
	}
	return slug
}

// GetBook implements metadata.Provider; the ID is the slug of the e-book.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reSlug.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/ebook/" + id, Header: scrape.PageHeader(p.lang)})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, metadata.ErrNotFound
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the book page is not readable HTML")
	}
	return p.parseDetail(doc, id)
}

var (
	reCoverSize = regexp.MustCompile(`/\d+/\d+/\d+/(True|False)/`)
	reSeries    = regexp.MustCompile(`(?i)^(?:book|buch|band|tome|livre|libro|libro|boek|volume|vol\.?|teil)\s+(\d+(?:\.\d+)?)\s*[-–:]\s*(.+)$`)
	reNumber    = regexp.MustCompile(`\d[\d.,]*`)
)

func (p *Provider) parseDetail(doc *html.Node, id string) (*metadata.BookMetadata, error) {
	titleNode := scrape.Find(doc, scrape.TestID("book-title"))
	if h := scrape.Find(titleNode, scrape.Tag("h1")); h != nil {
		titleNode = h
	}
	title := scrape.Text(titleNode)
	if title == "" {
		return nil, blocked("the book page has no title (bot check or changed layout)")
	}
	b := &metadata.BookMetadata{}
	b.ExternalID = id
	b.Title = title
	b.Links = []metadata.Link{{Name: "Kobo", URL: p.base + "/ebook/" + id}}
	b.Summary = metadata.PlainText(scrape.InnerHTML(scrape.Find(doc, scrape.TestID("rte-description-synopsis"))))
	if img := scrape.Find(scrape.Find(doc, scrape.TestID("cover")), scrape.Tag("img")); img != nil {
		if c := coverURL(scrape.Attr(img, "src")); c != "" {
			b.CoverURLs = []string{c}
		}
	}

	if det := scrape.Find(doc, scrape.TestID("book-metadata-details")); det != nil {
		for _, a := range scrape.FindAll(det, scrape.Tag("a"), scrape.AttrContains("href", "/author/")) {
			if n := scrape.Text(a); n != "" && !slices.Contains(b.Authors, metadata.Person{Name: n, Role: metadata.RoleAuthor}) {
				b.Authors = append(b.Authors, metadata.Person{Name: n, Role: metadata.RoleAuthor})
			}
		}
		for _, g := range scrape.FindAll(det, scrape.AttrIs("role", "group")) {
			label := scrape.Clean(scrape.Attr(g, "aria-label"))
			if label == "" {
				label = scrape.Text(g)
			}
			if m := reSeries.FindStringSubmatch(label); m != nil {
				if n, err := strconv.ParseFloat(m[1], 64); err == nil {
					b.SeriesName, b.SeriesIndex = strings.TrimSpace(m[2]), &n
					break
				}
			}
		}
	}
	for _, c := range scrape.FindAll(doc, scrape.AttrPrefix("data-testid", "category-chip-")) {
		if t := scrape.Text(c); t != "" && !slices.Contains(b.Genres, t) {
			b.Genres = append(b.Genres, t)
		}
	}

	if stat := scrape.Find(doc, scrape.TestID("book-details-stat-Book")); stat != nil {
		b.PageCount = number(scrape.Text(stat))
	}
	panel := scrape.Find(doc, scrape.TestID("product-detail-about-this-book-accordion-panel"))
	details := pairs(scrape.TextParts(panel))
	if v := details["publisher"]; v != "" {
		b.Publisher = v
	}
	if v := details["date"]; v != "" {
		b.ReleaseDate = scrape.Date(v)
		b.Year = scrape.YearOf(b.ReleaseDate)
	}
	if v := details["language"]; v != "" {
		b.Language = scrape.Language(v)
	}
	if b.PageCount == 0 {
		parts := scrape.TextParts(panel)
		for i := 0; i+1 < len(parts); i++ {
			if w := strings.ToLower(parts[i+1]); w == "seiten" || w == "pages" {
				b.PageCount = number(parts[i])
				break
			}
		}
	}
	// The ISBN of the panel is the e-book's. It differs from the print ISBN, so it is not the book's.
	return b, nil
}

// coverURL makes the protocol-relative thumbnail URL a full-size one.
func coverURL(src string) string {
	src = strings.TrimSpace(src)
	switch {
	case strings.HasPrefix(src, "//"):
		src = "https:" + src
	case !strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "http://"):
		return ""
	}
	return reCoverSize.ReplaceAllString(src, "/1650/2200/100/$1/")
}

func number(s string) int {
	m := reNumber.FindString(s)
	n, _ := strconv.Atoi(strings.NewReplacer(".", "", ",", "").Replace(m))
	return n
}

// pairs reads the "label: value" pairs of the details panel from its text nodes, whether label and
// value are in one text ("Sprache:German") or in two ("Sprache:" and "German").
func pairs(parts []string) map[string]string {
	out := map[string]string{}
	key := func(label string) string {
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "publisher", "herausgeber":
			return "publisher"
		case "release date", "erscheinungsdatum":
			return "date"
		case "language", "sprache":
			return "language"
		}
		return ""
	}
	for i, p := range parts {
		label, value, hasColon := strings.Cut(p, ":")
		k := key(label)
		if k == "" || !hasColon {
			continue
		}
		if value = strings.TrimSpace(value); value == "" && i+1 < len(parts) {
			value = parts[i+1]
		}
		if _, ok := out[k]; !ok && value != "" && !strings.HasSuffix(value, ":") {
			out[k] = value
		}
	}
	return out
}
