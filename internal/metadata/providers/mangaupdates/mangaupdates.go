// Package mangaupdates is the metadata provider for MangaUpdates (https://www.mangaupdates.com), a
// database of manga, manhwa, manhua and novels with a public REST API that needs no key. It knows
// series only: titles, description, genres, user-voted categories, authors, publishers, year and a
// status text such as "12 Volumes (Complete)".
//
// MangaUpdates asks API users to keep to about one request a second, which is the default here.
package mangaupdates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "mangaupdates"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://api.mangaupdates.com/v1"

	maxResults    = 10
	maxCategories = 15
	minVotes      = 3 // a category needs this many net votes to count as a tag
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "MangaUpdates", MediaTypes: []metadata.MediaType{metadata.MediaManga},
		Capabilities:   metadata.Capabilities{SeriesSearch: true},
		Description:    "Manga, manhwa and manhua with summaries, genres, voted tags, authors, publishers and volume counts. No key needed.",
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

// Provider talks to the MangaUpdates API.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider { return &Provider{c: c, base: baseURL} }

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

type record struct {
	SeriesID    int64  `json:"series_id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Image       struct {
		URL struct {
			Original string `json:"original"`
		} `json:"url"`
	} `json:"image"`
	Type   string `json:"type"`
	Year   string `json:"year"`
	Status string `json:"status"`
	// Completed is true once the series has ended.
	Completed  bool `json:"completed"`
	Licensed   bool `json:"licensed"`
	Associated []struct {
		Title string `json:"title"`
	} `json:"associated"`
	Genres []struct {
		Genre string `json:"genre"`
	} `json:"genres"`
	Categories []struct {
		Category   string `json:"category"`
		VotesPlus  int    `json:"votes_plus"`
		VotesMinus int    `json:"votes_minus"`
	} `json:"categories"`
	Authors []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"authors"`
	Publishers []struct {
		Name string `json:"publisher_name"`
		Type string `json:"type"`
	} `json:"publishers"`
}

// ErrBlocked is the error for HTTP 401/403. MangaUpdates needs no credentials, so these are not
// "wrong credentials" (which would pause the provider until an admin acts) but bot protection or a
// block of our address, which may pass: temporary.
var ErrBlocked = errors.New("mangaupdates: access denied by the server (probably bot protection or a block of this address); will try again later")

// blocked turns a 401/403 into ErrBlocked. The HTTPError itself is not wrapped: it would make the
// error look like rejected credentials.
func blocked(err error) error {
	var he *metadata.HTTPError
	if errors.As(err, &he) && (he.Status == http.StatusForbidden || he.Status == http.StatusUnauthorized) {
		return fmt.Errorf("%w (HTTP %d)", ErrBlocked, he.Status)
	}
	return err
}

func clean(s string) string { return strings.TrimSpace(html.UnescapeString(s)) }

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	body, err := json.Marshal(map[string]any{"search": strings.TrimSpace(q.Title), "perpage": maxResults, "stype": "title"})
	if err != nil {
		return nil, err
	}
	resp, err := p.c.Do(ctx, metadata.Request{Method: http.MethodPost, URL: p.base + "/series/search", Body: body,
		Header: http.Header{"Content-Type": {"application/json"}}, TTL: p.c.SearchTTL()})
	if err != nil {
		return nil, blocked(err)
	}
	if resp.Status == http.StatusNotFound {
		return nil, nil
	}
	var r struct {
		Results []struct {
			Record record `json:"record"`
		} `json:"results"`
	}
	if err := json.NewDecoder(bytes.NewReader(resp.Body)).Decode(&r); err != nil {
		return nil, metadata.Permanent(errors.New("mangaupdates: invalid JSON answer"))
	}
	var out []metadata.Candidate
	for _, h := range r.Results {
		rec := h.Record
		if rec.SeriesID == 0 || clean(rec.Title) == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.FormatInt(rec.SeriesID, 10), Title: clean(rec.Title),
			CoverURL: rec.Image.URL.Original, URL: rec.URL, Summary: metadata.Excerpt(metadata.PlainText(rec.Description), 300)}
		c.Year, _ = strconv.Atoi(strings.TrimSpace(rec.Year))
		c.SeriesCount, c.Status = ParseStatus(rec.Status)
		c.Format = rec.Type
		out = append(out, c)
	}
	return out, nil
}

var (
	reVolumes = regexp.MustCompile(`(?i)(\d+)\s+volumes?`)
	reDigits  = regexp.MustCompile(`^\d{1,18}$`)
)

