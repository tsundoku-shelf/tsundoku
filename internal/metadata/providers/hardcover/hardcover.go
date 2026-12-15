// Package hardcover is the metadata provider for Hardcover (https://hardcover.app), a social
// reading site with a GraphQL API that knows books, series, contributors and their roles. The API
// needs a token (free with an account, under Settings, API); it is rate limited to 60 requests a
// minute and the token is valid for a year. Hardcover's terms allow using the API for personal and
// non-commercial projects.
package hardcover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "hardcover"
	// DefaultBaseURL is the GraphQL endpoint.
	DefaultBaseURL = "https://api.hardcover.app/v1/graphql"

	maxResults = 10
	maxGenres  = 6
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Hardcover", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:        metadata.Capabilities{SeriesSearch: true, BookSearch: true, ISBNLookup: true, VolumeCovers: true},
		RequiresCredentials: true,
		Description:         "Books, series with volume order, contributors and genres. Needs a free API token.",
		KeyURL:              "https://hardcover.app/account/api",
		Rate:                metadata.Rate{PerSecond: 1, Burst: 1}, // the API allows 60 requests a minute
		CacheTTL:            30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		if token(env.Credentials) == "" {
			return nil, errors.New("hardcover: API token missing")
		}
		return New(env.Client, env.Credentials, DefaultBaseURL), nil
	}}
}

// token removes the "Bearer " that Hardcover's settings page shows in front of the token.
func token(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 7 && strings.EqualFold(s[:7], "bearer ") {
		s = strings.TrimSpace(s[7:])
	}
	return s
}

// Provider talks to the Hardcover GraphQL API.
type Provider struct {
	c     *metadata.Client
	token string
	base  string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, apiToken, baseURL string) *Provider {
	return &Provider{c: c, token: token(apiToken), base: baseURL}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// idString is an ID that is a string in search results and a number in queries.
type idString string

func (s *idString) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case string:
		*s = idString(v)
	case float64:
		*s = idString(strconv.FormatInt(int64(v), 10))
	default:
		*s = ""
	}
	return nil
}

// image is {"url": "..."}, a plain URL, or null.
type image string

func (i *image) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*i = image(s)
		return nil
	}
	var o struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(b, &o) == nil {
		*i = image(o.URL)
	}
	return nil
}

type graphqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// query runs a GraphQL query and decodes "data" into out. The token travels in a header, which is
// neither cached nor logged. GraphQL errors come with status 200; those about the token become auth
// errors, the rest cannot be fixed by retrying.
func (p *Provider) query(ctx context.Context, q string, vars map[string]any, ttl time.Duration, out any) error {
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		return err
	}
	resp, err := p.c.Do(ctx, metadata.Request{
		Method: http.MethodPost, URL: p.base, Body: body, TTL: ttl,
		Header: http.Header{"Authorization": {"Bearer " + p.token}, "Content-Type": {"application/json"}},
	})
	if err != nil {
		return err
	}
	if resp.Status == http.StatusNotFound {
		return metadata.ErrNotFound
	}
	var r graphqlResponse
	if err := json.NewDecoder(bytes.NewReader(resp.Body)).Decode(&r); err != nil {
		return fmt.Errorf("invalid JSON answer: %w", err)
	}
	if len(r.Errors) > 0 {
		msg := r.Errors[0].Message
		l := strings.ToLower(msg)
		if strings.Contains(l, "jwt") || strings.Contains(l, "unauthor") || strings.Contains(l, "token") || strings.Contains(l, "authenticat") {
			return &metadata.HTTPError{Status: http.StatusUnauthorized, URL: p.base, Body: msg}
		}
		return metadata.Permanent(fmt.Errorf("hardcover: %s", msg))
	}
	if len(r.Data) == 0 || string(r.Data) == "null" {
		return metadata.ErrNotFound
	}
	return json.Unmarshal(r.Data, out)
}

const searchQuery = `query Search($q: String!, $type: String!, $perPage: Int!) {
  search(query: $q, query_type: $type, per_page: $perPage, page: 1) { results }
}`

type searchHits struct {
	Search struct {
		Results struct {
			Hits []struct {
				Document json.RawMessage `json:"document"`
			} `json:"hits"`
		} `json:"results"`
	} `json:"search"`
}

