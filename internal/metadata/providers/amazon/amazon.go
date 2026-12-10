// Package amazon is the metadata provider for Amazon's book stores. Amazon has no usable public
// API for this, so it reads the web pages, like Calibre's Amazon source: a search
// (/s?k=..&i=stripbooks) and the product page (/dp/{ASIN}). For books with an ISBN-10 the ASIN is
// that ISBN-10.
//
// Amazon answers servers with a captcha page or HTTP 503 most of the time. Both are temporary errors
// that pause the provider for hours (so queued jobs do not hammer the site), never empty metadata.
// Reading the pages is against Amazon's conditions of use; the provider is off by default.
//
// The store is a setting ("domain", default amazon.com). The labels of the product details
// ("Herausgeber", "Publisher" ...) are read in English and German; other stores still give title,
// authors, cover and summary, and the ISBN, whose labels are the same everywhere.
package amazon

import (
	"context"
	"encoding/json"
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
	ID = "amazon"
	// SettingDomain names the store; DefaultDomain is used while it is unset.
	SettingDomain = "domain"
	DefaultDomain = "amazon.com"

	maxResults = 10
	// pause is how long the provider is left alone after a captcha or HTTP 503.
	pause = 6 * time.Hour
)

// stores lists the supported domains with the Accept-Language the store expects.
var stores = []struct{ domain, lang string }{
	{"amazon.com", "en-US,en;q=0.9"},
	{"amazon.de", "de-DE,de;q=0.9,en;q=0.5"},
	{"amazon.co.uk", "en-GB,en;q=0.9"},
	{"amazon.fr", "fr-FR,fr;q=0.9,en;q=0.5"},
	{"amazon.it", "it-IT,it;q=0.9,en;q=0.5"},
	{"amazon.es", "es-ES,es;q=0.9,en;q=0.5"},
	{"amazon.co.jp", "ja-JP,ja;q=0.9,en;q=0.5"},
	{"amazon.ca", "en-CA,en;q=0.9"},
	{"amazon.com.au", "en-AU,en;q=0.9"},
}

// Info describes the provider.
func Info() metadata.Info {
	f := metadata.SettingField{Name: SettingDomain, Default: DefaultDomain}
	for _, s := range stores {
		f.Options = append(f.Options, metadata.SettingOption{Value: s.domain, Label: s.domain})
	}
	return metadata.Info{
		ID: ID, Name: "Amazon", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:  metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:   "Reads the Amazon book store: covers, summaries, publisher and series. Off by default; Amazon often shows a captcha to servers; may be against its terms.",
		Scraper:       true,
		SettingFields: []metadata.SettingField{f},
		Rate:          metadata.Rate{PerSecond: 0.2, Burst: 1},
		CacheTTL:      30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		domain, _ := env.Settings[SettingDomain].(string)
		if !validDomain(domain) {
			domain = DefaultDomain
		}
		return New(env.Client, "https://www."+domain, domain), nil
	}}
}

func validDomain(d string) bool {
	for _, s := range stores {
		if s.domain == d {
			return true
		}
	}
	return false
}

func acceptLanguage(domain string) string {
	for _, s := range stores {
		if s.domain == domain {
			return s.lang
		}
	}
	return stores[0].lang
}

// Provider reads one Amazon store.
type Provider struct {
	c    *metadata.Client
	base string
	lang string
}

