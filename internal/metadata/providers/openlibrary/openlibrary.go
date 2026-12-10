// Package openlibrary is the metadata provider for Open Library (https://openlibrary.org), the open,
// editable library catalogue of the Internet Archive. It needs no key; its data is public domain
// (CC0) and its covers are free to use. Open Library asks API users to identify themselves with a
// User-Agent (the client does) and to keep to about one request per second.
package openlibrary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "openlibrary"
	// DefaultBaseURL is the API; DefaultCoverURL serves the covers.
	DefaultBaseURL  = "https://openlibrary.org"
	DefaultCoverURL = "https://covers.openlibrary.org"

	maxResults = 10
	maxAuthors = 4
	maxGenres  = 10
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Open Library", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:   metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:    "Open, community-edited catalogue of books with covers. No key needed.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 1, Burst: 1},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL, DefaultCoverURL), nil
	}}
}

// Provider talks to Open Library.
type Provider struct {
	c           *metadata.Client
	base, cover string
}

// New creates the provider; the URLs can point to a test server.
func New(c *metadata.Client, baseURL, coverURL string) *Provider {
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/"), cover: strings.TrimRight(coverURL, "/")}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// SearchSeries implements metadata.Provider; Open Library has no series entries.
func (p *Provider) SearchSeries(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetSeries implements metadata.Provider.
func (p *Provider) GetSeries(context.Context, string) (*metadata.SeriesMetadata, error) {
	return nil, metadata.ErrUnsupported
}

type ref struct {
	Key string `json:"key"`
}

// text is a string or {"type": "/type/text", "value": "..."}.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = text(s)
		return nil
	}
	var o struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		*t = ""
		return nil // an odd description is not worth failing for
	}
	*t = text(o.Value)
	return nil
}

type edition struct {
	Key         string              `json:"key"`
	Title       string              `json:"title"`
	Subtitle    string              `json:"subtitle"`
	Authors     []ref               `json:"authors"`
	Works       []ref               `json:"works"`
	Publishers  []string            `json:"publishers"`
	PublishDate string              `json:"publish_date"`
	ISBN13      []string            `json:"isbn_13"`
	ISBN10      []string            `json:"isbn_10"`
	Pages       int                 `json:"number_of_pages"`
	Covers      []int               `json:"covers"`
	Languages   []ref               `json:"languages"`
	Series      []string            `json:"series"`
	Description text                `json:"description"`
	Identifiers map[string][]string `json:"identifiers"`
	Subjects    []string            `json:"subjects"`
	OtherTitles []string            `json:"other_titles"`
}

type work struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Description text     `json:"description"`
	Subjects    []string `json:"subjects"`
	Covers      []int    `json:"covers"`
	FirstDate   string   `json:"first_publish_date"`
	Authors     []struct {
		Author ref `json:"author"`
	} `json:"authors"`
}

type searchDoc struct {
	Key          string   `json:"key"`
	Title        string   `json:"title"`
	AuthorName   []string `json:"author_name"`
	FirstYear    int      `json:"first_publish_year"`
	CoverID      int      `json:"cover_i"`
	ISBN         []string `json:"isbn"`
	CoverEdition string   `json:"cover_edition_key"`
	EditionKeys  []string `json:"edition_key"`
	Language     []string `json:"language"`
}

type searchResult struct {
	Docs []searchDoc `json:"docs"`
}

// editionID decides what GetBook should fetch for a search hit: an edition (with ISBN, publisher and
// page count) or, if no edition can be told to fit, the work. A hit is a work, and the search result
// only lists its editions and the languages they are in, not which edition has which language or ISBN,
// so edition_key[0] may well be a Polish edition of a book the library has in German. An edition is
// therefore only chosen when that cannot go wrong:
//   - all editions are in one language, and it is the library's language if that is known, and
//   - if an ISBN is searched for, there is only one edition (else we could not tell which one it is).
//
// Otherwise the work is used; its title, summary, authors and covers are language independent. This
// costs no extra request. (An ISBN itself is looked up directly, before the search.)
func editionID(d *searchDoc, q metadata.Query) string {
	work := idOf(d.Key)
	langs := map[string]bool{}
	for _, l := range d.Language {
		if c := metadata.LanguageCode(l); c != "" {
			langs[c] = true
		}
	}
	want := metadata.LanguageCode(q.Language)
	if len(langs) > 1 || (want != "" && !langs[want]) {
		return work
	}
	if n := metadata.NormalizeISBN(q.ISBN); n != "" && len(d.EditionKeys) > 1 {
		for _, i := range d.ISBN {
			if metadata.NormalizeISBN(i) == n {
				return work
			}
		}
	}
	switch {
	case reID.MatchString(d.CoverEdition):
		return d.CoverEdition
	case len(d.EditionKeys) > 0 && reID.MatchString(d.EditionKeys[0]):
		return d.EditionKeys[0]
	}
	return work
}

