// Package thalia is the metadata provider for the German book shop Thalia (https://www.thalia.de).
// Thalia has no public API, so it reads the web pages: the search (/suche?sq=) and the product page
// (/shop/home/artikeldetails/A...), whose server-rendered HTML carries a schema.org Book as
// <script type="application/ld+json"> and a table of details.
//
// Thalia lists the CURRENT edition of a title, which is often not the one in the library (a new
// illustrated edition with another ISBN). So the provider is a source of the summary (a blurb, cleaned
// like every blurb), the cover, the authors, the series and the original title, and not of the
// ISBN, the date, the publisher or the page count of the edition. The exception is a book that was found
// by its ISBN: when the search verified that the product page has the same ISBN, the external ID carries it
// ("A1074644331:9783551559227") and GetBook may then fill ISBN, date, publisher and pages as well.
//
// Series come from the title ("Harry Potter und der Stein der Weisen (Harry Potter 1)") and the "Band 1"
// badge of the search results; the shop's series pages (/reihe/...) are not read. Volumes of manga and comics are titled
// "One Piece 107" or "Attack on Titan Bd. 5", so for them (the category says Comic or Manga, or the
// library is one of those) the number at the end of the title, else the badge, gives the series and the
// position. A product page does not say which kind it is, so GetBook only reads "(Series N)".
//
// Reading the pages is against Thalia's terms of use; the provider is off by default. Pages that are not
// what we expect (a bot check, an access-denied page, a changed layout) are temporary errors that
// pause the provider and are never cached.
package thalia

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

const (
	// ID is the provider ID.
	ID = "thalia"
	// DefaultBaseURL is the site.
	DefaultBaseURL = "https://www.thalia.de"

	maxResults = 10
	pause      = time.Hour
	acceptLang = "de-DE,de;q=0.9,en;q=0.5"
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Thalia", MediaTypes: []metadata.MediaType{metadata.MediaBook, metadata.MediaManga, metadata.MediaComic},
		Capabilities: metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:  "Reads thalia.de: German blurbs, covers and series of the current edition of books, manga and comics. Never sets the ISBN or date of another edition. Off by default; can break when the site changes and may be against its terms.",
		Scraper:      true,
		Rate:         metadata.Rate{PerSecond: 1.0 / 3, Burst: 1},
		CacheTTL:     30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider reads Thalia.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server. It makes the client send a browser
// User-Agent and refuse answers that are not Thalia pages; HTTP 403 pauses the provider for an hour.
func New(c *metadata.Client, baseURL string) *Provider {
	c.UserAgent = scrape.BrowserUserAgent
	c.Check = check
	c.Classify = scrape.PauseOnForbidden(pause)
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/")}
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

func blocked(reason string) error { return scrape.Blocked("Thalia", reason, pause) }

// check refuses pages that are not Thalia's before they are cached.
func check(r *metadata.Response) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil
	}
	switch {
	case strings.Contains(u.Path, "/artikeldetails/"):
		if !scrape.Contains(r.Body, `application/ld+json`) || !scrape.Contains(r.Body, `"@type":"Book"`, `"@type": "Book"`) {
			return blocked("the product page has no schema.org data (bot check, access denied or changed layout)")
		}
	case strings.HasPrefix(u.Path, "/suche"):
		if !scrape.Contains(r.Body, `data-productpage`, `Sie haben gesucht nach`) {
			return blocked("the search page has none of the expected markers (bot check, access denied or changed layout)")
		}
	}
	return nil
}

