// Package applebooks is the metadata provider for Apple Books, through Apple's public iTunes Search
// API (https://itunes.apple.com/search, /lookup). It needs no key. It is used for covers (the
// artwork is served in any size, so the 100 px thumbnail address is turned into a large one) and
// for title, author and year to match against; it has no summaries on purpose.
//
// The API documents about 20 requests per minute; the provider keeps to one request per second.
//
// The test fixtures follow the documented JSON shape and were not captured live.
package applebooks

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "applebooks"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://itunes.apple.com"

	maxResults = 10
	// artworkSize is the edge length asked for; Apple scales down if the original is smaller.
	artworkSize = 1400
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Apple Books", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:   metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:    "Apple's public book store search: large covers, title, author and year. No summaries. No key needed.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 1, Burst: 1},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider talks to the iTunes Search API.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider {
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/")}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// SearchSeries implements metadata.Provider; the store has no series entries.
func (p *Provider) SearchSeries(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetSeries implements metadata.Provider.
func (p *Provider) GetSeries(context.Context, string) (*metadata.SeriesMetadata, error) {
	return nil, metadata.ErrUnsupported
}

type result struct {
	TrackID     int64    `json:"trackId"`
	TrackName   string   `json:"trackName"`
	ArtistName  string   `json:"artistName"`
	Artwork100  string   `json:"artworkUrl100"`
	ReleaseDate string   `json:"releaseDate"`
	ViewURL     string   `json:"trackViewUrl"`
	Kind        string   `json:"kind"`
	Genres      []string `json:"genres"`
}

type answer struct {
	Results []result `json:"results"`
}

// stores maps the language of a library to the store front; the store decides which editions exist.
var stores = map[string]string{"de": "de", "en": "us", "fr": "fr", "es": "es", "it": "it", "nl": "nl", "pt": "br", "ja": "jp"}

func country(lang string) string {
	if c := stores[metadata.LanguageCode(lang)]; c != "" {
		return c
	}
	return "de"
}

var reSize = regexp.MustCompile(`/\d+x\d+(bb|sr|cc)?\.(jpg|jpeg|png)$`)

// largeArtwork turns ".../100x100bb.jpg" into a large version; other addresses stay as they are.
func largeArtwork(u string) string {
	if !strings.HasPrefix(u, "https://") {
		return ""
	}
	size := strconv.Itoa(artworkSize)
	return reSize.ReplaceAllString(u, "/"+size+"x"+size+"bb.$2")
}

func (r result) candidate() (metadata.Candidate, bool) {
	if r.TrackID == 0 || strings.TrimSpace(r.TrackName) == "" {
		return metadata.Candidate{}, false
	}
	c := metadata.Candidate{Provider: ID, ExternalID: strconv.FormatInt(r.TrackID, 10), Title: strings.TrimSpace(r.TrackName),
		CoverURL: largeArtwork(r.Artwork100), Format: "E-Book"}
	if a := strings.TrimSpace(r.ArtistName); a != "" {
		c.Authors = []string{a}
	}
	if d := metadata.NormalizeDate(r.ReleaseDate); len(d) >= 4 {
		c.Year, _ = strconv.Atoi(d[:4])
	}
	if strings.HasPrefix(r.ViewURL, "https://") {
		c.URL = r.ViewURL
	}
	return c, true
}

func (p *Provider) get(ctx context.Context, path string, q url.Values, ttl time.Duration) ([]result, error) {
	var a answer
	if err := p.c.GetJSON(ctx, metadata.Request{URL: p.base + path + "?" + q.Encode(), TTL: ttl}, &a); err != nil {
		return nil, err
	}
	return a.Results, nil
}

// SearchBook implements metadata.Provider: by ISBN (lookup), else by title and first author.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	cc := country(q.Language)
	var rs []result
	var err error
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		rs, err = p.get(ctx, "/lookup", url.Values{"isbn": {isbn}, "country": {cc}}, p.c.SearchTTL())
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
	}
	if len(rs) == 0 {
		term := strings.TrimSpace(q.Title)
		if term == "" {
			return nil, nil
		}
		if len(q.Authors) > 0 {
			term += " " + q.Authors[0]
		}
		rs, err = p.get(ctx, "/search", url.Values{"term": {term}, "entity": {"ebook"}, "media": {"ebook"},
			"country": {cc}, "limit": {strconv.Itoa(maxResults)}}, p.c.SearchTTL())
		if err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				return nil, nil
			}
			return nil, err
		}
	}
	var out []metadata.Candidate
	for _, r := range rs {
		if c, ok := r.candidate(); ok {
			if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" && len(rs) == 1 {
				c.ISBNs = []string{isbn}
			}
			out = append(out, c)
		}
	}
	return out, nil
}

var reID = regexp.MustCompile(`^\d{1,18}$`)

// GetBook implements metadata.Provider; the ID is Apple's track ID.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	rs, err := p.get(ctx, "/lookup", url.Values{"id": {id}, "entity": {"ebook"}}, 0)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		c, ok := r.candidate()
		if !ok || c.ExternalID != id {
			continue
		}
		b := &metadata.BookMetadata{}
		b.ExternalID, b.Title, b.Year = id, c.Title, c.Year
		b.ReleaseDate = metadata.NormalizeDate(r.ReleaseDate)
		for _, a := range c.Authors {
			b.Authors = append(b.Authors, metadata.Person{Name: a, Role: metadata.RoleAuthor})
		}
		if c.CoverURL != "" {
			b.CoverURLs = []string{c.CoverURL}
		}
		if c.URL != "" {
			b.Links = []metadata.Link{{Name: "Apple Books", URL: c.URL}}
		}
		return b, nil
	}
	return nil, metadata.ErrNotFound
}