// New creates the provider for a store; the URL can point to a test server. It makes the client send
// a browser User-Agent, treat HTTP 503 as a block of six hours and refuse captcha pages.
func New(c *metadata.Client, baseURL, domain string) *Provider {
	c.UserAgent = scrape.BrowserUserAgent
	c.Check = check
	c.Classify = func(status int, _ []byte, _ time.Time) time.Duration {
		if status == 503 || status == 429 || status == 403 {
			return pause
		}
		return 0
	}
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/"), lang: acceptLanguage(domain)}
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

func blocked(reason string) error { return scrape.Blocked("Amazon", reason, pause) }

// check refuses the captcha page and pages without the markers of a search or product page, before
// they are cached.
func check(r *metadata.Response) error {
	if scrape.Contains(r.Body, "validateCaptcha") {
		return blocked("Amazon answered with a captcha page")
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil
	}
	switch {
	case strings.HasPrefix(u.Path, "/ap/signin"):
		return blocked("Amazon redirected to its sign-in page")
	case u.Path == "/s":
		if !scrape.Contains(r.Body, "s-search-result", "s-main-slot", "s-no-results", "s-result-list") {
			return blocked("the search page has none of the expected markers (bot check or changed layout)")
		}
	case strings.Contains(u.Path, "/dp/"):
		if !scrape.Contains(r.Body, "productTitle", "dp-container", "detailBullets") {
			return blocked("the product page has none of the expected markers (bot check or changed layout)")
		}
	}
	return nil
}

var reASIN = regexp.MustCompile(`^[A-Za-z0-9]{10}$`)

func (p *Provider) get(ctx context.Context, u string, ttl time.Duration) (*metadata.Response, error) {
	return p.c.Do(ctx, metadata.Request{URL: u, TTL: ttl, Header: scrape.PageHeader(p.lang)})
}

// SearchBook implements metadata.Provider: by ISBN if known, else by title and first author.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	term := metadata.NormalizeISBN(q.ISBN)
	if term == "" {
		term = strings.TrimSpace(q.Title)
		if term == "" {
			return nil, nil
		}
		if len(q.Authors) > 0 {
			term += " " + q.Authors[0]
		}
	}
	resp, err := p.get(ctx, p.base+"/s?k="+url.QueryEscape(term)+"&i=stripbooks", p.c.SearchTTL())
	if err != nil {
		return nil, err
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the search page is not readable HTML")
	}
	var out []metadata.Candidate
	for _, r := range scrape.FindAll(doc, scrape.Tag("div"), scrape.AttrIs("data-component-type", "s-search-result")) {
		c, ok := p.candidate(r)
		if !ok {
			continue
		}
		out = append(out, c)
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

var boxSet = []string{"box set", "boxed set", "boxset", "schuber", "bundle"}

// candidate reads one search result; sponsored results and box sets are skipped.
func (p *Provider) candidate(r *html.Node) (metadata.Candidate, bool) {
	asin := scrape.Attr(r, "data-asin")
	if !reASIN.MatchString(asin) || scrape.Find(r, scrape.Class("puis-sponsored-label-text")) != nil ||
		slices.Contains(strings.Fields(scrape.Attr(r, "class")), "AdHolder") {
		return metadata.Candidate{}, false
	}
	raw := scrape.Text(scrape.Find(r, scrape.Tag("h2")))
	if raw == "" {
		raw = scrape.Attr(scrape.Find(r, scrape.Class("s-image")), "alt")
	}
	title, _, _ := splitTitle(raw)
	low := strings.ToLower(raw)
	for _, w := range boxSet {
		if strings.Contains(low, w) {
			return metadata.Candidate{}, false
		}
	}
	if title == "" {
		return metadata.Candidate{}, false
	}
	c := metadata.Candidate{Provider: ID, ExternalID: asin, Title: title, URL: p.base + "/dp/" + asin}
	if img := scrape.Find(r, scrape.Class("s-image")); img != nil {
		if src := scrape.Attr(img, "src"); src != "" {
			c.CoverURL = scrape.StripSize(src)
		}
	}
	c.Authors, c.Year = byline(r)
	return c, true
}

var reByWord = regexp.MustCompile(`(?i)^(?:von|by|de|di|por|par|door|av)\s+`)
var reAuthorSep = regexp.MustCompile(`(?i)\s*(?:,|&)\s*|\s+(?:und|and|et|e|y)\s+`)

// byline reads "von J.K. Rowling und Klaus Fritz | 21. Juli 1998" of a search result.
func byline(r *html.Node) (authors []string, year int) {
	var line string
	for _, row := range scrape.FindAll(r, scrape.Class("a-row a-size-base a-color-secondary")) {
		t := scrape.Text(row)
		if strings.Contains(t, "|") || reByWord.MatchString(t) {
			line = t
			break
		}
	}
	names, date, _ := strings.Cut(line, "|")
	names = reByWord.ReplaceAllString(strings.TrimSpace(names), "")
	for _, a := range reAuthorSep.Split(names, -1) {
		a = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(a), "et al."))
		if a != "" && !strings.EqualFold(a, "et al.") && !slices.Contains(authors, a) {
			authors = append(authors, a)
		}
	}
	return authors, scrape.YearOf(scrape.Date(date))
}

var (
	reTitleSeries = regexp.MustCompile(`(?i)\s*\(([^()]+?)[\s,]+(?:(?:book|band|buch|bd\.?|vol\.?|volume|teil|part|#)\s*)?(\d+(?:\.\d+)?)\)\s*$`)
	seriesWords   = map[string]bool{"book": true, "band": true, "buch": true, "vol": true, "volume": true, "teil": true, "part": true, "bd": true, "edition": true, "auflage": true}
)

// splitTitle separates "Harry Potter und der Stein der Weisen (Harry Potter 1)" into the title and
// the series with its number.
func splitTitle(raw string) (title, series string, index *float64) {
	raw = scrape.Clean(raw)
	m := reTitleSeries.FindStringSubmatch(raw)
	if m == nil || seriesWords[strings.ToLower(strings.TrimRight(strings.TrimSpace(m[1]), ".,"))] {
		return raw, "", nil
	}
	n, err := strconv.ParseFloat(m[2], 64)
	if err != nil {
		return raw, "", nil
	}
	return strings.TrimSpace(raw[:len(raw)-len(m[0])]), strings.TrimRight(strings.TrimSpace(m[1]), ",;:"), &n
}

