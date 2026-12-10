// Package isbndb is the metadata provider for ISBNdb (https://isbndb.com), a commercial database of
// books by ISBN. It needs a paid API key, sent in the Authorization header. The basic plan allows
// one request per second. Cover URLs in its answers are temporary links, so covers are best
// downloaded right away (the metadata job does).
package isbndb

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "isbndb"
	// DefaultBaseURL is the API of the basic plan (higher plans use other hosts).
	DefaultBaseURL = "https://api2.isbndb.com"

	maxResults = 10
	maxGenres  = 8
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "ISBNdb", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:        metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		RequiresCredentials: true, Paid: true,
		Description: "Commercial ISBN database with publishers, page counts and covers. Needs a paid API key.",
		KeyURL:      "https://isbndb.com/isbn-database",
		Rate:        metadata.Rate{PerSecond: 1, Burst: 1},
		CacheTTL:    30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		if strings.TrimSpace(env.Credentials) == "" {
			return nil, errors.New("isbndb: API key missing")
		}
		return New(env.Client, env.Credentials, DefaultBaseURL), nil
	}}
}

// Provider talks to the ISBNdb API.
type Provider struct {
	c    *metadata.Client
	key  string
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, key, baseURL string) *Provider {
	return &Provider{c: c, key: strings.TrimSpace(key), base: strings.TrimRight(baseURL, "/")}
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

type book struct {
	Title         string   `json:"title"`
	TitleLong     string   `json:"title_long"`
	ISBN          string   `json:"isbn"`
	ISBN13        string   `json:"isbn13"`
	Publisher     string   `json:"publisher"`
	Language      string   `json:"language"`
	DatePublished string   `json:"date_published"`
	Pages         int      `json:"pages"`
	Binding       string   `json:"binding"`
	Overview      string   `json:"overview"`
	Synopsis      string   `json:"synopsis"`
	Image         string   `json:"image"`
	ImageOriginal string   `json:"image_original"`
	Authors       []string `json:"authors"`
	Subjects      []string `json:"subjects"`
}

// get requests a path; the key travels in a header, which is neither cached nor logged.
func (p *Provider) get(ctx context.Context, path string, q url.Values, ttl time.Duration, out any) error {
	u := p.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: ttl, Header: http.Header{"Authorization": {p.key}}}, out)
}

func (p *Provider) lookup(ctx context.Context, isbn string) (*book, error) {
	var r struct {
		Book *book `json:"book"`
	}
	if err := p.get(ctx, "/book/"+isbn, nil, 0, &r); err != nil {
		return nil, err
	}
	if r.Book == nil {
		return nil, metadata.ErrNotFound
	}
	return r.Book, nil
}

// SearchBook implements metadata.Provider: an ISBN is looked up directly (the answer is the full
// record, which GetBook then finds in the cache), else the title is searched.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		b, err := p.lookup(ctx, isbn)
		switch {
		case err == nil:
			return []metadata.Candidate{candidate(b)}, nil
		case !errors.Is(err, metadata.ErrNotFound):
			return nil, err
		}
	}
	title := strings.TrimSpace(q.Title)
	if title == "" {
		return nil, nil
	}
	v := url.Values{}
	v.Set("column", "title")
	v.Set("page", "1")
	v.Set("pageSize", strconv.Itoa(maxResults))
	if l := metadata.LanguageCode(q.Language); l != "" {
		v.Set("language", l)
	}
	var r struct {
		Books []book `json:"books"`
	}
	if err := p.get(ctx, "/books/"+url.PathEscape(title), v, p.c.SearchTTL(), &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.Candidate
	for i := range r.Books {
		if c := candidate(&r.Books[i]); c.ExternalID != "" && c.Title != "" {
			out = append(out, c)
		}
	}
	return out, nil
}

func isbnOf(b *book) string {
	if n := metadata.NormalizeISBN(b.ISBN13); n != "" {
		return n
	}
	return metadata.NormalizeISBN(b.ISBN)
}

func candidate(b *book) metadata.Candidate {
	isbn := isbnOf(b)
	c := metadata.Candidate{Provider: ID, ExternalID: isbn, Title: strings.TrimSpace(b.Title), CoverURL: b.Image,
		Year: year(metadata.NormalizeDate(b.DatePublished)), Summary: metadata.Excerpt(summary(b), 300)}
	if isbn != "" {
		c.ISBNs = []string{isbn}
	}
	c.Publisher, c.Pages, c.Format = strings.TrimSpace(b.Publisher), b.Pages, strings.TrimSpace(b.Binding)
	c.Language = metadata.LanguageCode(b.Language)
	if c.Title == "" {
		c.Title = strings.TrimSpace(b.TitleLong)
	}
	for _, a := range b.Authors {
		if a = metadata.InvertName(a); a != "" {
			c.Authors = append(c.Authors, a)
		}
	}
	return c
}

func summary(b *book) string {
	if s := metadata.PlainText(b.Synopsis); s != "" {
		return s
	}
	return metadata.PlainText(b.Overview)
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	n, _ := strconv.Atoi(date[:4])
	return n
}

// GetBook implements metadata.Provider; the ID is the ISBN-13.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	isbn := metadata.NormalizeISBN(id)
	if isbn == "" {
		return nil, metadata.ErrNotFound
	}
	b, err := p.lookup(ctx, isbn)
	if err != nil {
		return nil, err
	}
	m := &metadata.BookMetadata{}
	m.ExternalID = isbnOf(b)
	if m.ExternalID == "" {
		m.ExternalID = isbn
	}
	m.ISBN = m.ExternalID
	m.Title = strings.TrimSpace(b.Title)
	if long := strings.TrimSpace(b.TitleLong); long != "" && long != m.Title {
		m.AltTitles = []string{long}
	}
	if m.Title == "" {
		m.Title, m.AltTitles = strings.TrimSpace(b.TitleLong), nil
	}
	for _, a := range b.Authors {
		if a = metadata.InvertName(a); a != "" {
			m.Authors = append(m.Authors, metadata.Person{Name: a, Role: metadata.RoleAuthor})
		}
	}
	m.Publisher = strings.TrimSpace(b.Publisher)
	m.ReleaseDate = metadata.NormalizeDate(b.DatePublished)
	m.Year = year(m.ReleaseDate)
	m.Language = metadata.LanguageCode(b.Language)
	m.PageCount = b.Pages
	m.Summary = summary(b)
	for _, s := range b.Subjects {
		if s = strings.TrimSpace(s); s != "" && len(m.Genres) < maxGenres && !contains(m.Genres, s) {
			m.Genres = append(m.Genres, s)
		}
	}
	for _, u := range []string{b.ImageOriginal, b.Image} {
		if u = strings.TrimSpace(u); u != "" && !contains(m.CoverURLs, u) {
			m.CoverURLs = append(m.CoverURLs, u)
		}
	}
	return m, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
