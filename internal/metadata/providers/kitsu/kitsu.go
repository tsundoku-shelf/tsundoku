// Package kitsu is a banner-only provider for Kitsu (https://kitsu.app), an anime and manga database with a
// JSON:API that needs no key. Its "coverImage" is a wide picture, which Tsundoku uses as the series picture of a
// manga when AniList has none. The provider searches nothing else: it takes no part in matching or merging, it
// only answers metadata.BannerFinder.
//
// Kitsu asks for no key and publishes no hard rate limit; the default here is one request per second.
package kitsu

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "kitsu"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://kitsu.io/api/edge"

	maxResults  = 5
	listResults = 10   // entries for the manual choice
	maxQueries  = 3    // the title and up to two alternative titles
	minSimilar  = 0.97 // short of an exact match of the normalised titles: only spelling variants (romaji) pass
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Kitsu", MediaTypes: []metadata.MediaType{metadata.MediaManga},
		Capabilities:   metadata.Capabilities{Banner: true},
		Description:    "Manga database; used only for the wide series picture when AniList has none. No key needed.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 1, Burst: 2},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider talks to the Kitsu API.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider { return &Provider{c: c, base: baseURL} }

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

type image struct {
	Original string `json:"original"`
	Large    string `json:"large"`
}

type manga struct {
	ID         string `json:"id"`
	Attributes struct {
		CanonicalTitle    string            `json:"canonicalTitle"`
		Titles            map[string]string `json:"titles"`
		AbbreviatedTitles []string          `json:"abbreviatedTitles"`
		CoverImage        *image            `json:"coverImage"`
	} `json:"attributes"`
}

func (m manga) titles() []string {
	out := []string{m.Attributes.CanonicalTitle}
	for _, t := range m.Attributes.Titles {
		out = append(out, t)
	}
	return append(out, m.Attributes.AbbreviatedTitles...)
}

// banner is the wide picture: the original size, else the large one.
func (m manga) banner() string {
	if c := m.Attributes.CoverImage; c != nil {
		if c.Original != "" {
			return c.Original
		}
		return c.Large
	}
	return ""
}

// FindBanner implements metadata.BannerFinder: it looks the series up by its title (then by alternative titles) and
// returns the banner of the entry whose title is the same after normalising, or "" if there is none.
func (p *Provider) FindBanner(ctx context.Context, q metadata.Query) (string, error) {
	var titles []string
	for _, t := range append([]string{q.Title}, q.AltTitles...) {
		if t = strings.TrimSpace(t); t != "" && len(titles) < maxQueries && !contains(titles, t) {
			titles = append(titles, t)
		}
	}
	for _, t := range titles {
		var r struct {
			Data []manga `json:"data"`
		}
		u := p.base + "/manga?filter[text]=" + url.QueryEscape(t) + "&page[limit]=" + strconv.Itoa(maxResults) +
			"&fields[manga]=canonicalTitle,titles,abbreviatedTitles,coverImage"
		err := p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: p.c.SearchTTL(), Header: map[string][]string{"Accept": {"application/vnd.api+json"}}}, &r)
		if err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				continue
			}
			return "", err
		}
		if u := pick(r.Data, append([]string{q.Title}, q.AltTitles...)); u != "" {
			return u, nil
		}
	}
	return "", nil
}

// ListBanners implements metadata.BannerLister: the pictures of the entries Kitsu finds for the title, best hit first.
func (p *Provider) ListBanners(ctx context.Context, q metadata.Query) ([]metadata.BannerHit, error) {
	t := strings.TrimSpace(q.Title)
	if t == "" {
		return nil, nil
	}
	var r struct {
		Data []manga `json:"data"`
	}
	u := p.base + "/manga?filter[text]=" + url.QueryEscape(t) + "&page[limit]=" + strconv.Itoa(listResults) +
		"&fields[manga]=canonicalTitle,titles,abbreviatedTitles,coverImage"
	err := p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: p.c.SearchTTL(), Header: map[string][]string{"Accept": {"application/vnd.api+json"}}}, &r)
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.BannerHit
	for _, m := range r.Data {
		if b := m.banner(); b != "" {
			title := m.Attributes.CanonicalTitle
			if title == "" {
				title = t
			}
			out = append(out, metadata.BannerHit{ExternalID: m.ID, Title: title, URL: b})
		}
	}
	return out, nil
}

// pick returns the banner of the entry that has one of the wanted titles: the same after normalising, else a very
// similar one.
func pick(list []manga, want []string) string {
	norm := map[string]bool{}
	for _, w := range want {
		if n := metadata.NormalizeTitle(w); n != "" {
			norm[n] = true
		}
	}
	best, bestScore := "", 0.0
	for _, m := range list {
		u := m.banner()
		if u == "" {
			continue
		}
		for _, t := range m.titles() {
			if norm[metadata.NormalizeTitle(t)] && t != "" {
				return u
			}
			for _, w := range want {
				if s := metadata.TitleSimilarity(w, t); s >= minSimilar && s > bestScore {
					best, bestScore = u, s
				}
			}
		}
	}
	return best
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// SearchSeries implements metadata.Provider: Kitsu only offers pictures.
func (p *Provider) SearchSeries(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetSeries implements metadata.Provider.
func (p *Provider) GetSeries(context.Context, string) (*metadata.SeriesMetadata, error) {
	return nil, metadata.ErrUnsupported
}

// SearchBook implements metadata.Provider.
func (p *Provider) SearchBook(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetBook implements metadata.Provider.
func (p *Provider) GetBook(context.Context, string) (*metadata.BookMetadata, error) {
	return nil, metadata.ErrUnsupported
}
