package requests

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Default Newznab categories: 7020 is "Books/Ebook", 7030 is "Books/Comics". Manga is listed as
// comics by most indexers.
var (
	DefaultBookCategories  = []int{7020}
	DefaultMangaCategories = []int{7030}
	DefaultComicCategories = []int{7030}
)

// Prowlarr talks to a Prowlarr server (API v1).
type Prowlarr struct {
	BaseURL string
	APIKey  string
	// HTTP replaces the default client (tests).
	HTTP *http.Client
}

func (p *Prowlarr) tr() *transport {
	if p.HTTP != nil {
		return &transport{hc: p.HTTP}
	}
	return &transport{hc: newHTTPClient(false)}
}

func (p *Prowlarr) get(ctx context.Context, path string, q url.Values, out any) error {
	u := joinURL(p.BaseURL, path)
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	res, err := p.tr().do(ctx, http.MethodGet, u, http.Header{"X-Api-Key": {p.APIKey}, "Accept": {"application/json"}}, nil)
	if err != nil {
		return err
	}
	if err := statusErr(res.Status); err != nil {
		if res.Status == http.StatusNotFound {
			return newErr(CodeNotFound, "Prowlarr's API was not found at this address; check the URL and that Prowlarr is v1.0 or newer")
		}
		return err
	}
	return decodeJSON(res.Body, out)
}

// Test checks the address and the API key and returns the version of Prowlarr.
func (p *Prowlarr) Test(ctx context.Context) (string, error) {
	var st struct {
		Version string `json:"version"`
		AppName string `json:"appName"`
	}
	if err := p.get(ctx, "/api/v1/system/status", nil, &st); err != nil {
		return "", err
	}
	if st.Version == "" {
		return "", newErr(CodeBadResponse, "the answer does not look like Prowlarr's; is the URL right?")
	}
	return st.Version, nil
}

// Category is a Newznab category with its children, as Prowlarr's category tree lists them.
type Category struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Children []Category `json:"children"`
}

// DefaultCategoryTree is the standard Newznab list for books (and audio), used when Prowlarr cannot
// be asked.
func DefaultCategoryTree() []Category {
	return []Category{
		{ID: 3000, Name: "Audio", Children: []Category{{ID: 3030, Name: "Audio/Audiobook", Children: []Category{}}}},
		{ID: 7000, Name: "Books", Children: []Category{
			{ID: 7010, Name: "Books/Mags", Children: []Category{}},
			{ID: 7020, Name: "Books/EBook", Children: []Category{}},
			{ID: 7030, Name: "Books/Comics", Children: []Category{}},
			{ID: 7040, Name: "Books/Technical", Children: []Category{}},
			{ID: 7050, Name: "Books/Other", Children: []Category{}},
			{ID: 7060, Name: "Books/Foreign", Children: []Category{}},
		}},
	}
}

// Categories returns Prowlarr's category tree (GET /api/v1/indexer/categories). Only the groups that
// can hold books are of use here: Audio and Books, plus custom groups of the indexers.
func (p *Prowlarr) Categories(ctx context.Context) ([]Category, error) {
	var raw []struct {
		ID            int    `json:"id"`
		Name          string `json:"name"`
		SubCategories []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"subCategories"`
	}
	if err := p.get(ctx, "/api/v1/indexer/categories", nil, &raw); err != nil {
		return nil, err
	}
	out := []Category{}
	for _, c := range raw {
		if c.ID <= 0 {
			continue
		}
		// Prowlarr lists the Newznab groups 1000 to 8000; only audio and books matter for reading.
		if c.ID < 100000 && c.ID != 3000 && c.ID != 7000 {
			continue
		}
		cat := Category{ID: c.ID, Name: c.Name, Children: []Category{}}
		for _, sc := range c.SubCategories {
			if sc.ID > 0 {
				cat.Children = append(cat.Children, Category{ID: sc.ID, Name: sc.Name, Children: []Category{}})
			}
		}
		out = append(out, cat)
	}
	if len(out) == 0 {
		return nil, newErr(CodeBadResponse, "Prowlarr returned no categories")
	}
	return out, nil
}

// Release is one search result of an indexer.
type Release struct {
	GUID        string    `json:"guid"`
	Title       string    `json:"title"`
	Indexer     string    `json:"indexer"`
	IndexerID   int       `json:"indexer_id"`
	Protocol    string    `json:"protocol"` // "torrent" or "usenet"
	Size        int64     `json:"size"`
	Seeders     *int      `json:"seeders,omitempty"`
	Leechers    *int      `json:"leechers,omitempty"`
	DownloadURL string    `json:"download_url,omitempty"`
	MagnetURL   string    `json:"magnet_url,omitempty"`
	InfoURL     string    `json:"info_url,omitempty"`
	PublishDate time.Time `json:"publish_date"`
	Categories  []int     `json:"categories"`
}

// Search asks all indexers of Prowlarr for query, restricted to Newznab categories (all if none).
func (p *Prowlarr) Search(ctx context.Context, query string, categories []int) ([]Release, error) {
	q := url.Values{"query": {query}, "type": {"search"}, "limit": {"100"}}
	for _, c := range categories {
		q.Add("categories", strconv.Itoa(c))
	}
	var raw []struct {
		GUID        string    `json:"guid"`
		Title       string    `json:"title"`
		Indexer     string    `json:"indexer"`
		IndexerID   int       `json:"indexerId"`
		Protocol    string    `json:"protocol"`
		Size        int64     `json:"size"`
		Seeders     *int      `json:"seeders"`
		Leechers    *int      `json:"leechers"`
		DownloadURL string    `json:"downloadUrl"`
		MagnetURL   string    `json:"magnetUrl"`
		InfoURL     string    `json:"infoUrl"`
		PublishDate time.Time `json:"publishDate"`
		Categories  []struct {
			ID int `json:"id"`
		} `json:"categories"`
	}
	if err := p.get(ctx, "/api/v1/search", q, &raw); err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(raw))
	for _, r := range raw {
		rel := Release{GUID: r.GUID, Title: r.Title, Indexer: r.Indexer, IndexerID: r.IndexerID,
			Protocol: strings.ToLower(r.Protocol), Size: r.Size, Seeders: r.Seeders, Leechers: r.Leechers,
			DownloadURL: r.DownloadURL, MagnetURL: r.MagnetURL, InfoURL: r.InfoURL, PublishDate: r.PublishDate,
			Categories: []int{}}
		for _, c := range r.Categories {
			rel.Categories = append(rel.Categories, c.ID)
		}
		out = append(out, rel)
	}
	return out, nil
}