type bookDoc struct {
	ID          idString `json:"id"`
	Title       string   `json:"title"`
	Slug        string   `json:"slug"`
	AuthorNames []string `json:"author_names"`
	ReleaseYear int      `json:"release_year"`
	Image       image    `json:"image"`
	ISBNs       []string `json:"isbns"`
	Description string   `json:"description"`
	Pages       int      `json:"pages"`
	SeriesNames []string `json:"series_names"`
	Featured    struct {
		Position *float64 `json:"position"`
		Series   struct {
			Name       string `json:"name"`
			BooksCount int    `json:"primary_books_count"`
		} `json:"series"`
	} `json:"featured_series"`
}

type seriesDoc struct {
	ID         idString `json:"id"`
	Name       string   `json:"name"`
	Slug       string   `json:"slug"`
	AuthorName string   `json:"author_name"`
	BooksCount int      `json:"primary_books_count"`
	BooksAll   int      `json:"books_count"`
	// Completed is only there if the search index has the flag; absent says nothing.
	Completed *bool `json:"is_completed"`
}

func (p *Provider) search(ctx context.Context, kind, text string) ([]json.RawMessage, error) {
	var r searchHits
	err := p.query(ctx, searchQuery, map[string]any{"q": text, "type": kind, "perPage": maxResults}, p.c.SearchTTL(), &r)
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []json.RawMessage
	for _, h := range r.Search.Results.Hits {
		out = append(out, h.Document)
	}
	return out, nil
}

func searchText(q metadata.Query, withAuthor bool) string {
	text := strings.TrimSpace(q.Title)
	if withAuthor && len(q.Authors) > 0 {
		text += " " + q.Authors[0]
	}
	return text
}

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	docs, err := p.search(ctx, "Series", searchText(q, false))
	if err != nil {
		return nil, err
	}
	var out []metadata.Candidate
	for _, raw := range docs {
		var d seriesDoc
		if json.Unmarshal(raw, &d) != nil || d.ID == "" || d.Name == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: string(d.ID), Title: d.Name}
		if c.SeriesCount = d.BooksCount; c.SeriesCount == 0 {
			c.SeriesCount = d.BooksAll
		}
		if d.AuthorName != "" {
			c.Authors = []string{d.AuthorName}
		}
		if d.Completed != nil {
			c.Status = metadata.StatusOngoing
			if *d.Completed {
				c.Status = metadata.StatusEnded
			}
		}
		if d.Slug != "" {
			c.URL = "https://hardcover.app/series/" + d.Slug
		}
		out = append(out, c)
	}
	return out, nil
}

const isbnQuery = `query ByISBN($isbn: String!) {
  editions(where: {isbn_13: {_eq: $isbn}}, limit: 5) {
    isbn_13
    book { id title slug release_year image { url } contributions { contribution author { name } } }
  }
}`

// SearchBook implements metadata.Provider: by ISBN (editions), else by title and first author.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		var r struct {
			Editions []struct {
				ISBN13 string `json:"isbn_13"`
				Book   struct {
					ID          idString  `json:"id"`
					Title       string    `json:"title"`
					Slug        string    `json:"slug"`
					ReleaseYear int       `json:"release_year"`
					Image       image     `json:"image"`
					Contribs    []contrib `json:"contributions"`
				} `json:"book"`
			} `json:"editions"`
		}
		err := p.query(ctx, isbnQuery, map[string]any{"isbn": isbn}, p.c.SearchTTL(), &r)
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
		var out []metadata.Candidate
		seen := map[idString]bool{}
		for _, e := range r.Editions {
			b := e.Book
			if b.ID == "" || b.Title == "" || seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			c := metadata.Candidate{Provider: ID, ExternalID: string(b.ID), Title: b.Title, Year: b.ReleaseYear,
				ISBNs: []string{isbn}, CoverURL: string(b.Image)}
			for _, a := range people(b.Contribs) {
				if a.Role == metadata.RoleAuthor {
					c.Authors = append(c.Authors, a.Name)
				}
			}
			if b.Slug != "" {
				c.URL = "https://hardcover.app/books/" + b.Slug
			}
			out = append(out, c)
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	var out []metadata.Candidate
	for _, withAuthor := range []bool{true, false} {
		docs, err := p.search(ctx, "Book", searchText(q, withAuthor))
		if err != nil {
			return nil, err
		}
		for _, raw := range docs {
			var d bookDoc
			if json.Unmarshal(raw, &d) != nil || d.ID == "" || d.Title == "" {
				continue
			}
			c := metadata.Candidate{Provider: ID, ExternalID: string(d.ID), Title: d.Title, Authors: d.AuthorNames,
				Year: d.ReleaseYear, CoverURL: string(d.Image), Summary: metadata.Excerpt(metadata.PlainText(d.Description), 300)}
			c.Pages = d.Pages
			if len(d.SeriesNames) > 0 {
				c.Series = d.SeriesNames[0]
			}
			if d.Featured.Series.Name != "" {
				c.Series, c.SeriesIndex, c.SeriesCount = d.Featured.Series.Name, d.Featured.Position, d.Featured.Series.BooksCount
			}
			for _, i := range d.ISBNs {
				if n := metadata.NormalizeISBN(i); n != "" && len(c.ISBNs) < 5 && !contains(c.ISBNs, n) {
					c.ISBNs = append(c.ISBNs, n)
				}
			}
			if d.Slug != "" {
				c.URL = "https://hardcover.app/books/" + d.Slug
			}
			out = append(out, c)
		}
		if len(out) > 0 || len(q.Authors) == 0 {
			break
		}
	}
	return out, nil
}

