// Package metron is the metadata provider for Metron (https://metron.cloud), a community comic
// database with a REST API. The API needs a free account and uses HTTP Basic authentication, so the
// credentials are two values, stored as the JSON object {"username": "...", "password": "..."}.
//
// Metron allows 30 requests a minute and 10,000 a day; the default is 0.4 requests a second. Its
// data is licensed CC-BY-SA, so it must be credited and passed on under the same terms.
package metron

import (
	"context"
	"encoding/base64"
	"errors"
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
	ID = "metron"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://metron.cloud/api"

	maxResults = 10
	maxPages   = 20
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Metron", MediaTypes: []metadata.MediaType{metadata.MediaComic},
		Capabilities:        metadata.Capabilities{SeriesSearch: true, BookSearch: true, VolumeCovers: true},
		RequiresCredentials: true,
		CredentialFields: []metadata.CredentialField{
			{Name: "username", Label: "username"},
			{Name: "password", Label: "password", Secret: true},
		},
		Description: "Community comic database with series, issues, credits, covers, ISBN and page counts. Needs a free account; data CC-BY-SA.",
		KeyURL:      "https://metron.cloud/accounts/signup/",
		Rate:        metadata.Rate{PerSecond: 0.4, Burst: 2}, // the limit is 30 a minute and 10,000 a day
		CacheTTL:    30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		cred, err := metadata.ParseCredentials(Info(), env.Credentials)
		if err != nil {
			return nil, errors.New("metron: " + err.Error())
		}
		return New(env.Client, cred["username"], cred["password"], DefaultBaseURL), nil
	}}
}

// Provider talks to the Metron API.
type Provider struct {
	c    *metadata.Client
	auth string
	base string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, username, password, baseURL string) *Provider {
	return &Provider{c: c, base: strings.TrimRight(baseURL, "/"),
		auth: "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// get requests path with the credentials in a header, which is neither cached nor logged. A 401 or
// 403 reaches the caller as an auth error; a 404 is ErrNotFound.
func (p *Provider) get(ctx context.Context, path string, params url.Values, ttl time.Duration, out any) error {
	u := p.base + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: ttl, Header: http.Header{"Authorization": {p.auth}}}, out)
}

type named struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type series struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	SeriesName  string  `json:"series"` // in lists
	SortName    string  `json:"sort_name"`
	Volume      int     `json:"volume"`
	YearBegan   int     `json:"year_began"`
	Status      string  `json:"status"`
	Publisher   *named  `json:"publisher"`
	Desc        string  `json:"desc"`
	IssueCount  int     `json:"issue_count"`
	CVID        int     `json:"cv_id"`
	ResourceURL string  `json:"resource_url"`
	Genres      []named `json:"genres"`
}