var reID = regexp.MustCompile(`^OL\d+[MWA]$`)

// idOf returns "OL123M" from "/books/OL123M".
func idOf(key string) string { return key[strings.LastIndexByte(key, '/')+1:] }

func (p *Provider) get(ctx context.Context, path string, q url.Values, ttl time.Duration, out any) error {
	u := p.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: ttl}, out)
}

func (p *Provider) coverID(id int) string {
	return fmt.Sprintf("%s/b/id/%d-L.jpg?default=false", p.cover, id)
}

// SearchBook implements metadata.Provider. An ISBN is looked up directly; otherwise the title (and
// the first author) is searched, and without a result again by title alone.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		var e edition
		err := p.get(ctx, "/isbn/"+isbn+".json", nil, p.c.SearchTTL(), &e)
		if err == nil && e.Key != "" {
			c := metadata.Candidate{Provider: ID, ExternalID: idOf(e.Key), Title: e.Title, ISBNs: []string{isbn},
				Year: atoi(metadata.NormalizeDate(e.PublishDate)), URL: p.base + e.Key, Pages: e.Pages}
			if len(e.Publishers) > 0 {
				c.Publisher = e.Publishers[0]
			}
			if len(e.Series) > 0 {
				c.Series = e.Series[0]
			}
			if len(e.Languages) == 1 {
				c.Language = metadata.LanguageCode(idOf(e.Languages[0].Key))
			}
			if id := firstCover(e.Covers); id > 0 {
				c.CoverURL = p.coverID(id)
			} else {
				// The edition lists no cover, but a picture may still be filed under the ISBN.
				c.CoverURL = p.cover + "/b/isbn/" + isbn + "-L.jpg?default=false"
			}
			return []metadata.Candidate{c}, nil
		}
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
	}
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	author := ""
	if len(q.Authors) > 0 {
		author = q.Authors[0]
	}
	for _, a := range []string{author, ""} {
		out, err := p.search(ctx, q, a)
		if err != nil || len(out) > 0 || a == "" {
			return out, err
		}
	}
	return nil, nil
}

