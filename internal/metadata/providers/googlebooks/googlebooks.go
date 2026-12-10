// Package googlebooks is the metadata provider for the Google Books API
// (https://developers.google.com/books). Without a key all anonymous users share one global daily
// quota, which is usually used up (HTTP 429, "Queries per day"), so the provider is off by default and
// a key (free, from the Google Cloud console) is strongly recommended. The data is subject to the Google APIs Terms
// of Service and the Google Books API terms, which limit what may be stored and displayed.
package googlebooks

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "googlebooks"
	// DefaultBaseURL is the API.
	DefaultBaseURL = "https://www.googleapis.com/books/v1"

	maxResults = 10
	keyParam   = "key"

	volumeFields = "id,volumeInfo(title,subtitle,authors,publisher,publishedDate,description,industryIdentifiers,pageCount," +
		"categories,imageLinks,language,infoLink,canonicalVolumeLink)"
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Google Books", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities: metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description: "Large catalogue with summaries and covers. A free API key is strongly recommended: " +
			"without one the shared anonymous quota is usually exhausted. Off by default.",
		KeyURL:         "https://developers.google.com/books/docs/v1/using#APIKey",
		DefaultEnabled: false,
		Rate:           metadata.Rate{PerSecond: 2, Burst: 2},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider. The key is optional.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		if env.Client != nil {
			env.Client.Classify = ClassifyError
		}
		return New(env.Client, env.Credentials, DefaultBaseURL), nil
	}}
}

// ClassifyError recognises the exhausted daily quota (HTTP 429 with "Queries per day" in the
// message) and asks the client to leave the provider alone until the quota is renewed instead of
// retrying within seconds. Other 429s (per-minute limits) are left to the usual Retry-After and
// backoff handling. Use it as metadata.Client.Classify.
func ClassifyError(status int, body []byte, now time.Time) time.Duration {
	if status != http.StatusTooManyRequests || !strings.Contains(string(body), "Queries per day") {
		return 0
	}
	// The daily quota is renewed at midnight Pacific time (a fixed UTC-8 is close enough: in summer
	// it means one hour more of waiting). At least an hour, so that a request just before the reset
	// does not lead to a pointless retry loop.
	pt := time.FixedZone("PT", -8*3600)
	local := now.In(pt)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 5, 0, 0, pt)
	return max(next.Sub(now), time.Hour)
}

// Provider talks to the Google Books API.
type Provider struct {
	c    *metadata.Client
	key  string
	base string
}

// New creates the provider; key may be empty, the URL can point to a test server.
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

type volume struct {
	ID         string `json:"id"`
	VolumeInfo struct {
		Title               string   `json:"title"`
		Subtitle            string   `json:"subtitle"`
		Authors             []string `json:"authors"`
		Publisher           string   `json:"publisher"`
		PublishedDate       string   `json:"publishedDate"`
		Description         string   `json:"description"`
		PageCount           int      `json:"pageCount"`
		Categories          []string `json:"categories"`
		Language            string   `json:"language"`
		InfoLink            string   `json:"infoLink"`
		CanonicalVolumeLink string   `json:"canonicalVolumeLink"`
		IndustryIdentifiers []struct {
			Type       string `json:"type"`
			Identifier string `json:"identifier"`
		} `json:"industryIdentifiers"`
		ImageLinks map[string]string `json:"imageLinks"`
	} `json:"volumeInfo"`
}

type volumes struct {
	TotalItems int      `json:"totalItems"`
	Items      []volume `json:"items"`
}

// get requests a path of the API. The key is a query parameter that stays out of the cache key,
// error messages and logs.
func (p *Provider) get(ctx context.Context, path string, q url.Values, ttl time.Duration, out any) error {
	if p.key != "" {
		q.Set(keyParam, p.key)
	}
	err := p.c.GetJSON(ctx, metadata.Request{URL: p.base + path + "?" + q.Encode(), SecretParams: []string{keyParam}, TTL: ttl}, out)
	var he *metadata.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusBadRequest && strings.Contains(he.Body, "API key not valid") {
		// Google answers an invalid key with 400; treat it like 401, which pauses the provider.
		return &metadata.HTTPError{Status: http.StatusUnauthorized, URL: he.URL, Body: "API key not valid"}
	}
	return err
}