var (
	reProduct  = regexp.MustCompile(`/shop/home/artikeldetails/(A\d+)`)
	reID       = regexp.MustCompile(`^(A\d+)(?::(\d{13}))?$`)
	reSeriesNo = regexp.MustCompile(`^(.*?)\s*\(([^()]*?)\s+(\d+)\)\s*$`)
	reBadge    = regexp.MustCompile(`^Band\s+(\d+)$`)
	reDMY      = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})$`)
	// A volume number at the end of a manga or comic title: "X 5", "X Bd. 71", "X, Band 3". A bare number
	// has at most three digits, so that a year in a title stays part of it.
	reVolumeNo = regexp.MustCompile(`(?i)^(.*?[^\s,:\-–])(?:\s*[,:\-–]\s*|\s+)(?:(?:bd\.?|band|vol\.?|volume)\s*(\d{1,4})|(\d{1,3}))$`)
	// The shop's filler between series name and number: "One Piece - Mangas Bd. 71".
	reFiller = regexp.MustCompile(`(?i)\s+[\-–]\s+mangas?(\s+(?:(?:bd\.?|band|vol\.?|volume)\s*)?\d{1,4}|)$`)
)

// splitTitle takes "(Series N)" off the end of a title: title, series name and number.
func splitTitle(t string) (title, series string, index *float64) {
	t = strings.TrimSpace(t)
	m := reSeriesNo.FindStringSubmatch(t)
	if m == nil || strings.TrimSpace(m[1]) == "" {
		return t, "", nil
	}
	name := strings.TrimSpace(m[2])
	switch strings.ToLower(name) {
	case "", "band", "teil", "bd", "buch", "vol", "volume", "folge":
		return t, "", nil
	}
	n, _ := strconv.ParseFloat(m[3], 64)
	return strings.TrimSpace(m[1]), name, &n
}

// splitVolume reads the volume number off the end of a manga or comic title: title without the shop's
// filler, series name and number (empty and nil if the title has none).
func splitVolume(t string) (title, series string, index *float64) {
	title = reFiller.ReplaceAllString(t, "$1")
	m := reVolumeNo.FindStringSubmatch(title)
	if m == nil {
		return title, "", nil
	}
	n, _ := strconv.ParseFloat(m[2]+m[3], 64)
	return title, reFiller.ReplaceAllString(m[1], "$1"), &n
}

func isComic(m metadata.MediaType) bool { return m == metadata.MediaManga || m == metadata.MediaComic }

// searchTerm is what is searched for q. A volume without a title of its own ("Band 3", or the series
// title) is searched as "Series 3"; the author is left out for manga and comics.
func searchTerm(q metadata.Query) string {
	term := strings.TrimSpace(q.Title)
	if series := strings.TrimSpace(q.SeriesTitle); series != "" && q.VolumeNumber != nil {
		_, generic := metadata.GenericVolumeLabel(term, series)
		if term == "" || generic || metadata.NormalizeTitle(term) == metadata.NormalizeTitle(series) {
			term = series + " " + strconv.FormatFloat(*q.VolumeNumber, 'f', -1, 64)
			if isComic(q.MediaType) {
				return term
			}
		}
	}
	if term != "" && len(q.Authors) > 0 {
		term += " " + q.Authors[0]
	}
	return term
}

// SearchBook implements metadata.Provider. An ISBN is searched first; a hit counts only if its product
// page has that ISBN (Thalia shows the current edition, and for an old ISBN the search says "no
// results" or finds another edition). Otherwise, or without an ISBN, the title and the first author
// are searched (see searchTerm), and the candidates carry no ISBN.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		c, err := p.byISBN(ctx, isbn, q.MediaType)
		if err != nil {
			return nil, err
		}
		if c != nil {
			return []metadata.Candidate{*c}, nil
		}
	}
	term := searchTerm(q)
	if term == "" {
		return nil, nil
	}
	return p.search(ctx, term, q.MediaType)
}

// byISBN searches the ISBN and verifies the first book hit on its product page.
func (p *Provider) byISBN(ctx context.Context, isbn string, media metadata.MediaType) (*metadata.Candidate, error) {
	hits, err := p.search(ctx, isbn, media)
	if err != nil || len(hits) == 0 {
		return nil, err
	}
	b, err := p.fetch(ctx, hits[0].ExternalID)
	if err != nil {
		return nil, err
	}
	if b.isbn != isbn {
		return nil, nil
	}
	c := hits[0]
	c.ExternalID += ":" + isbn
	c.ISBNs = []string{isbn}
	return &c, nil
}

// search reads the result page; media is the kind of library that asks (may be empty).
func (p *Provider) search(ctx context.Context, term string, media metadata.MediaType) ([]metadata.Candidate, error) {
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/suche?sq=" + url.QueryEscape(term), TTL: p.c.SearchTTL(), Header: scrape.PageHeader(acceptLang)})
	if err != nil {
		return nil, err
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the search page is not readable HTML")
	}
	var out []metadata.Candidate
	seen := map[string]bool{}
	for _, li := range scrape.FindAll(doc, scrape.Tag("li"), scrape.AttrHas("data-productpage")) {
		a := scrape.Find(li, scrape.Tag("a"), scrape.AttrContains("href", "/artikeldetails/"))
		m := reProduct.FindStringSubmatch(scrape.Attr(a, "href"))
		prod := scrape.Find(li, scrape.Tag("dl-product"))
		category := scrape.Attr(prod, "category")
		if m == nil || seen[m[1]] || !isBook(category) {
			continue
		}
		name := scrape.Clean(scrape.Attr(prod, "name"))
		if name == "" {
			name = scrape.Text(scrape.Find(li, scrape.Tag("strong")))
		}
		title, series, idx := splitTitle(name)
		if title == "" {
			continue
		}
		// The badge ("Band 1") is the number in the series, in case the title has none.
		var badge *float64
		for _, sp := range scrape.FindAll(li, scrape.Tag("picture")) {
			if b := reBadge.FindStringSubmatch(scrape.Text(sp)); b != nil && badge == nil {
				n, _ := strconv.ParseFloat(b[1], 64)
				badge = &n
			}
		}
		format := categoryFormat(category)
		if series == "" && (isComic(media) || format == "Manga" || format == "Comic") {
			title, series, idx = splitVolume(title)
			if series == "" && badge != nil {
				series = reFiller.ReplaceAllString(title, "$1")
			}
		}
		seen[m[1]] = true
		c := metadata.Candidate{Provider: ID, ExternalID: m[1], Title: title, URL: p.base + "/shop/home/artikeldetails/" + m[1],
			Format: format, Language: categoryLanguage(category)}
		if series != "" {
			c.Series, c.SeriesIndex = series, idx
			if idx == nil {
				c.SeriesIndex = badge
			}
		}
		if img := scrape.Find(li, scrape.Tag("img")); img != nil {
			if src := scrape.Attr(img, "src"); strings.HasPrefix(src, "https://") {
				c.CoverURL = src
			}
		}
		if info := scrape.Find(li, scrape.Tag("div"), hasStrong); info != nil {
			if a := scrape.Text(scrape.Find(info, scrape.Tag("p"))); a != "" {
				c.Authors = []string{a}
			}
		}
		out = append(out, c)
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

// hasStrong matches the element that holds the result's text: its author, title and format.
func hasStrong(n *html.Node) bool { return scrape.Find(n, scrape.Tag("strong")) != nil }

// isBook is true for books and e-books; the category path of a result starts with "Buch (dtsch)" or "eBook".
func isBook(category string) bool {
	c := strings.ToLower(strings.TrimSpace(category))
	return strings.HasPrefix(c, "buch") || strings.HasPrefix(c, "ebook")
}

// categoryFormat is the format a category path tells: "Manga", "Comic", "E-Book" or empty. Manga are
// filed under "Comics/Manga", so manga is asked for first.
func categoryFormat(category string) string {
	c := strings.ToLower(strings.TrimSpace(category))
	switch {
	case strings.Contains(c, "manga"):
		return "Manga"
	case strings.Contains(c, "comic"):
		return "Comic"
	case strings.HasPrefix(c, "ebook"):
		return "E-Book"
	}
	return ""
}

// categoryLanguage is the language of a category path that starts with "Buch (dtsch)" or "Buch (engl)".
func categoryLanguage(category string) string {
	c := strings.ToLower(strings.TrimSpace(category))
	switch {
	case strings.HasPrefix(c, "buch (dtsch)"):
		return "de"
	case strings.HasPrefix(c, "buch (engl"):
		return "en"
	}
	return ""
}

// GetBook implements metadata.Provider; the ID is the product number "A1074644331", optionally with
// the verified ISBN after a colon.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	m := reID.FindStringSubmatch(id)
	if m == nil {
		return nil, metadata.ErrNotFound
	}
	d, err := p.fetch(ctx, m[1])
	if err != nil {
		return nil, err
	}
	b := d.book
	b.ExternalID = id
	if m[2] != "" && d.isbn == m[2] {
		// Found by this ISBN: the page describes this edition.
		b.ISBN = d.isbn
		b.ReleaseDate, b.Publisher, b.PageCount = d.date, d.publisher, d.pages
		b.Year = scrape.YearOf(b.ReleaseDate)
	}
	return b, nil
}

type detail struct {
	book                  *metadata.BookMetadata
	isbn, date, publisher string
	pages                 int
}

// fetch reads a product page. The edition fields are returned separately and not put into the book.
func (p *Provider) fetch(ctx context.Context, pid string) (*detail, error) {
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/shop/home/artikeldetails/" + pid, Header: scrape.PageHeader(acceptLang)})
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
	var ld struct {
		Type        string          `json:"@type"`
		ISBN        string          `json:"isbn"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Image       json.RawMessage `json:"image"`
		Author      json.RawMessage `json:"author"`
	}
	found := false
	for _, s := range scrape.FindAll(doc, scrape.Tag("script"), scrape.AttrIs("type", "application/ld+json")) {
		if s.FirstChild != nil && json.Unmarshal([]byte(s.FirstChild.Data), &ld) == nil && ld.Type == "Book" {
			found = true
			break
		}
	}
	if !found {
		return nil, blocked("the product page has no schema.org Book (changed layout or bot check)")
	}
	title, series, idx := splitTitle(ld.Name)
	if title == "" {
		return nil, blocked("the product page has no title (changed layout)")
	}
	b := &metadata.BookMetadata{}
	b.Title = title
	b.SeriesName, b.SeriesIndex = series, idx
	b.Summary = metadata.PlainText(ld.Description)
	b.SummaryKind = metadata.SummaryBlurb
	b.Links = []metadata.Link{{Name: "Thalia", URL: p.base + "/shop/home/artikeldetails/" + pid}}
	b.CoverURLs = images(ld.Image)
	for _, a := range people(ld.Author) {
		b.Authors = append(b.Authors, metadata.Person{Name: a, Role: metadata.RoleAuthor})
	}

	d := &detail{book: b, isbn: metadata.NormalizeISBN(ld.ISBN)}
	rows := map[string]string{}
	for _, tr := range scrape.FindAll(doc, scrape.Tag("tr"), scrape.Class("artikeldetail")) {
		th, td := scrape.Find(tr, scrape.Tag("th")), scrape.Find(tr, scrape.Tag("td"))
		label := strings.TrimSuffix(scrape.Text(th), ":")
		if _, dup := rows[label]; label != "" && !dup {
			rows[label] = scrape.Text(td) // every row appears twice
		}
	}
	if v := rows["Originaltitel"]; v != "" && !strings.EqualFold(v, b.Title) {
		b.OriginalTitle = v
	}
	if v := rows["Übersetzt von"]; v != "" {
		b.Authors = append(b.Authors, metadata.Person{Name: v, Role: metadata.RoleTranslator})
	}
	if v := rows["Illustriert von"]; v != "" {
		b.Authors = append(b.Authors, metadata.Person{Name: v, Role: metadata.RoleIllustrator})
	}
	if v := rows["Sprache"]; v != "" {
		if l := scrape.Language(v); l != "" {
			b.Language = l
		}
	}
	if d.isbn == "" {
		d.isbn = metadata.NormalizeISBN(rows["ISBN"])
	}
	d.publisher = rows["Verlag"]
	d.pages, _ = strconv.Atoi(strings.TrimSpace(rows["Seitenzahl"]))
	if v := rows["Erscheinungsdatum"]; v != "" {
		if m := reDMY.FindStringSubmatch(v); m != nil {
			d1, _ := strconv.Atoi(m[1])
			m1, _ := strconv.Atoi(m[2])
			d.date = m[3] + "-" + pad(m1) + "-" + pad(d1)
		} else {
			d.date = scrape.Date(v)
		}
	}
	return d, nil
}

func pad(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// images reads "image" of a schema.org Book: a string or a list of strings.
func images(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		var out []string
		for _, u := range many {
			if strings.HasPrefix(u, "https://") {
				out = append(out, u)
			}
		}
		return out
	}
	return nil
}

// people reads "author" of a schema.org Book: one Person or a list.
func people(raw json.RawMessage) []string {
	var many []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &many) != nil {
		var one struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &one) == nil {
			many = append(many, one)
		}
	}
	var out []string
	for _, a := range many {
		if n := strings.TrimSpace(a.Name); n != "" {
			out = append(out, n)
		}
	}
	return out
}
