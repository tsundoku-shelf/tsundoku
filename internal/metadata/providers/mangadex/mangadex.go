// Package mangadex is the metadata provider for MangaDex (https://mangadex.org), a community manga
// site with an open REST API (no key). Besides the series data it is the one source of covers per
// volume: every volume has its own cover images, in several languages.
//
// MangaDex allows about 5 requests a second for the whole API; the default is 2. Its API terms ask
// for a descriptive User-Agent (the client sends one), credit for the data and no advertising around
// scanlation content. Cover thumbnails are generated locally, so the full-size image is requested.
package mangadex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Jeansy91/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "mangadex"
	// DefaultBaseURL is the API root.
	DefaultBaseURL = "https://api.mangadex.org"
	// CoverBaseURL serves the cover images.
	CoverBaseURL = "https://uploads.mangadex.org/covers"
	siteURL      = "https://mangadex.org/title/"

	// SettingLanguage names the preferred language (ISO 639-1) of descriptions and covers. The
	// provider only learns the ID of a series when it fetches it, not the library's language, so this
	// is an option of the provider.
	SettingLanguage = "language"

	maxResults = 10
	pageSize   = 100
	maxPages   = 10
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "MangaDex", MediaTypes: []metadata.MediaType{metadata.MediaManga},
		Capabilities:   metadata.Capabilities{SeriesSearch: true, VolumeCovers: true},
		Description:    "Manga with localized summaries and a cover for every volume. No key needed; credit MangaDex.",
		DefaultEnabled: true,
		SettingFields:  []metadata.SettingField{languageField()},
		Rate:           metadata.Rate{PerSecond: 2, Burst: 3},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// languageField is the choice of the description and cover language. Empty keeps the default order
// (German, then English).
func languageField() metadata.SettingField {
	f := metadata.SettingField{Name: SettingLanguage, Options: []metadata.SettingOption{{Value: ""}}}
	for _, l := range []string{"en", "de", "fr", "es", "it", "pt", "ja", "ko", "zh", "ru", "pl", "nl"} {
		f.Options = append(f.Options, metadata.SettingOption{Value: l, Label: l})
	}
	return f
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		p := New(env.Client, DefaultBaseURL)
		if l, ok := env.Settings[SettingLanguage].(string); ok {
			p.Language = metadata.LanguageCode(l)
		}
		return p, nil
	}}
}

// Provider talks to the MangaDex API.
type Provider struct {
	// Language is tried first for descriptions and covers, then German, then English.
	Language string
	c        *metadata.Client
	base     string
	covers   string
}

// New creates the provider; the URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider {
	c.Check = checkResponse
	return &Provider{c: c, base: baseURL, covers: CoverBaseURL}
}

// ErrBlocked is the error for an answer that is a bot check, not data. It is temporary: the check
// may pass later, or for another address.
var ErrBlocked = errors.New("mangadex: the API answered with a browser verification page instead of data " +
	"(MangaDex bot protection, e.g. Cloudflare); will try again later")

// checkResponse recognises the "Browser verification" page. In a browser api.mangadex.org redirects
// to mangadex.org, and a protected request is answered with HTML; both would otherwise show up as an
// unreadable JSON answer, which is a permanent failure. It is not cached either.
func checkResponse(r *metadata.Response) error {
	if u, err := url.Parse(r.URL); err == nil && (u.Hostname() == "mangadex.org" || u.Hostname() == "www.mangadex.org") {
		return ErrBlocked
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "text/html") {
		return ErrBlocked
	}
	if b := bytes.TrimLeft(r.Body[:min(len(r.Body), 512)], " \t\r\n\xef\xbb\xbf"); len(b) > 0 && b[0] == '<' {
		return ErrBlocked
	}
	return nil
}

// WithCoverBase changes the host of cover images (for tests).
func (p *Provider) WithCoverBase(u string) *Provider { p.covers = u; return p }

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

// localized is a map from language code to text.
type localized map[string]string

