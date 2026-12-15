// Package comicvine is the metadata provider for ComicVine (https://comicvine.gamespot.com), the
// largest western comics database. It also covers manga published in Western editions (for example
// English volumes), so it serves manga libraries as well. Its API needs a free key (api_key query parameter).
//
// ComicVine's "volume" is Tsundoku's series and its "issue" is a book. The API allows 200 requests
// per resource and hour; when that is used up it answers HTTP 420, which the client treats like 429
// (the provider is paused and the job tried again later). Responses are cached for a long time for
// that reason. ComicVine's terms limit the API to non-commercial use and require attribution.
package comicvine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "comicvine"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://comicvine.gamespot.com/api"

	maxResults = 10
	pageSize   = 100
	maxPages   = 20

	volumePrefix = "4050-"
	issuePrefix  = "4000-"
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "ComicVine", MediaTypes: []metadata.MediaType{metadata.MediaManga, metadata.MediaComic},
		Capabilities:        metadata.Capabilities{SeriesSearch: true, BookSearch: true, VolumeCovers: true},
		RequiresCredentials: true,
		Description:         "Western comics and manga in Western editions: series (volumes), issues with covers and dates, creators. Needs a free API key; non-commercial use, credit ComicVine.",
		KeyURL:              "https://comicvine.gamespot.com/api/",
		Rate:                metadata.Rate{PerSecond: 1, Burst: 3}, // the real limit is 200 requests an hour per resource
		CacheTTL:            30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		if strings.TrimSpace(env.Credentials) == "" {
			return nil, errors.New("comicvine: API key missing")
		}
		return New(env.Client, env.Credentials, DefaultBaseURL), nil
	}}
}

// Provider talks to the ComicVine API.
type Provider struct {
	c    *metadata.Client
	key  string
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, apiKey, baseURL string) *Provider {
	return &Provider{c: c, key: strings.TrimSpace(apiKey), base: strings.TrimRight(baseURL, "/")}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

type envelope struct {
	StatusCode int             `json:"status_code"`
	Error      string          `json:"error"`
	Total      int             `json:"number_of_total_results"`
	Results    json.RawMessage `json:"results"`
}

// get requests path with the key and format=json and returns the envelope. ComicVine reports most
// problems in status_code with HTTP 200: 100 is an invalid key, 101 a missing object, 105 a
// resource for subscribers only.
func (p *Provider) get(ctx context.Context, path string, params url.Values, ttl time.Duration) (*envelope, error) {
	params.Set("api_key", p.key)
	params.Set("format", "json")
	var e envelope
	err := p.c.GetJSON(ctx, metadata.Request{URL: p.base + path + "?" + params.Encode(), SecretParams: []string{"api_key"}, TTL: ttl}, &e)
	if err != nil {
		return nil, err
	}
	switch e.StatusCode {
	case 1, 0:
	case 100, 105:
		return nil, &metadata.HTTPError{Status: http.StatusUnauthorized, URL: p.base + path, Body: e.Error}
	case 101:
		return nil, metadata.ErrNotFound
	default:
		return nil, metadata.Permanent(fmt.Errorf("comicvine: %s (status %d)", e.Error, e.StatusCode))
	}
	return &e, nil
}

type image struct {
	Super    string `json:"super_url"`
	Original string `json:"original_url"`
	Medium   string `json:"medium_url"`
	Small    string `json:"small_url"`
}

// isPlaceholder reports whether u is one of ComicVine's stand-in images for "no cover"
// (blank.png, img_broken.png, other images under /loose/), which are not downloadable.
func isPlaceholder(u string) bool {
	return strings.Contains(u, "/blank.png") || strings.Contains(u, "img_broken") || strings.Contains(u, "/images/core/loose/")
}

func (i *image) best() string {
	if i == nil {
		return ""
	}
	for _, u := range []string{i.Original, i.Super, i.Medium} {
		if u != "" && !isPlaceholder(u) {
			return u
		}
	}
	return ""
}

type named struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type volume struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Aliases      string `json:"aliases"`
	Deck         string `json:"deck"`
	Description  string `json:"description"`
	StartYear    string `json:"start_year"`
	CountIssues  int    `json:"count_of_issues"`
	Publisher    *named `json:"publisher"`
	Image        *image `json:"image"`
	SiteURL      string `json:"site_detail_url"`
	FirstIssue   *issue `json:"first_issue"`
	ResourceType string `json:"resource_type"`
}