type contrib struct {
	Contribution *string `json:"contribution"`
	Author       struct {
		Name string `json:"name"`
	} `json:"author"`
}

// roles maps Hardcover's contribution labels (null means the author) to roles. Others, such as
// narrators or the writer of a foreword, are not credited.
var roles = map[string]string{
	"": metadata.RoleAuthor, "author": metadata.RoleAuthor, "writer": metadata.RoleWriter,
	"illustrator": metadata.RoleArtist, "artist": metadata.RoleArtist, "penciller": metadata.RolePenciller,
	"inker": metadata.RoleInker, "colorist": metadata.RoleColorist, "letterer": metadata.RoleLetterer,
	"cover artist": metadata.RoleCoverArtist, "cover designer": metadata.RoleCoverArtist,
	"translator": metadata.RoleTranslator, "editor": metadata.RoleEditor,
}

func people(cs []contrib) []metadata.Person {
	var out []metadata.Person
	seen := map[string]bool{}
	for _, c := range cs {
		name := strings.TrimSpace(c.Author.Name)
		label := ""
		if c.Contribution != nil {
			label = strings.ToLower(strings.TrimSpace(*c.Contribution))
		}
		role, ok := roles[label]
		if name == "" || !ok || seen[name+"|"+role] {
			continue
		}
		seen[name+"|"+role] = true
		out = append(out, metadata.Person{Name: name, Role: role})
	}
	return out
}

const bookQuery = `query Book($id: Int!) {
  books(where: {id: {_eq: $id}}, limit: 1) {
    id slug title subtitle description release_date release_year pages
    image { url }
    contributions { contribution author { name } }
    book_series { position series { id name } }
    cached_tags
    default_physical_edition { isbn_13 isbn_10 pages release_date publisher { name } language { code2 } }
    default_ebook_edition { isbn_13 isbn_10 pages release_date publisher { name } language { code2 } }
  }
}`

type edition struct {
	ISBN13    string `json:"isbn_13"`
	ISBN10    string `json:"isbn_10"`
	Pages     int    `json:"pages"`
	Release   string `json:"release_date"`
	Publisher *struct {
		Name string `json:"name"`
	} `json:"publisher"`
	Language *struct {
		Code2 string `json:"code2"`
	} `json:"language"`
}

var reNumericID = regexp.MustCompile(`^[0-9]{1,12}$`)