// UnmarshalJSON is tolerant: MangaDex sends objects (language -> text), but some fields (for
// example the description of a related resource) may be a plain string, an array or null.
func (l *localized) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*l = nil
	if len(b) == 0 {
		return nil
	}
	switch b[0] {
	case '{':
		m := map[string]json.RawMessage{}
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		out := make(localized, len(m))
		for k, raw := range m {
			var v string
			if json.Unmarshal(raw, &v) == nil {
				out[k] = v
			}
		}
		*l = out
	case '"':
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		if strings.TrimSpace(v) != "" {
			*l = localized{"en": v}
		}
	}
	return nil
}

type resource struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Attributes struct {
		// manga
		Title            localized         `json:"title"`
		AltTitles        []localized       `json:"altTitles"`
		Description      localized         `json:"description"`
		OriginalLanguage string            `json:"originalLanguage"`
		Status           string            `json:"status"`
		Year             *int              `json:"year"`
		ContentRating    string            `json:"contentRating"`
		LastVolume       string            `json:"lastVolume"`
		Links            map[string]string `json:"links"`
		Tags             []struct {
			Attributes struct {
				Name  localized `json:"name"`
				Group string    `json:"group"`
			} `json:"attributes"`
		} `json:"tags"`
		// author, artist
		Name string `json:"name"`
		// cover_art
		FileName string `json:"fileName"`
		Volume   string `json:"volume"`
		Locale   string `json:"locale"`
	} `json:"attributes"`
	Relationships []resource `json:"relationships"`
}

type list struct {
	Result string     `json:"result"`
	Data   []resource `json:"data"`
	Total  int        `json:"total"`
}

var reUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// pick returns the text in the first language that has one, else the first text of any language
// (sorted by code, so the choice is stable).
func pick(l localized, langs ...string) string {
	for _, k := range langs {
		if v := strings.TrimSpace(l[k]); k != "" && v != "" {
			return v
		}
	}
	keys := make([]string, 0, len(l))
	for k := range l {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(l[k]); v != "" {
			return v
		}
	}
	return ""
}

// summary picks the description and drops what follows a horizontal rule: MangaDex descriptions
// are Markdown and end with a "---" and lists of links to other sites.
func summary(l localized, langs []string) string {
	d := pick(l, langs...)
	if i := strings.Index("\n"+d, "\n---"); i >= 0 {
		d = d[:max(i-1, 0)]
	}
	return metadata.PlainText(d)
}

func (p *Provider) langs(q string) []string { return []string{q, p.Language, "de", "en"} }

const includes = "includes%5B%5D=author&includes%5B%5D=artist&includes%5B%5D=cover_art"
const allRatings = "&contentRating%5B%5D=safe&contentRating%5B%5D=suggestive&contentRating%5B%5D=erotica&contentRating%5B%5D=pornographic"

func (p *Provider) coverURL(mangaID, file string) string {
	return p.covers + "/" + mangaID + "/" + file
}