type issue struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	IssueNumber string `json:"issue_number"`
	CoverDate   string `json:"cover_date"`
	StoreDate   string `json:"store_date"`
	Description string `json:"description"`
	Image       *image `json:"image"`
	SiteURL     string `json:"site_detail_url"`
	Volume      *named `json:"volume"`
	Credits     []struct {
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"person_credits"`
}

const volumeFields = "id,name,start_year,publisher,count_of_issues,image,site_detail_url,deck,aliases,resource_type"

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	e, err := p.get(ctx, "/search/", url.Values{"resources": {"volume"}, "query": {strings.TrimSpace(q.Title)},
		"limit": {strconv.Itoa(maxResults)}, "field_list": {volumeFields}}, p.c.SearchTTL())
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var vols []volume
	if err := json.Unmarshal(e.Results, &vols); err != nil {
		return nil, metadata.Permanent(errors.New("comicvine: unexpected search answer"))
	}
	var out []metadata.Candidate
	for _, v := range vols {
		if v.ID == 0 || strings.TrimSpace(v.Name) == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.Itoa(v.ID), Title: strings.TrimSpace(v.Name),
			CoverURL: v.Image.best(), URL: v.SiteURL, Summary: metadata.Excerpt(metadata.PlainText(v.Deck), 300)}
		c.Year, _ = strconv.Atoi(strings.TrimSpace(v.StartYear))
		c.SeriesCount = v.CountIssues
		if v.Publisher != nil {
			c.Publisher = v.Publisher.Name
		}
		c.AltTitles = aliases(v.Aliases, c.Title)
		c.Language = metadata.DetectLanguage(c.Publisher, v.Deck, c.Title)
		out = append(out, c)
	}
	return out, nil
}

func aliases(s, title string) []string {
	var out []string
	for _, a := range strings.Split(s, "\n") {
		if a = strings.TrimSpace(a); a != "" && a != title && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

var reNumericID = regexp.MustCompile(`^[0-9]{1,12}$`)

// GetSeries implements metadata.Provider; the ID is ComicVine's volume ID (without the 4050-).
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	if !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	e, err := p.get(ctx, "/volume/"+volumePrefix+id+"/", url.Values{"field_list": {volumeFields + ",description"}}, 0)
	if err != nil {
		return nil, err
	}
	var v volume
	if err := json.Unmarshal(e.Results, &v); err != nil || v.ID == 0 {
		return nil, metadata.ErrNotFound
	}
	m := &metadata.SeriesMetadata{}
	m.ExternalID = strconv.Itoa(v.ID)
	m.Title = strings.TrimSpace(v.Name)
	m.AltTitles = aliases(v.Aliases, m.Title)
	m.Summary = metadata.PlainText(v.Description)
	if m.Summary == "" {
		m.Summary = metadata.PlainText(v.Deck)
	}
	m.Year, _ = strconv.Atoi(strings.TrimSpace(v.StartYear))
	if v.Publisher != nil {
		m.Publisher = strings.TrimSpace(v.Publisher.Name)
	}
	m.TotalVolumes = v.CountIssues
	// ComicVine has no language field and lists editions of all countries: derive it, or leave it unknown.
	m.Language = metadata.DetectLanguage(m.Publisher, v.Description, v.Deck, m.Title)
	if u := v.Image.best(); u != "" {
		m.CoverURLs = []string{u}
	}
	if v.SiteURL != "" {
		m.Links = []metadata.Link{{Name: "ComicVine", URL: v.SiteURL}}
	}
	vols, err := p.issues(ctx, id)
	if err != nil {
		return nil, err
	}
	m.Volumes = vols
	return m, nil
}

// issues lists the issues of a volume, 100 per request, with their numbers, titles, dates and
// covers. Numbers that are not plain numbers ("1AU", "Annual 1") are left out so that they cannot
// replace the cover of issue 1.
func (p *Provider) issues(ctx context.Context, volumeID string) ([]metadata.VolumeMetadata, error) {
	var out []metadata.VolumeMetadata
	seen := map[float64]bool{}
	for page := 0; page < maxPages; page++ {
		e, err := p.get(ctx, "/issues/", url.Values{"filter": {"volume:" + volumeID}, "sort": {"cover_date:asc"},
			"limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(page * pageSize)},
			"field_list": {"id,issue_number,name,cover_date,store_date,image"}}, 0)
		if err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				break
			}
			return nil, err
		}
		var list []issue
		if err := json.Unmarshal(e.Results, &list); err != nil {
			return nil, metadata.Permanent(errors.New("comicvine: unexpected issues answer"))
		}
		for _, is := range list {
			n, ok := metadata.ParseNumber(is.IssueNumber)
			if !ok || seen[n] {
				continue
			}
			seen[n] = true
			date := metadata.NormalizeDate(is.StoreDate)
			if date == "" {
				date = metadata.NormalizeDate(is.CoverDate)
			}
			out = append(out, metadata.VolumeMetadata{Number: n, Title: strings.TrimSpace(is.Name), ReleaseDate: date, CoverURL: is.Image.best()})
		}
		if len(list) < pageSize || (page+1)*pageSize >= e.Total {
			break
		}
	}
	slices.SortFunc(out, func(a, b metadata.VolumeMetadata) int {
		switch {
		case a.Number < b.Number:
			return -1
		case a.Number > b.Number:
			return 1
		}
		return 0
	})
	return out, nil
}

// SearchBook implements metadata.Provider: issues of the series named in the query, else by title.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	text := strings.TrimSpace(q.SeriesTitle)
	if text == "" {
		text = strings.TrimSpace(q.Title)
	}
	if text == "" {
		return nil, nil
	}
	if q.VolumeNumber != nil {
		text += " " + strconv.FormatFloat(*q.VolumeNumber, 'f', -1, 64)
	}
	e, err := p.get(ctx, "/search/", url.Values{"resources": {"issue"}, "query": {text}, "limit": {strconv.Itoa(maxResults)},
		"field_list": {"id,name,issue_number,cover_date,store_date,image,site_detail_url,volume"}}, p.c.SearchTTL())
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var list []issue
	if err := json.Unmarshal(e.Results, &list); err != nil {
		return nil, metadata.Permanent(errors.New("comicvine: unexpected search answer"))
	}
	var out []metadata.Candidate
	for _, is := range list {
		if is.ID == 0 || is.Volume == nil {
			continue
		}
		t := strings.TrimSpace(is.Volume.Name)
		if is.IssueNumber != "" {
			t += " #" + strings.TrimSpace(is.IssueNumber)
		}
		if n := strings.TrimSpace(is.Name); n != "" {
			t += ": " + n
		}
		d := metadata.NormalizeDate(is.StoreDate)
		if d == "" {
			d = metadata.NormalizeDate(is.CoverDate)
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.Itoa(is.ID), Title: t, CoverURL: is.Image.best(), URL: is.SiteURL}
		if len(d) >= 4 {
			c.Year, _ = strconv.Atoi(d[:4])
		}
		c.Series = strings.TrimSpace(is.Volume.Name)
		if n, ok := metadata.ParseNumber(strings.TrimSpace(is.IssueNumber)); ok {
			c.SeriesIndex = &n
		}
		out = append(out, c)
	}
	return out, nil
}

// roles maps the words in a credit's role ("writer, cover") to roles.
var roles = map[string]string{
	"writer": metadata.RoleWriter, "script": metadata.RoleWriter, "plot": metadata.RoleWriter,
	"penciler": metadata.RolePenciller, "penciller": metadata.RolePenciller, "artist": metadata.RoleArtist,
	"inker": metadata.RoleInker, "colorist": metadata.RoleColorist, "letterer": metadata.RoleLetterer,
	"cover": metadata.RoleCoverArtist, "editor": metadata.RoleEditor, "translator": metadata.RoleTranslator,
}

// GetBook implements metadata.Provider; the ID is ComicVine's issue ID (without the 4000-).
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	e, err := p.get(ctx, "/issue/"+issuePrefix+id+"/", url.Values{
		"field_list": {"id,name,issue_number,description,cover_date,store_date,image,site_detail_url,volume,person_credits"}}, 0)
	if err != nil {
		return nil, err
	}
	var is issue
	if err := json.Unmarshal(e.Results, &is); err != nil || is.ID == 0 {
		return nil, metadata.ErrNotFound
	}
	b := &metadata.BookMetadata{}
	b.ExternalID = strconv.Itoa(is.ID)
	b.Title = strings.TrimSpace(is.Name)
	b.Summary = metadata.PlainText(is.Description)
	b.ReleaseDate = metadata.NormalizeDate(is.StoreDate)
	if b.ReleaseDate == "" {
		b.ReleaseDate = metadata.NormalizeDate(is.CoverDate)
	}
	if len(b.ReleaseDate) >= 4 {
		b.Year, _ = strconv.Atoi(b.ReleaseDate[:4])
	}
	// An issue has neither publisher nor language here: only its own texts can tell.
	b.Language = metadata.DetectLanguage("", is.Description, b.Title)
	if u := is.Image.best(); u != "" {
		b.CoverURLs = []string{u}
	}
	if is.SiteURL != "" {
		b.Links = []metadata.Link{{Name: "ComicVine", URL: is.SiteURL}}
	}
	seen := map[string]bool{}
	for _, c := range is.Credits {
		name := strings.TrimSpace(c.Name)
		for _, tok := range strings.Split(strings.ToLower(c.Role), ",") {
			if r, ok := roles[strings.TrimSpace(tok)]; ok && name != "" && !seen[name+"|"+r] {
				seen[name+"|"+r] = true
				b.Authors = append(b.Authors, metadata.Person{Name: name, Role: r})
			}
		}
	}
	if is.Volume != nil {
		b.SeriesName = strings.TrimSpace(is.Volume.Name)
	}
	if n, ok := metadata.ParseNumber(is.IssueNumber); ok {
		b.SeriesIndex = &n
	}
	return b, nil
}
