package goodreads

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

// Series. The page of a series (/series/45175-harry-potter) is an old-style server-rendered page
// whose data sits in React props: <div data-react-class="ReactComponents.SeriesHeader"
// data-react-props='{...}'> with the title ("Harry Potter Series"), the count ("7 primary works • 10
// total works") and the description; one or more ReactComponents.SeriesList blocks with the books
// (the shape of the auto-complete items plus the position in seriesHeaders: "Book 1", "Book 0.5", a
// range "Book 1-7" for box sets); and FullPagePaginationControls with numWorks and perPage.
//
// The external ID of a series is what follows /series/ in its address ("45175-harry-potter").
// A series search asks the book search and reads the first series of the books it finds.

const (
	searchBooks    = 3 // book pages read for a series search
	maxSeriesPages = 5 // pages of 100 works
)

var (
	reSeriesID    = regexp.MustCompile(`^\d+(?:-[A-Za-z0-9_%.~-]*)?$`)
	reSeriesPath  = regexp.MustCompile(`/series/(\d+(?:-[A-Za-z0-9_%.~-]*)?)`)
	rePrimary     = regexp.MustCompile(`(?i)(\d+)\s+primary\s+works?`)
	reBookNumber  = regexp.MustCompile(`(?i)^Book\s+(\d+)$`)
	reSeriesTitle = regexp.MustCompile(`\s+Series$`)
	reDate        = regexp.MustCompile(`^\d{4}(?:-\d{2}(?:-\d{2})?)?$`)
)

// SearchSeries implements metadata.Provider. The book search with the series title gives books; the
// pages of the first few say which series they belong to (the first of their series), and books of
// the same series are one candidate.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		return nil, nil
	}
	query := title
	if len(q.Authors) > 0 {
		query += " " + q.Authors[0]
	}
	hits, err := p.autoComplete(ctx, query, searchBooks)
	if err != nil {
		return nil, err
	}
	var out []metadata.Candidate
	seen := map[string]bool{}
	for _, h := range hits {
		resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/book/show/" + h.BookID, Header: header("")})
		if err != nil {
			return nil, err
		}
		if resp.Status == 404 {
			continue
		}
		doc, err := scrape.Parse(resp.Body)
		if err != nil {
			return nil, blocked("the book page is not readable HTML")
		}
		name, id := seriesOfBook(doc, h.BookID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		c := metadata.Candidate{Provider: ID, ExternalID: id, Title: name, CoverURL: scrape.StripSize(h.ImageURL), URL: p.base + "/series/" + id}
		if a := strings.TrimSpace(h.Author.Name); a != "" {
			c.Authors = []string{a}
		}
		out = append(out, c)
	}
	return out, nil
}

// seriesOfBook returns the name and the external ID of the first series of a book page.
func seriesOfBook(doc *html.Node, bookID string) (name, id string) {
	state := apolloState(doc)
	for key, v := range state {
		if !strings.HasPrefix(key, "Book:") {
			continue
		}
		var b apolloBook
		if json.Unmarshal(v, &b) != nil || looseString(b.LegacyID) != bookID || len(b.BookSeries) == 0 {
			continue
		}
		var s struct {
			Title  string `json:"title"`
			WebURL string `json:"webUrl"`
		}
		if raw, ok := state[b.BookSeries[0].Series.Ref]; !ok || json.Unmarshal(raw, &s) != nil {
			return "", ""
		}
		u, err := url.Parse(s.WebURL)
		if err != nil {
			return "", ""
		}
		if m := reSeriesPath.FindStringSubmatch(u.Path); m != nil && strings.TrimSpace(s.Title) != "" {
			return strings.TrimSpace(s.Title), m[1]
		}
	}
	return "", ""
}

type seriesBook struct {
	BookID        string          `json:"bookId"`
	ImageURL      string          `json:"imageUrl"`
	Title         string          `json:"title"`
	BookTitleBare string          `json:"bookTitleBare"`
	NumPages      int             `json:"numPages"`
	PublicationDt json.RawMessage `json:"publicationDate"`
	Author        struct {
		Name string `json:"name"`
	} `json:"author"`
}