// title returns the display title: main title in the preferred language, English, else any.
func title(a *resource, langs []string) string {
	t := pick(a.Attributes.Title, langs...)
	if t == "" {
		for _, alt := range a.Attributes.AltTitles {
			if t = pick(alt, langs...); t != "" {
				break
			}
		}
	}
	return t
}

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	u := p.base + "/manga?title=" + url.QueryEscape(strings.TrimSpace(q.Title)) + "&limit=" + strconv.Itoa(maxResults) +
		"&order%5Brelevance%5D=desc&" + includes + allRatings
	var r list
	if err := p.c.GetJSON(ctx, metadata.Request{URL: u, TTL: p.c.SearchTTL()}, &r); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	langs := p.langs(q.Language)
	var out []metadata.Candidate
	for i := range r.Data {
		m := &r.Data[i]
		t := title(m, langs)
		if m.ID == "" || t == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: m.ID, Title: t, URL: siteURL + m.ID,
			Summary: metadata.Excerpt(summary(m.Attributes.Description, langs), 300)}
		_, c.AltTitles = allTitles(m, t)
		if m.Attributes.Year != nil {
			c.Year = *m.Attributes.Year
		}
		c.SeriesCount, _ = strconv.Atoi(strings.TrimSpace(m.Attributes.LastVolume))
		c.Format = "Manga"
		for _, pp := range people(m) {
			if pp.Role == metadata.RoleWriter {
				c.Authors = append(c.Authors, pp.Name)
			}
		}
		for _, rel := range m.Relationships {
			if rel.Type == "cover_art" && rel.Attributes.FileName != "" {
				c.CoverURL = p.coverURL(m.ID, rel.Attributes.FileName+".256.jpg")
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// allTitles returns the title in the original script (the alternative title in the original
// language, if there is one) and all other titles.
func allTitles(m *resource, main string) (original string, alts []string) {
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" && s != main && !slices.Contains(alts, s) {
			alts = append(alts, s)
		}
	}
	ol := m.Attributes.OriginalLanguage
	for _, alt := range m.Attributes.AltTitles {
		if v := strings.TrimSpace(alt[ol]); original == "" && v != "" && ol != "" {
			original = v
		}
	}
	keys := func(l localized) []string {
		k := make([]string, 0, len(l))
		for key := range l {
			k = append(k, key)
		}
		slices.Sort(k)
		return k
	}
	for _, k := range keys(m.Attributes.Title) {
		add(m.Attributes.Title[k])
	}
	for _, alt := range m.Attributes.AltTitles {
		for _, k := range keys(alt) {
			add(alt[k])
		}
	}
	return original, alts
}

func people(m *resource) []metadata.Person {
	var out []metadata.Person
	seen := map[string]bool{}
	for _, rel := range m.Relationships {
		role := metadata.RoleWriter
		if rel.Type == "artist" {
			role = metadata.RoleArtist
		} else if rel.Type != "author" {
			continue
		}
		name := strings.TrimSpace(rel.Attributes.Name)
		if name != "" && !seen[name+"|"+role] {
			seen[name+"|"+role] = true
			out = append(out, metadata.Person{Name: name, Role: role})
		}
	}
	return out
}

func ageRating(r string) string {
	switch r {
	case "suggestive":
		return "Teen"
	case "erotica":
		return "Mature 17+"
	case "pornographic":
		return "Adults Only 18+"
	}
	return "" // "safe" says nothing about violence, so it is no rating
}

func status(s string) string {
	switch s {
	case "ongoing":
		return metadata.StatusOngoing
	case "completed":
		return metadata.StatusEnded
	case "hiatus":
		return metadata.StatusHiatus
	case "cancelled":
		return metadata.StatusCancelled
	}
	return ""
}

// GetSeries implements metadata.Provider; the ID is MangaDex's UUID of the manga.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	if !reUUID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var r struct {
		Data resource `json:"data"`
	}
	if err := p.c.GetJSON(ctx, metadata.Request{URL: p.base + "/manga/" + id + "?" + includes}, &r); err != nil {
		return nil, err
	}
	a := &r.Data
	if a.ID == "" {
		return nil, metadata.ErrNotFound
	}
	langs := p.langs("")
	m := &metadata.SeriesMetadata{}
	m.ExternalID = a.ID
	m.Title = title(a, langs)
	m.OriginalTitle, m.AltTitles = allTitles(a, m.Title)
	m.Summary = summary(a.Attributes.Description, langs)
	if a.Attributes.Year != nil {
		m.Year = *a.Attributes.Year
	}
	m.Status = status(a.Attributes.Status)
	if m.Status == metadata.StatusEnded {
		if n, ok := metadata.ParseNumber(a.Attributes.LastVolume); ok && n > 0 {
			m.TotalVolumes = int(n)
		}
	}
	m.AgeRating = ageRating(a.Attributes.ContentRating)
	for _, t := range a.Attributes.Tags {
		name := pick(t.Attributes.Name, "en")
		switch {
		case name == "":
		case t.Attributes.Group == "genre" && !slices.Contains(m.Genres, name):
			m.Genres = append(m.Genres, name)
		case (t.Attributes.Group == "theme" || t.Attributes.Group == "content") && !slices.Contains(m.Tags, name):
			m.Tags = append(m.Tags, name)
		}
	}
	m.Authors = people(a)
	m.Links = []metadata.Link{{Name: "MangaDex", URL: siteURL + a.ID}}
	for key, name := range map[string]string{"al": "anilist", "mal": "mal"} {
		if v := strings.TrimSpace(a.Attributes.Links[key]); v != "" {
			if m.ExternalIDs == nil {
				m.ExternalIDs = map[string]string{}
			}
			m.ExternalIDs[name] = v
		}
	}
	// "mu" is the old numeric MangaUpdates ID, which the MangaUpdates API does not use, so it is not
	// stored as a provider ID.

	covers, err := p.listCovers(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	m.Volumes, m.CoverURLs = p.volumeCovers(a, covers)
	return m, nil
}