// GetBook implements metadata.Provider; the ID is the ASIN.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reASIN.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	id = strings.ToUpper(id)
	resp, err := p.get(ctx, p.base+"/dp/"+id, 0)
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, metadata.ErrNotFound
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the product page is not readable HTML")
	}
	return p.parseDetail(doc, id)
}

func (p *Provider) parseDetail(doc *html.Node, id string) (*metadata.BookMetadata, error) {
	titleNode := scrape.Find(doc, scrape.ID("productTitle"))
	raw := scrape.Text(titleNode)
	if raw == "" {
		return nil, blocked("the product page has no title (bot check or changed layout)")
	}
	b := &metadata.BookMetadata{}
	b.ExternalID = id
	var series string
	b.Title, series, b.SeriesIndex = splitTitle(raw)
	if series != "" {
		b.SeriesName = series
	}
	b.Authors = contributors(doc)
	b.Summary = description(doc)
	if c := cover(doc); c != "" {
		b.CoverURLs = []string{c}
	}
	b.Links = []metadata.Link{{Name: "Amazon", URL: p.base + "/dp/" + id}}

	var isbn10, isbn13, editionDate string
	for _, li := range scrape.FindAll(scrape.Find(doc, scrape.ID("detailBullets_feature_div")), scrape.Tag("li")) {
		label, value, ok := strings.Cut(scrape.Text(li), ":")
		label, value = strings.ToLower(strings.TrimSpace(label)), strings.TrimSpace(value)
		if !ok || value == "" {
			continue
		}
		switch {
		case anyOf(label, "publisher", "herausgeber", "verlag"):
			name, _, _ := strings.Cut(value, ";")
			b.Publisher = strings.TrimSpace(reParens.ReplaceAllString(name, ""))
			if m := reParens.FindStringSubmatch(value); m != nil {
				editionDate = scrape.Date(m[1])
			}
		case anyOf(label, "publication date", "erscheinungstermin", "erscheinungsdatum"):
			b.ReleaseDate = scrape.Date(value)
		case anyOf(label, "language", "sprache"):
			b.Language = scrape.Language(value)
		case label == "isbn-10":
			isbn10 = metadata.NormalizeISBN(value)
		case label == "isbn-13":
			isbn13 = metadata.NormalizeISBN(value)
		case anyOf(label, "original title", "originaltitel"):
			if !strings.EqualFold(value, b.Title) {
				b.OriginalTitle = value
			}
		default:
			if m := rePages.FindStringSubmatch(value); m != nil && b.PageCount == 0 {
				b.PageCount, _ = strconv.Atoi(strings.NewReplacer(".", "", ",", "").Replace(m[1]))
			} else if m := reBookOf.FindStringSubmatch(label); m != nil {
				if n, err := strconv.ParseFloat(m[1], 64); err == nil {
					b.SeriesName, b.SeriesIndex = value, &n
				}
			}
		}
	}
	if b.ReleaseDate == "" {
		b.ReleaseDate = editionDate
	}
	b.Year = scrape.YearOf(b.ReleaseDate)
	b.ISBN = cmpOr(isbn13, isbn10)
	if b.SeriesName == "" || (series != "" && b.SeriesName == series) {
		if name, n := seriesWidget(doc); name != "" {
			b.SeriesName, b.SeriesIndex = name, n
		}
	}
	return b, nil
}

var (
	reParens = regexp.MustCompile(`\s*\(([^()]*\d{4}[^()]*)\)`)
	rePages  = regexp.MustCompile(`(?i)^(\d[\d.,]*)\s*(?:pages|seiten)\b`)
	reBookOf = regexp.MustCompile(`(?i)^(?:book|buch|band|volume|teil)\s+(\d+(?:\.\d+)?)\s+(?:of|von)\s+\d+$`)
	reSeries = regexp.MustCompile(`(?i)^(?:book|buch|band|volume|teil)\s+(\d+(?:\.\d+)?)\s+(?:of|von)\s+\d+\s*:?\s*(.+)$`)
)

func anyOf(s string, options ...string) bool { return slices.Contains(options, s) }

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// seriesWidget reads "Buch 1 von 7 Harry Potter" or "Book 1 of 7: Harry Potter".
func seriesWidget(doc *html.Node) (string, *float64) {
	var texts []string
	if n := scrape.Find(doc, scrape.ID("rpi-attribute-book_details-series")); n != nil {
		v := scrape.Find(n, scrape.Class("rpi-attribute-value"))
		if v == nil {
			v = n
		}
		texts = append(texts, scrape.Text(v))
	}
	texts = append(texts, scrape.Text(scrape.Find(doc, scrape.ID("seriesBulletWidget_feature_div"))))
	for _, t := range texts {
		if m := reSeries.FindStringSubmatch(t); m != nil {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil {
				return strings.TrimSpace(m[2]), &n
			}
		}
	}
	return "", nil
}