// ParseStatus reads MangaUpdates' status text ("12 Volumes (Complete)", "Complete", "3 Volumes
// (Ongoing)\n40 Chapters (Ongoing)") into the number of volumes and a status. Both are zero or
// empty where the text says nothing.
func ParseStatus(s string) (volumes int, status string) {
	if m := reVolumes.FindStringSubmatch(s); m != nil {
		volumes, _ = strconv.Atoi(m[1])
	}
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "hiatus"):
		status = metadata.StatusHiatus
	case strings.Contains(l, "cancel") || strings.Contains(l, "discontinued"):
		status = metadata.StatusCancelled
	case strings.Contains(l, "complete"):
		status = metadata.StatusEnded
	case strings.Contains(l, "ongoing"):
		status = metadata.StatusOngoing
	}
	return volumes, status
}

// GetSeries implements metadata.Provider; the ID is MangaUpdates' numeric series ID.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	if !reDigits.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var r record
	if err := p.c.GetJSON(ctx, metadata.Request{URL: p.base + "/series/" + id}, &r); err != nil {
		return nil, blocked(err)
	}
	if r.SeriesID == 0 {
		return nil, metadata.ErrNotFound
	}
	m := &metadata.SeriesMetadata{}
	m.ExternalID = strconv.FormatInt(r.SeriesID, 10)
	m.Title = clean(r.Title)
	for _, a := range r.Associated {
		if t := clean(a.Title); t != "" && t != m.Title && !slices.Contains(m.AltTitles, t) {
			m.AltTitles = append(m.AltTitles, t)
		}
	}
	m.Summary = metadata.PlainText(r.Description)
	m.Year, _ = strconv.Atoi(strings.TrimSpace(r.Year))
	var vols int
	vols, m.Status = ParseStatus(r.Status)
	if m.Status == "" && r.Completed {
		m.Status = metadata.StatusEnded
	}
	m.TotalVolumes = vols

	adult, mature := false, false
	for _, g := range r.Genres {
		name := strings.TrimSpace(g.Genre)
		if name == "" {
			continue
		}
		m.Genres = append(m.Genres, name)
		switch strings.ToLower(name) {
		case "adult", "hentai":
			adult = true
		case "mature", "smut":
			mature = true
		}
	}
	switch {
	case adult:
		m.AgeRating = "Adults Only 18+"
	case mature:
		m.AgeRating = "Mature 17+"
	}

	type cat struct {
		name string
		net  int
	}
	var cats []cat
	for _, c := range r.Categories {
		if net := c.VotesPlus - c.VotesMinus; net >= minVotes && strings.TrimSpace(c.Category) != "" {
			cats = append(cats, cat{strings.TrimSpace(c.Category), net})
		}
	}
	sort.SliceStable(cats, func(i, j int) bool { return cats[i].net > cats[j].net })
	for _, c := range cats {
		if len(m.Tags) < maxCategories {
			m.Tags = append(m.Tags, c.name)
		}
	}
	// Manhwa, manhua and novels are told apart by a tag, since the series type has no field.
	if t := strings.TrimSpace(r.Type); t != "" && !strings.EqualFold(t, "Manga") {
		m.Tags = append(m.Tags, t)
	}

	seen := map[string]bool{}
	for _, a := range r.Authors {
		role := metadata.RoleWriter
		switch strings.ToLower(a.Type) {
		case "author":
		case "artist":
			role = metadata.RoleArtist
		default:
			continue
		}
		if name := clean(a.Name); name != "" && !seen[name+"|"+role] {
			seen[name+"|"+role] = true
			m.Authors = append(m.Authors, metadata.Person{Name: name, Role: role})
		}
	}
	// The series publisher is the original one (the Japanese magazine publisher); English
	// publishers describe an edition the library may not have.
	for _, pub := range r.Publishers {
		if strings.EqualFold(pub.Type, "Original") && clean(pub.Name) != "" {
			m.Publisher = clean(pub.Name)
			break
		}
	}
	if r.Image.URL.Original != "" {
		m.CoverURLs = []string{r.Image.URL.Original}
	}
	if r.URL != "" {
		m.Links = []metadata.Link{{Name: "MangaUpdates", URL: r.URL}}
	}
	return m, nil
}

// SearchBook implements metadata.Provider: MangaUpdates has no volume records.
func (p *Provider) SearchBook(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetBook implements metadata.Provider.
func (p *Provider) GetBook(context.Context, string) (*metadata.BookMetadata, error) {
	return nil, metadata.ErrUnsupported
}