// listCovers lists all cover images of a manga, 100 per request.
func (p *Provider) listCovers(ctx context.Context, id string) ([]resource, error) {
	var all []resource
	for page := 0; page < maxPages; page++ {
		u := p.base + "/cover?manga%5B%5D=" + id + "&limit=" + strconv.Itoa(pageSize) + "&offset=" + strconv.Itoa(page*pageSize) +
			"&order%5Bvolume%5D=asc"
		var r list
		if err := p.c.GetJSON(ctx, metadata.Request{URL: u}, &r); err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				break
			}
			return nil, err
		}
		all = append(all, r.Data...)
		if len(r.Data) < pageSize || len(all) >= r.Total {
			break
		}
	}
	return all, nil
}

// volumeCovers maps the covers to volume numbers. For a volume with several covers the language of
// the user wins, then German and English like the descriptions, then the original language (the
// Japanese edition), then any. Covers without a volume are not assigned to one, but the series cover
// is the one MangaDex shows as main cover, with the first volume's cover as fallback.
func (p *Provider) volumeCovers(a *resource, covers []resource) ([]metadata.VolumeMetadata, []string) {
	rank := func(locale string) int {
		pref := []string{p.Language, "de", "en", a.Attributes.OriginalLanguage, "ja"}
		for i, l := range pref {
			if l != "" && strings.EqualFold(strings.SplitN(locale, "-", 2)[0], l) {
				return i
			}
		}
		return len(pref)
	}
	best := map[float64]resource{}
	for _, c := range covers {
		n, ok := metadata.ParseNumber(c.Attributes.Volume)
		if !ok || c.Attributes.FileName == "" {
			continue
		}
		if cur, ok := best[n]; !ok || rank(c.Attributes.Locale) < rank(cur.Attributes.Locale) {
			best[n] = c
		}
	}
	nums := make([]float64, 0, len(best))
	for n := range best {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	var vols []metadata.VolumeMetadata
	for _, n := range nums {
		vols = append(vols, metadata.VolumeMetadata{Number: n, CoverURL: p.coverURL(a.ID, best[n].Attributes.FileName)})
	}
	var series []string
	for _, rel := range a.Relationships {
		if rel.Type == "cover_art" && rel.Attributes.FileName != "" {
			series = append(series, p.coverURL(a.ID, rel.Attributes.FileName))
		}
	}
	if len(series) == 0 && len(vols) > 0 {
		series = []string{vols[0].CoverURL}
	}
	return vols, series
}

// SearchBook implements metadata.Provider: MangaDex has no volume records besides covers.
func (p *Provider) SearchBook(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return nil, metadata.ErrUnsupported
}

// GetBook implements metadata.Provider.
func (p *Provider) GetBook(context.Context, string) (*metadata.BookMetadata, error) {
	return nil, metadata.ErrUnsupported
}
