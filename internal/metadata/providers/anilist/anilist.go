// Package anilist is the metadata provider for AniList (https://anilist.co), a manga and anime
// database with a GraphQL API that needs no key. It knows series only: titles in several scripts,
// description, status, genres, tags, staff and a cover, but nothing per volume.
//
// The API nominally allows 90 requests a minute, currently degraded to 30; the default here is
// one request every two seconds. AniList's terms allow non-commercial use of the API.
package anilist

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "anilist"
	// DefaultBaseURL is the GraphQL endpoint.
	DefaultBaseURL = "https://graphql.anilist.co"

	maxResults = 10
	maxTags    = 15
	minTagRank = 60 // tags the community rates lower than this are noise
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "AniList", MediaTypes: []metadata.MediaType{metadata.MediaManga},
		Capabilities:   metadata.Capabilities{SeriesSearch: true},
		Description:    "Manga database with titles in several scripts, summaries, genres, tags and staff. No key needed; non-commercial use.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 0.5, Burst: 2},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider talks to the AniList GraphQL API.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider { return &Provider{c: c, base: baseURL} }

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

type graphqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
		Status  int    `json:"status"`
	} `json:"errors"`
}

// query runs a GraphQL query and decodes "data" into out. AniList answers a missing entry with
// status 404 and an error list; those become ErrNotFound.
func (p *Provider) query(ctx context.Context, q string, vars map[string]any, ttl time.Duration, out any) error {
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		return err
	}
	resp, err := p.c.Do(ctx, metadata.Request{
		Method: http.MethodPost, URL: p.base, Body: body, TTL: ttl,
		Header: http.Header{"Content-Type": {"application/json"}},
	})
	if err != nil {
		return err
	}
	var r graphqlResponse
	if err := json.NewDecoder(bytes.NewReader(resp.Body)).Decode(&r); err != nil {
		if resp.Status == http.StatusNotFound {
			return metadata.ErrNotFound
		}
		return fmt.Errorf("invalid JSON answer: %w", err)
	}
	if len(r.Errors) > 0 {
		if resp.Status == http.StatusNotFound || r.Errors[0].Status == http.StatusNotFound {
			return metadata.ErrNotFound
		}
		return metadata.Permanent(fmt.Errorf("anilist: %s", r.Errors[0].Message))
	}
	if len(r.Data) == 0 || string(r.Data) == "null" {
		return metadata.ErrNotFound
	}
	return json.Unmarshal(r.Data, out)
}

type titles struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

type staffEdge struct {
	Role string `json:"role"`
	Node struct {
		Name struct {
			Full string `json:"full"`
		} `json:"name"`
	} `json:"node"`
}