// contributors reads #bylineInfo: a name and its role in parentheses, "(Autor)", "(Translator)".
func contributors(doc *html.Node) []metadata.Person {
	by := scrape.Find(doc, scrape.ID("bylineInfo"))
	if by == nil {
		return nil
	}
	var known, unknown []metadata.Person
	for _, span := range scrape.FindAll(by, scrape.Class("author")) {
		a := scrape.Find(span, scrape.Tag("a"))
		name := scrape.Text(a)
		if name == "" {
			continue
		}
		word := strings.ToLower(strings.Trim(scrape.Text(scrape.Find(span, scrape.Class("contribution"))), " (),;"))
		person := metadata.Person{Name: name}
		if role, ok := roles[word]; ok {
			if role == "" {
				continue // narrator, foreword ...
			}
			person.Role = role
			if !slices.Contains(known, person) {
				known = append(known, person)
			}
			continue
		}
		person.Role = metadata.RoleAuthor
		if !slices.Contains(unknown, person) {
			unknown = append(unknown, person)
		}
	}
	// A store in a language we do not know the role words of: nobody is recognised as author, so the
	// unrecognised names are taken as authors (translators and illustrators are not told apart).
	hasAuthor := slices.ContainsFunc(known, func(p metadata.Person) bool { return p.Role == metadata.RoleAuthor || p.Role == metadata.RoleWriter })
	if !hasAuthor {
		known = append(unknown, known...)
	}
	return known
}

// roles maps the words in the parentheses behind a name to roles; "" means "not credited".
var roles = map[string]string{
	"author": metadata.RoleAuthor, "autor": metadata.RoleAuthor, "autorin": metadata.RoleAuthor, "auteur": metadata.RoleAuthor, "autore": metadata.RoleAuthor,
	"writer": metadata.RoleWriter, "drehbuch": metadata.RoleWriter,
	"translator": metadata.RoleTranslator, "übersetzer": metadata.RoleTranslator, "übersetzerin": metadata.RoleTranslator, "traducteur": metadata.RoleTranslator, "traduttore": metadata.RoleTranslator, "traductor": metadata.RoleTranslator,
	"illustrator": metadata.RoleArtist, "illustrateur": metadata.RoleArtist, "illustratore": metadata.RoleArtist, "ilustrador": metadata.RoleArtist, "illustratorin": metadata.RoleArtist,
	"artist": metadata.RoleArtist, "zeichner": metadata.RoleArtist, "penciller": metadata.RolePenciller, "inker": metadata.RoleInker, "colorist": metadata.RoleColorist, "letterer": metadata.RoleLetterer,
	"editor": metadata.RoleEditor, "herausgeber": metadata.RoleEditor, "herausgeberin": metadata.RoleEditor, "cover art": metadata.RoleCoverArtist,
	"narrator": "", "sprecher": "", "sprecherin": "", "foreword": "", "vorwort": "", "afterword": "", "nachwort": "", "introduction": "", "einleitung": "", "contributor": "", "mitwirkende": "", "photographer": "", "fotograf": "",
}

func description(doc *html.Node) string {
	if d := scrape.Find(doc, scrape.ID("bookDescription_feature_div")); d != nil {
		if c := scrape.Find(d, scrape.Class("a-expander-content")); c != nil {
			return metadata.PlainText(scrape.InnerHTML(c))
		}
		return metadata.PlainText(scrape.InnerHTML(d))
	}
	return metadata.PlainText(scrape.InnerHTML(scrape.Find(doc, scrape.ID("productDescription"))))
}

// cover returns the best cover: the high-resolution link, else the largest of the dynamic images,
// else the image itself without its size modifier.
func cover(doc *html.Node) string {
	for _, id := range []string{"landingImage", "imgBlkFront", "ebooksImgBlkFront"} {
		img := scrape.Find(doc, scrape.ID(id))
		if img == nil {
			continue
		}
		if u := strings.TrimSpace(scrape.Attr(img, "data-old-hires")); u != "" {
			return u
		}
		var sizes map[string][]int
		if json.Unmarshal([]byte(scrape.Attr(img, "data-a-dynamic-image")), &sizes) == nil {
			best, area := "", 0
			for u, wh := range sizes {
				if len(wh) == 2 && (wh[0]*wh[1] > area || (wh[0]*wh[1] == area && u < best)) {
					best, area = u, wh[0]*wh[1]
				}
			}
			if best != "" {
				return best
			}
		}
		if u := strings.TrimSpace(scrape.Attr(img, "src")); strings.HasPrefix(u, "http") {
			return scrape.StripSize(u)
		}
	}
	return ""
}