// GetBook implements metadata.Provider; the ID is Hardcover's book ID.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	n, err := strconv.Atoi(id)
	if err != nil || !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var r struct {
		Books []struct {
			ID          idString  `json:"id"`
			Slug        string    `json:"slug"`
			Title       string    `json:"title"`
			Subtitle    string    `json:"subtitle"`
			Description string    `json:"description"`
			ReleaseDate string    `json:"release_date"`
			ReleaseYear int       `json:"release_year"`
			Pages       int       `json:"pages"`
			Image       image     `json:"image"`
			Contribs    []contrib `json:"contributions"`
			BookSeries  []struct {
				Position *float64 `json:"position"`
				Series   *struct {
					ID   idString `json:"id"`
					Name string   `json:"name"`
				} `json:"series"`
			} `json:"book_series"`
			Tags map[string][]struct {
				Tag string `json:"tag"`
			} `json:"cached_tags"`
			Physical *edition `json:"default_physical_edition"`
			Ebook    *edition `json:"default_ebook_edition"`
		} `json:"books"`
	}
	if err := p.query(ctx, bookQuery, map[string]any{"id": n}, 0, &r); err != nil {
		return nil, err
	}
	if len(r.Books) == 0 {
		return nil, metadata.ErrNotFound
	}
	bk := r.Books[0]
	b := &metadata.BookMetadata{}
	b.ExternalID = string(bk.ID)
	b.Title = strings.TrimSpace(bk.Title)
	if s := strings.TrimSpace(bk.Subtitle); s != "" {
		b.AltTitles = []string{b.Title + ": " + s}
	}
	b.Summary = metadata.PlainText(bk.Description)
	b.ReleaseDate = metadata.NormalizeDate(bk.ReleaseDate)
	b.Year = bk.ReleaseYear
	if b.Year == 0 && len(b.ReleaseDate) >= 4 {
		b.Year, _ = strconv.Atoi(b.ReleaseDate[:4])
	}
	b.PageCount = bk.Pages
	b.Authors = people(bk.Contribs)
	if bk.Image != "" {
		b.CoverURLs = []string{string(bk.Image)}
	}
	for _, e := range []*edition{bk.Physical, bk.Ebook} {
		if e == nil {
			continue
		}
		if b.ISBN == "" {
			b.ISBN = metadata.NormalizeISBN(e.ISBN13)
			if b.ISBN == "" {
				b.ISBN = metadata.NormalizeISBN(e.ISBN10)
			}
		}
		if b.Publisher == "" && e.Publisher != nil {
			b.Publisher = strings.TrimSpace(e.Publisher.Name)
		}
		if b.Language == "" && e.Language != nil {
			b.Language = metadata.LanguageCode(e.Language.Code2)
		}
		if b.PageCount == 0 {
			b.PageCount = e.Pages
		}
	}
	for _, g := range bk.Tags["Genre"] {
		if g.Tag != "" && len(b.Genres) < maxGenres {
			b.Genres = append(b.Genres, g.Tag)
		}
	}
	for _, s := range bk.BookSeries {
		if s.Series != nil && s.Series.Name != "" {
			b.SeriesName, b.SeriesIndex = s.Series.Name, s.Position
			break
		}
	}
	if bk.Slug != "" {
		b.Links = []metadata.Link{{Name: "Hardcover", URL: "https://hardcover.app/books/" + bk.Slug}}
	}
	return b, nil
}

const seriesQuery = `query Series($id: Int!) {
  series(where: {id: {_eq: $id}}, limit: 1) {
    id name slug description is_completed books_count primary_books_count
    author { name }
    book_series(
      distinct_on: position
      order_by: [{position: asc}, {book: {users_count: desc}}]
      where: {book: {canonical_id: {_is_null: true}, is_partial_book: {_eq: false}}, compilation: {_eq: false}}
    ) {
      position
      book { id title release_date release_year pages cached_image compilation book_category_id contributions { contribution author { name } } }
    }
  }
}`

// categoryCollection is Hardcover's book_category_id of collections (box sets and the like).
const categoryCollection = 8

// volumeTitleQuery asks for the title of the most shelved edition of each volume in one language
// ($lang is the English language name, e.g. "German").
const volumeTitleQuery = `query VolumeTitles($ids: [Int!]!, $lang: String!) {
  books(where: {id: {_in: $ids}}) {
    id
    editions(where: {language: {language: {_eq: $lang}}}, order_by: {users_count: desc}, limit: 1) { title }
  }
}`

// languageNames maps ISO 639-1 codes to the English language names Hardcover uses.
var languageNames = map[string]string{
	"de": "German", "en": "English", "fr": "French", "es": "Spanish", "it": "Italian", "nl": "Dutch",
	"pl": "Polish", "pt": "Portuguese", "sv": "Swedish", "da": "Danish", "no": "Norwegian", "fi": "Finnish",
	"cs": "Czech", "hu": "Hungarian", "tr": "Turkish", "ja": "Japanese",
}

// localizeTitles replaces the titles of the volumes by those of their editions in the preferred
// language, where there is one. Any failure leaves the titles as they are.
func (p *Provider) localizeTitles(ctx context.Context, m *metadata.SeriesMetadata, ids []int) {
	code := metadata.LanguageFrom(ctx)
	name := languageNames[code]
	if name == "" || code == "en" || len(ids) == 0 {
		return
	}
	var r struct {
		Books []struct {
			ID       int `json:"id"`
			Editions []struct {
				Title string `json:"title"`
			} `json:"editions"`
		} `json:"books"`
	}
	if err := p.query(ctx, volumeTitleQuery, map[string]any{"ids": ids, "lang": name}, 0, &r); err != nil {
		return
	}
	titles := map[int]string{}
	for _, bk := range r.Books {
		if len(bk.Editions) > 0 {
			if t := strings.TrimSpace(bk.Editions[0].Title); t != "" {
				titles[bk.ID] = t
			}
		}
	}
	for i := range m.Volumes {
		if t := titles[ids[i]]; t != "" {
			m.Volumes[i].Title, m.Volumes[i].Language = t, code
		}
	}
}