type media struct {
	ID          int      `json:"id"`
	IDMal       int      `json:"idMal"`
	Title       titles   `json:"title"`
	Synonyms    []string `json:"synonyms"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Format      string   `json:"format"`
	StartDate   struct {
		Year, Month, Day int
	} `json:"startDate"`
	Volumes   *int     `json:"volumes"` // null while a series is releasing
	Genres    []string `json:"genres"`
	IsAdult   bool     `json:"isAdult"`
	SiteURL   string   `json:"siteUrl"`
	Banner    string   `json:"bannerImage"`
	CoverURLs struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	Tags []struct {
		Name    string `json:"name"`
		Rank    int    `json:"rank"`
		Spoiler bool   `json:"isMediaSpoiler"`
		General bool   `json:"isGeneralSpoiler"`
	} `json:"tags"`
	Staff struct {
		Edges []staffEdge `json:"edges"`
	} `json:"staff"`
	Relations struct {
		Edges []relationEdge `json:"edges"`
	} `json:"relations"`
}

type relationEdge struct {
	RelationType string `json:"relationType"`
	Node         struct {
		ID     int    `json:"id"`
		Type   string `json:"type"`
		Format string `json:"format"`
		Title  titles `json:"title"`
		Banner string `json:"bannerImage"`
	} `json:"node"`
}

const (
	maxBanners = 10
	// relationsFragment selects the related entries; most manga have no bannerImage of their own, the anime adaptations do.
	relationsFragment = `relations { edges { relationType node { id type format title { romaji english native } bannerImage } } }`
)

// relatedBanners returns the banners of the related entries, best first: adaptations before other relations, the
// main TV series before movies and OVAs, then the order of the relation kinds.
func relatedBanners(m media) []metadata.BannerHit {
	rank := map[string]int{"ADAPTATION": 0, "ALTERNATIVE": 1, "SOURCE": 2, "PARENT": 3, "SEQUEL": 4, "PREQUEL": 5}
	type cand struct {
		hit              metadata.BannerHit
		adapt, tv, order int
	}
	var cs []cand
	for _, e := range m.Relations.Edges {
		r, ok := rank[e.RelationType]
		if !ok || e.Node.ID == 0 || e.Node.Banner == "" || (e.Node.Type != "ANIME" && e.Node.Type != "MANGA") {
			continue
		}
		title, _, _ := names(media{Title: e.Node.Title})
		if title == "" {
			title = strconv.Itoa(e.Node.ID)
		}
		kind := "Manga"
		if e.Node.Type == "ANIME" {
			kind = "Anime"
		}
		if f := formatLabel(e.Node.Format); f != "" {
			kind += ", " + f
		}
		c := cand{hit: metadata.BannerHit{ExternalID: strconv.Itoa(e.Node.ID), Title: title + " (" + kind + ")", URL: e.Node.Banner}, order: r}
		if e.RelationType != "ADAPTATION" {
			c.adapt = 1
		}
		if e.Node.Format != "TV" {
			c.tv = 1
		}
		cs = append(cs, c)
	}
	slices.SortStableFunc(cs, func(a, b cand) int {
		return cmp.Or(cmp.Compare(a.adapt, b.adapt), cmp.Compare(a.tv, b.tv), cmp.Compare(a.order, b.order))
	})
	out := make([]metadata.BannerHit, len(cs))
	for i, c := range cs {
		out[i] = c.hit
	}
	return out
}

func formatLabel(f string) string {
	switch f {
	case "":
		return ""
	case "TV_SHORT":
		return "TV Short"
	case "MOVIE", "SPECIAL", "MUSIC", "NOVEL", "MANGA", "ONE_SHOT":
		return map[string]string{"MOVIE": "Movie", "SPECIAL": "Special", "MUSIC": "Music", "NOVEL": "Novel", "MANGA": "Manga", "ONE_SHOT": "One-Shot"}[f]
	}
	return f // TV, OVA, ONA
}

// bannerHits lists the banners that belong to an entry: its own, then the related ones, without repeated pictures.
func bannerHits(m media, matched bool) []metadata.BannerHit {
	var out []metadata.BannerHit
	if title, _, _ := names(m); m.ID != 0 && m.Banner != "" {
		out = append(out, metadata.BannerHit{ExternalID: strconv.Itoa(m.ID), Title: title, URL: m.Banner, Matched: matched})
	}
	for _, h := range relatedBanners(m) {
		h.Matched = matched
		out = append(out, h)
	}
	return out
}

const searchQuery = `query ($search: String!, $perPage: Int!) {
  Page(page: 1, perPage: $perPage) {
    media(search: $search, type: MANGA, format_in: [MANGA, ONE_SHOT], sort: SEARCH_MATCH) {
      id title { romaji english native } synonyms startDate { year } siteUrl format volumes status
      coverImage { large }
      staff(perPage: 4, sort: RELEVANCE) { edges { role node { name { full } } } }
    }
  }
}`

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	var r struct {
		Page struct {
			Media []media `json:"media"`
		} `json:"Page"`
	}
	err := p.query(ctx, searchQuery, map[string]any{"search": strings.TrimSpace(q.Title), "perPage": maxResults}, p.c.SearchTTL(), &r)
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.Candidate
	for _, m := range r.Page.Media {
		title, alts, _ := names(m)
		if m.ID == 0 || title == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.Itoa(m.ID), Title: title, AltTitles: alts,
			Year: m.StartDate.Year, CoverURL: m.CoverURLs.Large, URL: m.SiteURL}
		if m.Volumes != nil {
			c.SeriesCount = *m.Volumes
		}
		c.Status = status(m.Status)
		c.Format = map[string]string{"MANGA": "Manga", "ONE_SHOT": "One-Shot"}[m.Format]
		for _, pp := range people(m.Staff.Edges) {
			if pp.Role == metadata.RoleWriter || pp.Role == metadata.RoleAuthor {
				c.Authors = append(c.Authors, pp.Name)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

const bannersQuery = `query ($search: String!, $perPage: Int!) {
  Page(page: 1, perPage: $perPage) {
    media(search: $search, type: MANGA, format_in: [MANGA, ONE_SHOT], sort: SEARCH_MATCH) {
      id title { romaji english native } bannerImage
      ` + relationsFragment + `
    }
  }
}`

const bannersByIDQuery = `query ($id: Int!) {
  Media(id: $id, type: MANGA) {
    id title { romaji english native } bannerImage
    ` + relationsFragment + `
  }
}`

// ListBanners implements metadata.BannerLister: the banners of the entry the series is matched with (q.ExternalID)
// first, then those of the entries the title finds (the next title is tried if one finds nothing). An entry
// offers its own bannerImage and, as most manga have none, the banners of its related anime and manga.
func (p *Provider) ListBanners(ctx context.Context, q metadata.Query) ([]metadata.BannerHit, error) {
	var out []metadata.BannerHit
	add := func(hits []metadata.BannerHit) {
		for _, h := range hits {
			if len(out) < maxBanners && !slices.ContainsFunc(out, func(o metadata.BannerHit) bool { return o.URL == h.URL }) {
				out = append(out, h)
			}
		}
	}
	if id, err := strconv.Atoi(q.ExternalID); err == nil && id > 0 {
		var r struct {
			Media *media `json:"Media"`
		}
		err := p.query(ctx, bannersByIDQuery, map[string]any{"id": id}, p.c.SearchTTL(), &r)
		switch {
		case err == nil && r.Media != nil:
			add(bannerHits(*r.Media, true))
		case err != nil && !errors.Is(err, metadata.ErrNotFound):
			return nil, err
		}
	}
	titles := []string{}
	for _, t := range append([]string{q.Title}, q.AltTitles...) {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(titles, t) {
			titles = append(titles, t)
		}
	}
	if len(titles) > 3 {
		titles = titles[:3]
	}
	for _, title := range titles {
		var r struct {
			Page struct {
				Media []media `json:"media"`
			} `json:"Page"`
		}
		err := p.query(ctx, bannersQuery, map[string]any{"search": title, "perPage": maxResults}, p.c.SearchTTL(), &r)
		if err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				continue
			}
			return out, err
		}
		before := len(out)
		for _, m := range r.Page.Media {
			add(bannerHits(m, false))
		}
		if len(out) > before {
			break
		}
	}
	return out, nil
}

// names returns the display title (English if there is one, else romaji), the other titles and the
// original title (native script).
func names(m media) (title string, alts []string, original string) {
	title = strings.TrimSpace(m.Title.English)
	if title == "" {
		title = strings.TrimSpace(m.Title.Romaji)
	}
	if title == "" {
		title = strings.TrimSpace(m.Title.Native)
	}
	original = strings.TrimSpace(m.Title.Native)
	for _, t := range append([]string{m.Title.Romaji, m.Title.English, m.Title.Native}, m.Synonyms...) {
		if t = strings.TrimSpace(t); t != "" && t != title && !slices.Contains(alts, t) {
			alts = append(alts, t)
		}
	}
	return title, alts, original
}

// roleTokens maps the words in AniList's staff role ("Story & Art", "Story (Ch. 1-10)") to roles.
var roleTokens = map[string][]string{
	"story": {metadata.RoleWriter}, "art": {metadata.RoleArtist}, "illustration": {metadata.RoleArtist},
	"original creator": {metadata.RoleAuthor}, "original story": {metadata.RoleAuthor},
}

func people(edges []staffEdge) []metadata.Person {
	var out []metadata.Person
	seen := map[string]bool{}
	for _, e := range edges {
		name := strings.TrimSpace(e.Node.Name.Full)
		role := e.Role
		if strings.Contains(strings.ToLower(role), "assistant") {
			continue // "Art (assistant)": helpers are not credited
		}
		if i := strings.IndexByte(role, '('); i >= 0 {
			role = role[:i]
		}
		for _, tok := range strings.FieldsFunc(strings.ToLower(role), func(r rune) bool { return r == '&' || r == ',' || r == '/' }) {
			for _, r := range roleTokens[strings.TrimSpace(tok)] {
				if name != "" && !seen[name+"|"+r] {
					seen[name+"|"+r] = true
					out = append(out, metadata.Person{Name: name, Role: r})
				}
			}
		}
	}
	return out
}

func status(s string) string {
	switch s {
	case "FINISHED":
		return metadata.StatusEnded
	case "RELEASING":
		return metadata.StatusOngoing
	case "CANCELLED":
		return metadata.StatusCancelled
	case "HIATUS":
		return metadata.StatusHiatus
	}
	return ""
}

const seriesQuery = `query ($id: Int!) {
  Media(id: $id, type: MANGA) {
    id idMal title { romaji english native } synonyms description(asHtml: false)
    status format startDate { year month day } volumes genres isAdult siteUrl
    bannerImage coverImage { extraLarge large }
    ` + relationsFragment + `
    tags { name rank isMediaSpoiler isGeneralSpoiler }
    staff(perPage: 25, sort: RELEVANCE) { edges { role node { name { full } } } }
  }
}`

// GetSeries implements metadata.Provider; the ID is AniList's media ID.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return nil, metadata.ErrNotFound
	}
	var r struct {
		Media *media `json:"Media"`
	}
	if err := p.query(ctx, seriesQuery, map[string]any{"id": n}, 0, &r); err != nil {
		return nil, err
	}
	if r.Media == nil {
		return nil, metadata.ErrNotFound
	}
	md := r.Media
	title, alts, original := names(*md)
	m := &metadata.SeriesMetadata{}
	m.ExternalID = strconv.Itoa(md.ID)
	m.Title, m.AltTitles, m.OriginalTitle = title, alts, original
	m.Summary = metadata.PlainText(md.Description)
	m.Year = md.StartDate.Year
	if md.StartDate.Year > 0 {
		m.ReleaseDate = strconv.Itoa(md.StartDate.Year)
		if md.StartDate.Month > 0 {
			m.ReleaseDate += fmt.Sprintf("-%02d", md.StartDate.Month)
			if md.StartDate.Day > 0 {
				m.ReleaseDate += fmt.Sprintf("-%02d", md.StartDate.Day)
			}
		}
	}
	m.Status = status(md.Status)
	if md.Volumes != nil && *md.Volumes > 0 {
		m.TotalVolumes = *md.Volumes // null (or 0) says nothing: the series is not finished
	}
	m.Genres = md.Genres
	for _, t := range md.Tags {
		if t.Spoiler || t.General || t.Rank < minTagRank || t.Name == "" || len(m.Tags) >= maxTags {
			continue
		}
		m.Tags = append(m.Tags, t.Name)
	}
	m.Authors = people(md.Staff.Edges)
	if md.IsAdult {
		m.AgeRating = "Adults Only 18+"
	}
	for _, u := range []string{md.CoverURLs.ExtraLarge, md.CoverURLs.Large} {
		if u != "" {
			m.CoverURLs = append(m.CoverURLs, u)
		}
	}
	m.BannerURL = md.Banner
	if m.BannerURL == "" { // most manga have none, the anime adaptation does
		if rel := relatedBanners(*md); len(rel) > 0 {
			m.BannerURL = rel[0].URL
		}
	}
	if md.SiteURL != "" {
		m.Links = []metadata.Link{{Name: "AniList", URL: md.SiteURL}}
	}
	if md.IDMal > 0 {
		m.ExternalIDs = map[string]string{"mal": strconv.Itoa(md.IDMal)}
	}
	return m, nil
}

// SearchBook implements metadata.Provider: AniList has no volumes.
func (p *Provider) SearchBook(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetBook implements metadata.Provider.
func (p *Provider) GetBook(context.Context, string) (*metadata.BookMetadata, error) {
	return nil, metadata.ErrUnsupported
}