// GetSeries implements metadata.Provider; the ID is "45175-harry-potter" (the slug is optional).
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	if !reSeriesID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var (
		header1    struct{ title, summary string }
		primary    int
		pages      = 1
		books      []seriesBook
		positions  []string
		haveHeader bool
	)
	for page := 1; page <= pages && page <= maxSeriesPages; page++ {
		u := p.base + "/series/" + id
		if page > 1 {
			u += "?page=" + strconv.Itoa(page)
		}
		resp, err := p.c.Do(ctx, metadata.Request{URL: u, Header: header("")})
		if err != nil {
			return nil, err
		}
		if resp.Status == 404 {
			return nil, metadata.ErrNotFound
		}
		doc, err := scrape.Parse(resp.Body)
		if err != nil {
			return nil, blocked("the series page is not readable HTML")
		}
		if page == 1 {
			var hp struct {
				Title       string `json:"title"`
				Subtitle    string `json:"subtitle"`
				Description struct {
					HTML          string `json:"html"`
					TruncatedHTML string `json:"truncatedHtml"`
				} `json:"description"`
			}
			if !reactProps(doc, "ReactComponents.SeriesHeader", &hp) || strings.TrimSpace(hp.Title) == "" {
				return nil, blocked("the series page has no header (changed layout or consent wall)")
			}
			haveHeader = true
			header1.title = strings.TrimSpace(reSeriesTitle.ReplaceAllString(strings.TrimSpace(hp.Title), ""))
			desc := hp.Description.HTML
			if desc == "" {
				desc = hp.Description.TruncatedHTML
			}
			header1.summary = metadata.PlainText(desc)
			if m := rePrimary.FindStringSubmatch(hp.Subtitle); m != nil {
				primary, _ = strconv.Atoi(m[1])
			}
			var pg struct {
				NumWorks int `json:"numWorks"`
				PerPage  int `json:"perPage"`
			}
			if reactProps(doc, "ReactComponents.FullPagePaginationControls", &pg) && pg.PerPage > 0 && pg.NumWorks > pg.PerPage {
				pages = (pg.NumWorks + pg.PerPage - 1) / pg.PerPage
			}
		}
		for _, n := range scrape.FindAll(doc, scrape.Tag("div"), scrape.AttrIs("data-react-class", "ReactComponents.SeriesList")) {
			var lp struct {
				Series []struct {
					Book seriesBook `json:"book"`
				} `json:"series"`
				SeriesHeaders []string `json:"seriesHeaders"`
			}
			if json.Unmarshal([]byte(scrape.Attr(n, "data-react-props")), &lp) != nil {
				continue
			}
			for i, it := range lp.Series {
				pos := ""
				if i < len(lp.SeriesHeaders) {
					pos = lp.SeriesHeaders[i]
				}
				books = append(books, it.Book)
				positions = append(positions, pos)
			}
		}
	}
	if !haveHeader || header1.title == "" {
		return nil, blocked("the series page has no header (changed layout or consent wall)")
	}

	s := &metadata.SeriesMetadata{}
	s.ExternalID = id
	s.Title = header1.title
	s.Summary = header1.summary
	s.SummaryKind = metadata.SummaryBlurb
	s.Links = []metadata.Link{{Name: "Goodreads", URL: p.base + "/series/" + id}}

	// Only "Book N" with a whole number is a volume: box sets ("Book 1-7") and novellas ("Book 0.5")
	// are not.
	seen := map[float64]bool{}
	var first *seriesBook
	firstNum := 0.0
	for i, b := range books {
		m := reBookNumber.FindStringSubmatch(strings.TrimSpace(positions[i]))
		if m == nil {
			continue
		}
		n, _ := strconv.ParseFloat(m[1], 64)
		if n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		v := metadata.VolumeMetadata{Number: n, Title: strings.TrimSpace(b.BookTitleBare), PageCount: b.NumPages, CoverURL: scrape.StripSize(strings.TrimSpace(b.ImageURL))}
		if v.Title == "" {
			v.Title = stripSeries(b.Title)
		}
		if a := strings.TrimSpace(b.Author.Name); a != "" {
			v.Authors = []string{a}
		}
		if d := looseString(b.PublicationDt); reDate.MatchString(d) {
			v.ReleaseDate = d
		}
		s.Volumes = append(s.Volumes, v)
		if first == nil || n < firstNum {
			bb := b
			first, firstNum = &bb, n
		}
	}
	slices.SortFunc(s.Volumes, func(a, b metadata.VolumeMetadata) int { return cmp.Compare(a.Number, b.Number) })
	s.TotalVolumes = primary
	if s.TotalVolumes == 0 {
		s.TotalVolumes = len(s.Volumes)
	}
	if first == nil && len(books) > 0 {
		first = &books[0]
	}
	if first != nil {
		if a := strings.TrimSpace(first.Author.Name); a != "" {
			s.Authors = []metadata.Person{{Name: a, Role: metadata.RoleAuthor}}
		}
		if c := scrape.StripSize(strings.TrimSpace(first.ImageURL)); c != "" {
			s.CoverURLs = []string{c}
		}
		if d := looseString(first.PublicationDt); reDate.MatchString(d) {
			s.Year = scrape.YearOf(d)
		}
	}
	return s, nil
}

// reactProps decodes data-react-props of the first element with the data-react-class.
func reactProps(doc *html.Node, class string, out any) bool {
	n := scrape.Find(doc, scrape.AttrIs("data-react-class", class))
	return n != nil && json.Unmarshal([]byte(scrape.Attr(n, "data-react-props")), out) == nil
}