type issue struct {
	ID        int      `json:"id"`
	Number    string   `json:"number"`
	Issue     string   `json:"issue"` // "Batman #1" in lists
	Title     string   `json:"title"`
	Names     []string `json:"name"`
	CoverDate string   `json:"cover_date"`
	StoreDate string   `json:"store_date"`
	Image     string   `json:"image"`
	ISBN      string   `json:"isbn"`
	UPC       string   `json:"upc"`
	Pages     int      `json:"page"`
	Desc      string   `json:"desc"`
	Publisher *named   `json:"publisher"`
	Rating    *named   `json:"rating"`
	Series    *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"series"`
	Credits []struct {
		Creator string  `json:"creator"`
		Role    []named `json:"role"`
	} `json:"credits"`
	ResourceURL string `json:"resource_url"`
}

type page[T any] struct {
	Count   int    `json:"count"`
	Next    string `json:"next"`
	Results []T    `json:"results"`
}

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	params := url.Values{"name": {strings.TrimSpace(q.Title)}}
	if q.Year > 0 {
		params.Set("year_began", strconv.Itoa(q.Year))
	}
	var r page[series]
	if err := p.get(ctx, "/series/", params, p.c.SearchTTL(), &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if len(r.Results) == 0 && q.Year > 0 {
		// The year of the folder may be the year of a later volume of the series.
		params.Del("year_began")
		if err := p.get(ctx, "/series/", params, p.c.SearchTTL(), &r); err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
	}
	var out []metadata.Candidate
	for _, s := range r.Results[:min(len(r.Results), maxResults)] {
		name := seriesName(s)
		if s.ID == 0 || name == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.Itoa(s.ID), Title: name, Year: s.YearBegan,
			URL: "https://metron.cloud/series/" + strconv.Itoa(s.ID) + "/", SeriesCount: s.IssueCount, Status: status(s.Status)}
		if s.Publisher != nil {
			c.Publisher = s.Publisher.Name
		}
		c.Language = "en" // Metron lists the US market only (see GetSeries)
		out = append(out, c)
	}
	return out, nil
}

// seriesName is the name without the year that lists append ("Batman (2016)").
var reTrailingYear = regexp.MustCompile(`\s*\(\d{4}\)\s*$`)

func seriesName(s series) string {
	n := strings.TrimSpace(s.Name)
	if n == "" {
		n = strings.TrimSpace(reTrailingYear.ReplaceAllString(s.SeriesName, ""))
	}
	return n
}

func status(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ongoing":
		return metadata.StatusOngoing
	case "completed", "complete":
		return metadata.StatusEnded
	case "cancelled", "canceled":
		return metadata.StatusCancelled
	case "hiatus":
		return metadata.StatusHiatus
	}
	return ""
}

var reNumericID = regexp.MustCompile(`^[0-9]{1,12}$`)

// GetSeries implements metadata.Provider; the ID is Metron's series ID.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	if !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var s series
	if err := p.get(ctx, "/series/"+id+"/", nil, 0, &s); err != nil {
		return nil, err
	}
	if s.ID == 0 {
		return nil, metadata.ErrNotFound
	}
	m := &metadata.SeriesMetadata{}
	m.ExternalID = strconv.Itoa(s.ID)
	m.Title = seriesName(s)
	m.SortTitle = strings.TrimSpace(s.SortName)
	m.Summary = metadata.PlainText(s.Desc)
	m.Year = s.YearBegan
	m.Status = status(s.Status)
	m.TotalVolumes = s.IssueCount
	m.Language = "en"
	if s.Publisher != nil {
		m.Publisher = strings.TrimSpace(s.Publisher.Name)
	}
	for _, g := range s.Genres {
		if n := strings.TrimSpace(g.Name); n != "" {
			m.Genres = append(m.Genres, n)
		}
	}
	m.Links = []metadata.Link{{Name: "Metron", URL: "https://metron.cloud/series/" + m.ExternalID + "/"}}
	if s.CVID > 0 {
		m.ExternalIDs = map[string]string{"comicvine": strconv.Itoa(s.CVID)}
	}
	vols, err := p.issues(ctx, id)
	if err != nil {
		return nil, err
	}
	m.Volumes = vols
	for _, v := range vols {
		if v.CoverURL != "" {
			m.CoverURLs = []string{v.CoverURL}
			break
		}
	}
	return m, nil
}

// issues lists the issues of a series page by page with number, date and cover. Numbers that are
// not plain numbers (annuals such as "Annual 1") are skipped.
func (p *Provider) issues(ctx context.Context, seriesID string) ([]metadata.VolumeMetadata, error) {
	var out []metadata.VolumeMetadata
	seen := map[float64]bool{}
	for n := 1; n <= maxPages; n++ {
		var r page[issue]
		if err := p.get(ctx, "/issue/", url.Values{"series_id": {seriesID}, "page": {strconv.Itoa(n)}}, 0, &r); err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				break
			}
			return nil, err
		}
		for _, is := range r.Results {
			num, ok := metadata.ParseNumber(is.Number)
			if !ok || seen[num] {
				continue
			}
			seen[num] = true
			out = append(out, metadata.VolumeMetadata{Number: num, ReleaseDate: date(is), CoverURL: is.Image})
		}
		if r.Next == "" {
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

func date(is issue) string {
	if d := metadata.NormalizeDate(is.StoreDate); d != "" {
		return d
	}
	return metadata.NormalizeDate(is.CoverDate)
}

// SearchBook implements metadata.Provider: issues by series name and number.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	name := strings.TrimSpace(q.SeriesTitle)
	if name == "" {
		name = strings.TrimSpace(q.Title)
	}
	if name == "" {
		return nil, nil
	}
	params := url.Values{"series_name": {name}}
	if q.VolumeNumber != nil {
		params.Set("number", strconv.FormatFloat(*q.VolumeNumber, 'f', -1, 64))
	}
	var r page[issue]
	if err := p.get(ctx, "/issue/", params, p.c.SearchTTL(), &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.Candidate
	for _, is := range r.Results[:min(len(r.Results), maxResults)] {
		if is.ID == 0 {
			continue
		}
		t := strings.TrimSpace(is.Issue)
		if t == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: strconv.Itoa(is.ID), Title: t, CoverURL: is.Image,
			URL: "https://metron.cloud/issue/" + strconv.Itoa(is.ID) + "/"}
		if d := date(is); len(d) >= 4 {
			c.Year, _ = strconv.Atoi(d[:4])
		}
		out = append(out, c)
	}
	return out, nil
}

var roles = map[string]string{
	"writer": metadata.RoleWriter, "script": metadata.RoleWriter, "plot": metadata.RoleWriter, "story": metadata.RoleWriter,
	"penciller": metadata.RolePenciller, "artist": metadata.RoleArtist, "inker": metadata.RoleInker,
	"colorist": metadata.RoleColorist, "letterer": metadata.RoleLetterer, "cover": metadata.RoleCoverArtist,
	"editor": metadata.RoleEditor, "translator": metadata.RoleTranslator,
}

// GetBook implements metadata.Provider; the ID is Metron's issue ID.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reNumericID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var is issue
	if err := p.get(ctx, "/issue/"+id+"/", nil, 0, &is); err != nil {
		return nil, err
	}
	if is.ID == 0 {
		return nil, metadata.ErrNotFound
	}
	b := &metadata.BookMetadata{}
	b.ExternalID = strconv.Itoa(is.ID)
	var names []string
	for _, n := range is.Names {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	b.Title = strings.Join(names, "; ")
	if b.Title == "" {
		b.Title = strings.TrimSpace(is.Title)
	}
	b.Summary = metadata.PlainText(is.Desc)
	b.ReleaseDate = date(is)
	if len(b.ReleaseDate) >= 4 {
		b.Year, _ = strconv.Atoi(b.ReleaseDate[:4])
	}
	b.Language = "en"
	b.ISBN = metadata.NormalizeISBN(is.ISBN)
	b.PageCount = is.Pages
	if is.Publisher != nil {
		b.Publisher = strings.TrimSpace(is.Publisher.Name)
	}
	if is.Rating != nil && !strings.EqualFold(is.Rating.Name, "unknown") {
		b.AgeRating = strings.TrimSpace(is.Rating.Name)
	}
	if is.Image != "" {
		b.CoverURLs = []string{is.Image}
	}
	b.Links = []metadata.Link{{Name: "Metron", URL: "https://metron.cloud/issue/" + b.ExternalID + "/"}}
	seen := map[string]bool{}
	for _, c := range is.Credits {
		name := strings.TrimSpace(c.Creator)
		for _, r := range c.Role {
			if role, ok := roles[strings.ToLower(strings.TrimSpace(r.Name))]; ok && name != "" && !seen[name+"|"+role] {
				seen[name+"|"+role] = true
				b.Authors = append(b.Authors, metadata.Person{Name: name, Role: role})
			}
		}
	}
	if is.Series != nil {
		b.SeriesName = strings.TrimSpace(is.Series.Name)
	}
	if n, ok := metadata.ParseNumber(is.Number); ok {
		b.SeriesIndex = &n
	}
	return b, nil
}