const volumeISBNQuery = `query VolumeISBNs($ids: [Int!]!) {
  books(where: {id: {_in: $ids}}) { id default_physical_edition { isbn_13 isbn_10 } }
}`

// GetSeries implements metadata.Provider; the ID is Hardcover's series ID. The volumes come with
// position, title, date, pages and cover; their ISBNs take a second request (the API limits how
// deep a query may nest).
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	n, err := strconv.Atoi(id)
	if err != nil || !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var r struct {
		Series []struct {
			ID                idString `json:"id"`
			Name              string   `json:"name"`
			Slug              string   `json:"slug"`
			Description       string   `json:"description"`
			IsCompleted       *bool    `json:"is_completed"`
			BooksCount        int      `json:"books_count"`
			PrimaryBooksCount int      `json:"primary_books_count"`
			Author            *struct {
				Name string `json:"name"`
			} `json:"author"`
			BookSeries []struct {
				Position *float64 `json:"position"`
				Book     *struct {
					ID          int       `json:"id"`
					Title       string    `json:"title"`
					ReleaseDate string    `json:"release_date"`
					Pages       int       `json:"pages"`
					Image       image     `json:"cached_image"`
					Compilation bool      `json:"compilation"`
					CategoryID  int       `json:"book_category_id"`
					Contribs    []contrib `json:"contributions"`
				} `json:"book"`
			} `json:"book_series"`
		} `json:"series"`
	}
	if err := p.query(ctx, seriesQuery, map[string]any{"id": n}, 0, &r); err != nil {
		return nil, err
	}
	if len(r.Series) == 0 {
		return nil, metadata.ErrNotFound
	}
	s := r.Series[0]
	m := &metadata.SeriesMetadata{}
	m.ExternalID = string(s.ID)
	m.Title = strings.TrimSpace(s.Name)
	m.Summary = metadata.PlainText(s.Description)
	if s.Author != nil && strings.TrimSpace(s.Author.Name) != "" {
		m.Authors = []metadata.Person{{Name: strings.TrimSpace(s.Author.Name), Role: metadata.RoleAuthor}}
	}
	if s.IsCompleted != nil {
		m.Status = metadata.StatusOngoing
		if *s.IsCompleted {
			m.Status = metadata.StatusEnded
		}
	}
	var ids []int
	for _, bs := range s.BookSeries {
		if bs.Book == nil || bs.Position == nil || bs.Book.ID == 0 || bs.Book.Compilation || bs.Book.CategoryID == categoryCollection {
			continue
		}
		v := metadata.VolumeMetadata{Number: *bs.Position, Title: strings.TrimSpace(bs.Book.Title),
			ReleaseDate: metadata.NormalizeDate(bs.Book.ReleaseDate), PageCount: bs.Book.Pages, CoverURL: string(bs.Book.Image)}
		for _, pe := range people(bs.Book.Contribs) {
			if pe.Role == metadata.RoleAuthor || pe.Role == metadata.RoleWriter {
				v.Authors = append(v.Authors, pe.Name)
			}
		}
		m.Volumes = append(m.Volumes, v)
		ids = append(ids, bs.Book.ID)
		if len(m.CoverURLs) == 0 && v.CoverURL != "" {
			m.CoverURLs = []string{v.CoverURL}
		}
	}
	m.TotalVolumes = s.PrimaryBooksCount
	if m.TotalVolumes == 0 {
		m.TotalVolumes = len(m.Volumes)
	}
	if len(ids) > 0 {
		var b struct {
			Books []struct {
				ID       int      `json:"id"`
				Physical *edition `json:"default_physical_edition"`
			} `json:"books"`
		}
		if err := p.query(ctx, volumeISBNQuery, map[string]any{"ids": ids}, 0, &b); err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
		isbns := map[int]string{}
		for _, bk := range b.Books {
			if bk.Physical != nil {
				if i := metadata.NormalizeISBN(bk.Physical.ISBN13); i != "" {
					isbns[bk.ID] = i
				} else {
					isbns[bk.ID] = metadata.NormalizeISBN(bk.Physical.ISBN10)
				}
			}
		}
		for i := range m.Volumes {
			m.Volumes[i].ISBN = isbns[ids[i]]
		}
	}
	p.localizeTitles(ctx, m, ids)
	if s.Slug != "" {
		m.Links = []metadata.Link{{Name: "Hardcover", URL: "https://hardcover.app/series/" + s.Slug}}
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
