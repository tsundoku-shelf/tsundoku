// Package goodreads is the metadata provider for Goodreads (https://www.goodreads.com). Goodreads
// has no public API any more, so this provider reads its web pages, like Calibre's Goodreads source:
//
//   - an ISBN is resolved by /book/isbn/{isbn}, which redirects to /book/show/{id}.{slug};
//   - a search uses /book/auto_complete?format=json&q=, a small JSON answer;
//   - the details come from /book/show/{id}: the page embeds its data as an Apollo cache in
//     <script id="__NEXT_DATA__">; the schema.org Book in <script type="application/ld+json"> is the
//     fallback;
//   - series are real: the page of a series (/series/{id}-{slug}, see series.go) lists its books, and a
//     series search finds the series through the first series of the books the search returns.
//
// This is against Goodreads' terms of use and breaks when the site changes, so the provider is off
// by default. Pages that are not what we expect (sign-in or consent walls, a bot check, a changed
// layout) are temporary errors that pause the provider, never empty metadata.
package goodreads

import (
	"context"
	"encoding/json"
	"errors"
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
	ID = "goodreads"
	// DefaultBaseURL is the site.
	DefaultBaseURL = "https://www.goodreads.com"

	maxResults = 10
	maxGenres  = 10
	// pause is how long the provider is left alone after an answer that was not a Goodreads page.
	pause = time.Hour
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Goodreads", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities: metadata.Capabilities{SeriesSearch: true, BookSearch: true, ISBNLookup: true, SeriesCountInDetails: true},
		Description:  "Reads goodreads.com: summaries, real series with their volumes, and genres. Off by default; can break when the site changes and may be against its terms.",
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

// Provider reads Goodreads.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server. It makes the client send a browser
// User-Agent and refuse answers that are not Goodreads pages;
// HTTP 403 pauses the provider for an hour.
func New(c *metadata.Client, baseURL string) *Provider {
	c.UserAgent = scrape.BrowserUserAgent
	c.Check = check
	c.Classify = scrape.PauseOnForbidden(pause)
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/")}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

func blocked(reason string) error { return scrape.Blocked("Goodreads", reason, pause) }

// check refuses 2xx answers that are not what the endpoint sends, before they are cached.
func check(r *metadata.Response) error {
	if u, err := url.Parse(r.URL); err == nil {
		if strings.Contains(u.Path, "/user/sign_in") || strings.Contains(u.Path, "/ap/signin") || strings.Contains(u.Path, "/captcha") {
			return blocked("redirected to a sign-in or captcha page")
		}
		switch {
		case strings.HasPrefix(u.Path, "/book/auto_complete"):
			if b := strings.TrimSpace(string(r.Body[:min(len(r.Body), 64)])); !strings.HasPrefix(b, "[") && !strings.HasPrefix(b, "{") {
				return blocked("the search answered with a web page instead of JSON")
			}
		case strings.HasPrefix(u.Path, "/series/"):
			if !scrape.Contains(r.Body, `ReactComponents.SeriesHeader`, `ReactComponents.SeriesList`) {
				return blocked("the series page has none of its embedded components (bot check, consent wall or changed layout)")
			}
		case strings.HasPrefix(u.Path, "/book/"):
			if !scrape.Contains(r.Body, `id="__NEXT_DATA__"`, `application/ld+json`) {
				return blocked("the book page has neither its embedded data nor schema.org data (bot check, consent wall or changed layout)")
			}
		}
	}
	return nil
}

var reLegacyID = regexp.MustCompile(`/book/show/(\d+)`)
var reID = regexp.MustCompile(`^\d+$`)

// SearchBook implements metadata.Provider. An ISBN is resolved through the redirect; its candidate
// is made from the page. Otherwise the auto-complete endpoint is searched with title and author.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		return p.byISBN(ctx, isbn)
	}
	title := strings.TrimSpace(q.Title)
	if title == "" {
		return nil, nil
	}
	query := title
	if len(q.Authors) > 0 {
		query += " " + q.Authors[0]
	}
	hits, err := p.autoComplete(ctx, query, maxResults)
	if err != nil {
		return nil, err
	}
	// Auto-complete matches prefixes of the whole text: a long translated title with an author's name
	// often finds nothing. One more try with the first words of the title and the author.
	if short := shortQuery(title, q.Authors); len(hits) == 0 && short != query {
		if hits, err = p.autoComplete(ctx, short, maxResults); err != nil {
			return nil, err
		}
	}
	var out []metadata.Candidate
	for _, h := range hits {
		c := metadata.Candidate{Provider: ID, ExternalID: h.BookID, Title: h.title(), CoverURL: scrape.StripSize(h.ImageURL),
			Summary: metadata.Excerpt(metadata.PlainText(h.Description.HTML), 300), URL: p.base + "/book/show/" + h.BookID}
		if a := strings.TrimSpace(h.Author.Name); a != "" {
			c.Authors = []string{a}
		}
		out = append(out, c)
	}
	return out, nil
}