func (p *Provider) search(ctx context.Context, q metadata.Query, author string) ([]metadata.Candidate, error) {
	v := url.Values{}
	v.Set("title", q.Title)
	if author != "" {
		v.Set("author", author)
	}
	if l := metadata.LanguageCode(q.Language); l != "" {
		v.Set("lang", l)
	}
	v.Set("limit", strconv.Itoa(maxResults))
	v.Set("fields", "key,title,author_name,first_publish_year,cover_i,isbn,cover_edition_key,edition_key,language")
	var r searchResult
	if err := p.get(ctx, "/search.json", v, p.c.SearchTTL(), &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.Candidate
	for i := range r.Docs {
		d := r.Docs[i]
		if d.Key == "" || d.Title == "" {
			continue
		}
		id := editionID(&d, q)
		c := metadata.Candidate{Provider: ID, ExternalID: id, Title: d.Title, Authors: d.AuthorName, Year: d.FirstYear, URL: p.base + d.Key}
		if len(d.Language) == 1 {
			c.Language = metadata.LanguageCode(d.Language[0])
		}
		for _, isbn := range d.ISBN {
			if n := metadata.NormalizeISBN(isbn); n != "" && len(c.ISBNs) < 5 && !contains(c.ISBNs, n) {
				c.ISBNs = append(c.ISBNs, n)
			}
		}
		if d.CoverID > 0 {
			c.CoverURL = p.coverID(d.CoverID)
		}
		out = append(out, c)
	}
	return out, nil
}

// GetBook implements metadata.Provider. The ID is an edition ("OL7353617M") or a work ("OL45804W").
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reID.MatchString(id) || strings.HasSuffix(id, "A") {
		return nil, metadata.ErrNotFound
	}
	var ed edition
	var w work
	haveWork := false
	if strings.HasSuffix(id, "M") {
		if err := p.get(ctx, "/books/"+id+".json", nil, 0, &ed); err != nil {
			return nil, err
		}
		if len(ed.Works) > 0 && reID.MatchString(idOf(ed.Works[0].Key)) {
			err := p.get(ctx, "/works/"+idOf(ed.Works[0].Key)+".json", nil, 0, &w)
			if err != nil && !errors.Is(err, metadata.ErrNotFound) {
				return nil, err
			}
			haveWork = err == nil
		}
	} else {
		if err := p.get(ctx, "/works/"+id+".json", nil, 0, &w); err != nil {
			return nil, err
		}
		haveWork = true
		ed.Title = w.Title
	}

	b := &metadata.BookMetadata{}
	b.ExternalID = id
	b.Title = strings.TrimSpace(ed.Title)
	if ed.Subtitle != "" {
		b.AltTitles = append(b.AltTitles, b.Title+": "+ed.Subtitle)
	}
	if haveWork && w.Title != "" && w.Title != ed.Title {
		b.AltTitles = append(b.AltTitles, w.Title)
	}
	b.AltTitles = append(b.AltTitles, ed.OtherTitles...)
	b.Summary = description(string(ed.Description))
	if b.Summary == "" {
		b.Summary = description(string(w.Description))
	}
	if len(ed.Publishers) > 0 {
		b.Publisher = strings.TrimSpace(ed.Publishers[0])
	}
	b.ReleaseDate = metadata.NormalizeDate(ed.PublishDate)
	if !strings.HasSuffix(id, "M") {
		b.ReleaseDate = metadata.NormalizeDate(w.FirstDate)
	}
	b.Year = atoi(b.ReleaseDate)
	if len(ed.Languages) > 0 {
		b.Language = metadata.LanguageCode(ed.Languages[0].Key)
	}
	b.Genres = genres(append(append([]string{}, w.Subjects...), ed.Subjects...))
	b.PageCount = ed.Pages
	for _, list := range [][]string{ed.ISBN13, ed.ISBN10} {
		for _, i := range list {
			if n := metadata.NormalizeISBN(i); n != "" && b.ISBN == "" {
				b.ISBN = n
			}
		}
	}
	if len(ed.Series) > 0 {
		name, idx := metadata.ParseSeriesStatement(ed.Series[0])
		b.SeriesName, b.SeriesIndex = name, idx
	}
	for _, c := range append(append([]int{}, ed.Covers...), w.Covers...) {
		if c > 0 {
			if u := p.coverID(c); !contains(b.CoverURLs, u) {
				b.CoverURLs = append(b.CoverURLs, u)
			}
		}
	}
	if len(b.CoverURLs) == 0 && b.ISBN != "" {
		b.CoverURLs = []string{p.cover + "/b/isbn/" + b.ISBN + "-L.jpg?default=false"}
	}
	b.Links = []metadata.Link{{Name: "Open Library", URL: p.base + "/" + map[bool]string{true: "books", false: "works"}[strings.HasSuffix(id, "M")] + "/" + id}}
	if gr := ed.Identifiers["goodreads"]; len(gr) > 0 && gr[0] != "" {
		b.ExternalIDs = map[string]string{"goodreads": gr[0]}
	}

	// Authors of the edition, else of the work. The records only hold keys, so every name costs a
	// request; they are cached with the rest.
	var keys []string
	for _, a := range ed.Authors {
		keys = append(keys, a.Key)
	}
	if len(keys) == 0 {
		for _, a := range w.Authors {
			keys = append(keys, a.Author.Key)
		}
	}
	for _, k := range keys {
		if len(b.Authors) >= maxAuthors {
			break
		}
		aid := idOf(k)
		if !reID.MatchString(aid) {
			continue
		}
		var a struct {
			Name string `json:"name"`
		}
		if err := p.get(ctx, "/authors/"+aid+".json", nil, 0, &a); err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if n := strings.TrimSpace(a.Name); n != "" {
			b.Authors = append(b.Authors, metadata.Person{Name: n, Role: metadata.RoleAuthor})
		}
	}
	return b, nil
}

// description tidies a description: Open Library appends "----------" followed by source notes and
// the like, which is not part of the text.
func description(s string) string {
	if i := strings.Index(s, "\n---"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "---") {
		return ""
	}
	return metadata.PlainText(s)
}

var junkSubjects = []string{"accessible book", "protected daisy", "in library", "large type books", "lending library",
	"overdrive", "internet archive wishlist", "reading level", "open library", "nyt:", "award:"}

// genres keeps the subjects that name a genre or topic and drops catalogue bookkeeping.
func genres(subjects []string) []string {
	var out []string
subject:
	for _, s := range subjects {
		l := strings.ToLower(strings.TrimSpace(s))
		if l == "" || len(l) > 40 || strings.Contains(l, ":") && !strings.Contains(l, " ") {
			continue
		}
		for _, j := range junkSubjects {
			if strings.Contains(l, j) {
				continue subject
			}
		}
		if contains(out, strings.TrimSpace(s)) {
			continue
		}
		out = append(out, strings.TrimSpace(s))
		if len(out) == maxGenres {
			break
		}
	}
	return out
}

func firstCover(ids []int) int {
	for _, i := range ids {
		if i > 0 {
			return i
		}
	}
	return 0
}

func atoi(s string) int {
	if len(s) < 4 {
		return 0
	}
	n, _ := strconv.Atoi(s[:4])
	return n
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