// SearchBook implements metadata.Provider: by ISBN (isbn:), else by title and first author
// (intitle:, inauthor:), restricted to the language of the library if it is known.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	var terms []string
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		terms = []string{"isbn:" + isbn}
	} else if t := strings.TrimSpace(q.Title); t != "" {
		terms = []string{"intitle:" + quote(t)}
		if len(q.Authors) > 0 {
			terms = append(terms, "inauthor:"+quote(q.Authors[0]))
		}
	} else {
		return nil, nil
	}
	v := url.Values{}
	v.Set("q", strings.Join(terms, " "))
	v.Set("maxResults", strconv.Itoa(maxResults))
	v.Set("printType", "books")
	v.Set("fields", "totalItems,items("+volumeFields+")")
	if l := metadata.LanguageCode(q.Language); l != "" && q.ISBN == "" {
		v.Set("langRestrict", l)
	}
	var r volumes
	if err := p.get(ctx, "/volumes", v, p.c.SearchTTL(), &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []metadata.Candidate
	for _, vol := range r.Items {
		m := p.book(&vol)
		if m.ExternalID == "" || m.Title == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: m.ExternalID, Title: m.Title, AltTitles: m.AltTitles, Year: m.Year,
			Summary: metadata.Excerpt(m.Summary, 300), URL: volumeLink(&vol)}
		c.Publisher, c.Pages = vol.VolumeInfo.Publisher, vol.VolumeInfo.PageCount
		c.Language = metadata.LanguageCode(vol.VolumeInfo.Language)
		for _, a := range m.Authors {
			c.Authors = append(c.Authors, a.Name)
		}
		for _, id := range vol.VolumeInfo.IndustryIdentifiers {
			if n := metadata.NormalizeISBN(id.Identifier); n != "" && !contains(c.ISBNs, n) {
				c.ISBNs = append(c.ISBNs, n)
			}
		}
		if len(m.CoverURLs) > 0 {
			c.CoverURL = m.CoverURLs[0]
		}
		out = append(out, c)
	}
	return out, nil
}

var reID = regexp.MustCompile(`^[A-Za-z0-9_-]{4,32}$`)

// GetBook implements metadata.Provider; the ID is the volume ID.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	v := url.Values{}
	v.Set("fields", volumeFields)
	var vol volume
	if err := p.get(ctx, "/volumes/"+id, v, 0, &vol); err != nil {
		return nil, err
	}
	if vol.ID == "" {
		return nil, metadata.ErrNotFound
	}
	return p.book(&vol), nil
}

func (p *Provider) book(v *volume) *metadata.BookMetadata {
	vi := &v.VolumeInfo
	b := &metadata.BookMetadata{}
	b.ExternalID = v.ID
	b.Title = strings.TrimSpace(vi.Title)
	if s := strings.TrimSpace(vi.Subtitle); s != "" && b.Title != "" {
		b.AltTitles = []string{b.Title + ": " + s}
	}
	for _, a := range vi.Authors {
		if a = strings.TrimSpace(a); a != "" {
			b.Authors = append(b.Authors, metadata.Person{Name: a, Role: metadata.RoleAuthor})
		}
	}
	b.Publisher = strings.TrimSpace(vi.Publisher)
	b.ReleaseDate = metadata.NormalizeDate(vi.PublishedDate)
	if len(b.ReleaseDate) >= 4 {
		b.Year, _ = strconv.Atoi(b.ReleaseDate[:4])
	}
	b.Summary = metadata.PlainText(vi.Description)
	b.PageCount = vi.PageCount
	b.Language = metadata.LanguageCode(vi.Language)
	b.Genres = categories(vi.Categories)
	for _, id := range vi.IndustryIdentifiers {
		if n := metadata.NormalizeISBN(id.Identifier); n != "" && (b.ISBN == "" || id.Type == "ISBN_13" && len(id.Identifier) == 13) {
			b.ISBN = n
		}
	}
	// Best image first; the smaller ones are fallbacks.
	for _, size := range []string{"extraLarge", "large", "medium", "small", "thumbnail", "smallThumbnail"} {
		if u := upgradeCover(vi.ImageLinks[size]); u != "" && !contains(b.CoverURLs, u) {
			b.CoverURLs = append(b.CoverURLs, u)
		}
	}
	if len(b.CoverURLs) > 2 {
		b.CoverURLs = b.CoverURLs[:2]
	}
	if l := volumeLink(v); l != "" {
		b.Links = []metadata.Link{{Name: "Google Books", URL: l}}
	}
	return b
}

func volumeLink(v *volume) string {
	switch {
	case v.VolumeInfo.CanonicalVolumeLink != "":
		return v.VolumeInfo.CanonicalVolumeLink
	case v.VolumeInfo.InfoLink != "":
		return strings.Replace(v.VolumeInfo.InfoLink, "http://", "https://", 1)
	}
	return ""
}

// upgradeCover makes a cover link usable: https, without the page curl effect, and the largest
// size Google has for that image (zoom=0) where the link is a thumbnail.
func upgradeCover(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(strings.Replace(raw, "&amp;", "&", -1))
	if err != nil {
		return ""
	}
	u.Scheme = "https"
	q := u.Query()
	q.Del("edge")
	if q.Has("zoom") {
		q.Set("zoom", "0")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// categories turns "Fiction / Fantasy / General" into "Fiction", "Fantasy".
func categories(in []string) []string {
	var out []string
	for _, c := range in {
		for _, part := range strings.Split(c, "/") {
			part = strings.TrimSpace(part)
			if part == "" || strings.EqualFold(part, "general") || contains(out, part) {
				continue
			}
			out = append(out, part)
		}
	}
	return out
}

func quote(s string) string {
	return `"` + strings.Join(strings.Fields(strings.NewReplacer(`"`, " ").Replace(s)), " ") + `"`
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