// shortQuery is the first two words of the title and the first author; the title itself when it has
// no more than three words.
func shortQuery(title string, authors []string) string {
	words := strings.Fields(title)
	if len(words) > 3 {
		title = strings.Join(words[:2], " ")
	}
	if len(authors) > 0 {
		title += " " + authors[0]
	}
	return title
}

// autoHit is one result of the auto-complete endpoint.
type autoHit struct {
	BookID       string `json:"bookId"`
	BookURL      string `json:"bookUrl"`
	ImageURL     string `json:"imageUrl"`
	Title        string `json:"title"`
	BookTitleBar string `json:"bookTitleBare"`
	NumPages     int    `json:"numPages"`
	Author       struct {
		Name string `json:"name"`
	} `json:"author"`
	Description struct {
		HTML string `json:"html"`
	} `json:"description"`
}

func (h autoHit) title() string {
	if t := strings.TrimSpace(h.BookTitleBar); t != "" {
		return t
	}
	return stripSeries(h.Title)
}

// autoComplete runs the search endpoint and returns up to limit usable hits (with a numeric ID and a title).
func (p *Provider) autoComplete(ctx context.Context, query string, limit int) ([]autoHit, error) {
	var hits []autoHit
	u := p.base + "/book/auto_complete?format=json&q=" + url.QueryEscape(query)
	req := metadata.Request{URL: u, TTL: p.c.SearchTTL(), Header: header("application/json")}
	if err := p.c.GetJSON(ctx, req, &hits); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []autoHit
	for _, h := range hits {
		if reID.MatchString(h.BookID) && h.title() != "" {
			out = append(out, h)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func header(accept string) map[string][]string {
	h := scrape.PageHeader("en-US,en;q=0.9")
	if accept != "" {
		h["Accept"] = []string{accept}
	}
	return h
}

// byISBN follows the redirect of /book/isbn/{isbn}. The page is not cached: a cached answer has lost
// the address it was redirected to, which is where the ID is.
func (p *Provider) byISBN(ctx context.Context, isbn string) ([]metadata.Candidate, error) {
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/book/isbn/" + isbn, NoCache: true, Header: header("")})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, nil
	}
	m := reLegacyID.FindStringSubmatch(resp.URL)
	if m == nil {
		return nil, nil // not redirected to a book: Goodreads does not know the ISBN
	}
	b, err := parsePage(resp.Body, m[1], p.base)
	if err != nil {
		return nil, err
	}
	c := metadata.Candidate{Provider: ID, ExternalID: b.ExternalID, Title: b.Title, AltTitles: b.AltTitles, Year: b.Year,
		CoverURL: first(b.CoverURLs), Summary: metadata.Excerpt(b.Summary, 300), URL: p.base + "/book/show/" + b.ExternalID,
		ISBNs: []string{isbn}}
	c.FillFrom(b)
	if b.ISBN != "" && b.ISBN != isbn {
		c.ISBNs = append(c.ISBNs, b.ISBN)
	}
	for _, a := range b.Authors {
		if a.Role == metadata.RoleAuthor {
			c.Authors = append(c.Authors, a.Name)
		}
	}
	return []metadata.Candidate{c}, nil
}

func first(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

// GetBook implements metadata.Provider; the ID is the legacy ID of the book.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/book/show/" + id, Header: header("")})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, metadata.ErrNotFound
	}
	return parsePage(resp.Body, id, p.base)
}

// ref is a pointer into the Apollo cache.
type ref struct {
	Ref string `json:"__ref"`
}

type edge struct {
	Node ref    `json:"node"`
	Role string `json:"role"`
}

type apolloBook struct {
	LegacyID                  json.RawMessage `json:"legacyId"`
	Title                     string          `json:"title"`
	TitleComplete             string          `json:"titleComplete"`
	Description               json.RawMessage `json:"description"`
	ImageURL                  string          `json:"imageUrl"`
	WebURL                    string          `json:"webUrl"`
	PrimaryContributorEdge    *edge           `json:"primaryContributorEdge"`
	SecondaryContributorEdges []edge          `json:"secondaryContributorEdges"`
	BookSeries                []struct {
		UserPosition json.RawMessage `json:"userPosition"`
		Series       ref             `json:"series"`
	} `json:"bookSeries"`
	BookGenres []struct {
		Genre struct {
			Name string `json:"name"`
		} `json:"genre"`
	} `json:"bookGenres"`
	Details struct {
		NumPages        int    `json:"numPages"`
		PublicationTime *int64 `json:"publicationTime"`
		Publisher       string `json:"publisher"`
		ISBN            string `json:"isbn"`
		ISBN13          string `json:"isbn13"`
		Language        struct {
			Name string `json:"name"`
		} `json:"language"`
	} `json:"details"`
	Work ref `json:"work"`
}

// looseString reads a JSON string or number ("1", 1) as text.
func looseString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}

// parsePage reads a book page, the embedded Apollo data first, the schema.org data second.
func parsePage(body []byte, id, base string) (*metadata.BookMetadata, error) {
	doc, err := scrape.Parse(body)
	if err != nil {
		return nil, blocked("the book page is not readable HTML")
	}
	if b := fromApollo(doc, id); b != nil {
		return b, nil
	}
	if b := fromLDJSON(doc, id); b != nil {
		return b, nil
	}
	return nil, blocked("the book page has no data for this book (changed layout or consent wall)")
}

// apolloState returns the Apollo cache embedded in a book page, nil if there is none.
func apolloState(doc *html.Node) map[string]json.RawMessage {
	script := scrape.Find(doc, scrape.Tag("script"), scrape.ID("__NEXT_DATA__"))
	if script == nil || script.FirstChild == nil {
		return nil
	}
	var next struct {
		Props struct {
			PageProps struct {
				ApolloState map[string]json.RawMessage `json:"apolloState"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if json.Unmarshal([]byte(script.FirstChild.Data), &next) != nil {
		return nil
	}
	return next.Props.PageProps.ApolloState
}

func fromApollo(doc *html.Node, id string) *metadata.BookMetadata {
	state := apolloState(doc)
	if state == nil {
		return nil
	}
	var bk *apolloBook
	var raw map[string]json.RawMessage
	for key, v := range state {
		if !strings.HasPrefix(key, "Book:") {
			continue
		}
		var cand apolloBook
		if json.Unmarshal(v, &cand) != nil || looseString(cand.LegacyID) != id {
			continue
		}
		bk = &cand
		_ = json.Unmarshal(v, &raw)
		break
	}
	if bk == nil {
		return nil
	}
	title := stripSeries(bk.Title)
	if title == "" {
		title = stripSeries(bk.TitleComplete)
	}
	if title == "" {
		return nil
	}
	b := &metadata.BookMetadata{}
	b.ExternalID = id
	b.Title = title
	desc := looseString(bk.Description)
	if desc == "" { // description({"stripped":true}) is the plain text variant
		for k, v := range raw {
			if strings.HasPrefix(k, "description(") {
				desc = looseString(v)
			}
		}
	}
	b.Summary = metadata.PlainText(desc)

	contributor := func(e edge) {
		var c struct {
			Name string `json:"name"`
		}
		if v, ok := state[e.Node.Ref]; ok && json.Unmarshal(v, &c) == nil && strings.TrimSpace(c.Name) != "" {
			if role := role(e.Role); role != "" {
				b.Authors = append(b.Authors, metadata.Person{Name: strings.TrimSpace(c.Name), Role: role})
			}
		}
	}
	if bk.PrimaryContributorEdge != nil {
		e := *bk.PrimaryContributorEdge
		if e.Role == "" {
			e.Role = "Author"
		}
		contributor(e)
	}
	for _, e := range bk.SecondaryContributorEdges {
		contributor(e)
	}
	b.Authors = dedupePeople(b.Authors)

	if len(bk.BookSeries) > 0 { // the first is the real series, later ones are odd editions of it
		s := bk.BookSeries[0]
		var ser struct {
			Title string `json:"title"`
		}
		if v, ok := state[s.Series.Ref]; ok && json.Unmarshal(v, &ser) == nil {
			b.SeriesName = strings.TrimSpace(ser.Title)
			if n, ok := metadata.ParseNumber(looseString(s.UserPosition)); ok && b.SeriesName != "" {
				b.SeriesIndex = &n
			}
		}
	}
	for _, g := range bk.BookGenres {
		if n := strings.TrimSpace(g.Genre.Name); n != "" && !contains(b.Genres, n) && len(b.Genres) < maxGenres {
			b.Genres = append(b.Genres, n)
		}
	}
	if bk.ImageURL != "" {
		b.CoverURLs = []string{bk.ImageURL}
	}
	d := &bk.Details
	b.Publisher = strings.TrimSpace(d.Publisher)
	b.PageCount = d.NumPages
	b.Language = scrape.Language(d.Language.Name)
	if d.PublicationTime != nil && *d.PublicationTime > 0 {
		// Goodreads stores local midnight of some time zone; half a day on top gives the printed day
		// for zones from UTC-12 to UTC+12.
		b.ReleaseDate = time.UnixMilli(*d.PublicationTime).UTC().Add(12 * time.Hour).Format("2006-01-02")
		b.Year = scrape.YearOf(b.ReleaseDate)
	}
	if n := metadata.NormalizeISBN(d.ISBN13); n != "" {
		b.ISBN = n
	} else {
		b.ISBN = metadata.NormalizeISBN(d.ISBN)
	}
	if w, ok := state[bk.Work.Ref]; ok {
		var work struct {
			Details struct {
				OriginalTitle string `json:"originalTitle"`
			} `json:"details"`
		}
		if json.Unmarshal(w, &work) == nil {
			if ot := strings.TrimSpace(work.Details.OriginalTitle); ot != "" && !strings.EqualFold(ot, b.Title) {
				b.OriginalTitle = ot
			}
		}
	}
	u := bk.WebURL
	if u == "" {
		u = "https://www.goodreads.com/book/show/" + id
	}
	b.Links = []metadata.Link{{Name: "Goodreads", URL: u}}
	return b
}

// fromLDJSON reads the schema.org Book of the page.
func fromLDJSON(doc *html.Node, id string) *metadata.BookMetadata {
	for _, s := range scrape.FindAll(doc, scrape.Tag("script"), scrape.AttrIs("type", "application/ld+json")) {
		if s.FirstChild == nil {
			continue
		}
		var ld struct {
			Type     string          `json:"@type"`
			Name     string          `json:"name"`
			Image    string          `json:"image"`
			Pages    json.RawMessage `json:"numberOfPages"`
			Language json.RawMessage `json:"inLanguage"`
			ISBN     string          `json:"isbn"`
			Author   json.RawMessage `json:"author"`
		}
		if json.Unmarshal([]byte(s.FirstChild.Data), &ld) != nil || ld.Type != "Book" {
			continue
		}
		title := stripSeries(ld.Name)
		if title == "" {
			continue
		}
		b := &metadata.BookMetadata{}
		b.ExternalID = id
		b.Title = title
		if ld.Image != "" {
			b.CoverURLs = []string{ld.Image}
		}
		if n, err := strconv.Atoi(looseString(ld.Pages)); err == nil {
			b.PageCount = n
		}
		b.Language = scrape.Language(looseString(ld.Language))
		b.ISBN = metadata.NormalizeISBN(ld.ISBN)
		var authors []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(ld.Author, &authors) != nil {
			var one struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(ld.Author, &one) == nil {
				authors = append(authors, one)
			}
		}
		for _, a := range authors {
			if n := strings.TrimSpace(a.Name); n != "" {
				b.Authors = append(b.Authors, metadata.Person{Name: n, Role: metadata.RoleAuthor})
			}
		}
		b.Authors = dedupePeople(b.Authors)
		b.Links = []metadata.Link{{Name: "Goodreads", URL: "https://www.goodreads.com/book/show/" + id}}
		return b
	}
	return nil
}

var reSeriesSuffix = regexp.MustCompile(`\s*\([^()]*#\d+[^()]*\)\s*$`)

// stripSeries removes the "(Harry Potter, #1)" Goodreads appends to titles.
func stripSeries(t string) string { return strings.TrimSpace(reSeriesSuffix.ReplaceAllString(t, "")) }

// role maps the role words of Goodreads; "" for roles that are not credited (narrators, forewords).
func role(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "author", "":
		return metadata.RoleAuthor
	case "writer":
		return metadata.RoleWriter
	case "illustrator", "artist":
		return metadata.RoleArtist
	case "translator":
		return metadata.RoleTranslator
	case "editor":
		return metadata.RoleEditor
	case "cover design", "cover designer", "cover artist", "cover":
		return metadata.RoleCoverArtist
	}
	return ""
}

func dedupePeople(in []metadata.Person) []metadata.Person {
	var out []metadata.Person
	seen := map[string]bool{}
	for _, p := range in {
		if k := p.Name + "|" + p.Role; !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
