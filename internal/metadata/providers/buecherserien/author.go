package buecherserien

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

// An author page is one article: h1 "Romane von X in der richtigen Reihenfolge", then h2 sections. A
// series section is an h2 "<Name> in der richtigen Reihenfolge:" (the id for the table of contents is on
// <span class="ez-toc-section"> inside) followed by an <ol> with the volumes and perhaps an <ul> with
// extras. Other sections (about the author, "Weitere Bücher von X", a <ul> only: parts of a series by
// other authors) are not series with numbered volumes.

var (
	reRule     = regexp.MustCompile(`(?i)\s*in der richtigen Reihenfolge\s*:?\s*$`)
	reParens   = regexp.MustCompile(`^(.*?)\s*\(([^()]+)\)$`)
	reAuthorH1 = regexp.MustCompile(`(?i)\bvon\s+(.+?)\s+in der richtigen Reihenfolge`)
	reYearNote = regexp.MustCompile(`^(.*?)\s*\((\d{4})\b[^)]*\)`)
	reNote     = regexp.MustCompile(`(?i)\s*\((?:noch nicht übersetzt|nicht erhältlich)[^)]*\)\s*$`)
	reReview   = regexp.MustCompile(`\s+Rezension$`)
)

type volume struct {
	number float64
	title  string
	year   int
	slug   string // of the book page, "" without a link
}

type section struct {
	anchor string
	title  string
	alt    []string
	vols   []volume
}

type authorPage struct {
	name     string
	sections []section
}

// seriesName cleans a heading: "Die Nebelgeboren-Reihe (Mistborn-Series) in der richtigen Reihenfolge:" is
// the title "Die Nebelgeboren-Reihe" with the alternative title "Mistborn-Series".
func seriesName(heading string) (title string, alt []string) {
	t := strings.TrimSpace(strings.Trim(reRule.ReplaceAllString(scrape.Clean(heading), ""), ": "))
	if m := reParens.FindStringSubmatch(t); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1]), []string{strings.TrimSpace(m[2])}
	}
	return t, nil
}

// parseVolume reads <li>: "Title (2008)", "Title (2009, nicht erhältlich)", "Title(2008)" and an optional link.
func parseVolume(li *html.Node, n int) volume {
	v := volume{number: float64(n)}
	for _, a := range scrape.FindAll(li, scrape.Tag("a")) {
		if s := slugOf(scrape.Attr(a, "href"), "/de"); s != "" && !strings.EqualFold(scrape.Text(a), "Rezension") {
			v.slug = s
			break
		}
	}
	text := scrape.Text(li)
	if m := reYearNote.FindStringSubmatch(text); m != nil {
		v.title = strings.TrimSpace(m[1])
		v.year, _ = strconv.Atoi(m[2])
	} else {
		v.title = strings.TrimSpace(reNote.ReplaceAllString(reReview.ReplaceAllString(text, ""), ""))
	}
	return v
}

// parseAuthor reads an author page.
func parseAuthor(doc *html.Node) *authorPage {
	ap := &authorPage{}
	if h1 := scrape.Find(doc, scrape.Tag("h1")); h1 != nil {
		if m := reAuthorH1.FindStringSubmatch(scrape.Text(h1)); m != nil {
			ap.name = strings.TrimSpace(m[1])
		}
	}
	root := scrape.Find(doc, scrape.Class("entry-content"))
	if root == nil {
		root = doc
	}
	cur := -1 // index of the series section that the lists belong to
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "script", "style", "ul":
				// An <ul> holds extras and the books of other authors: not numbered volumes.
			case "h2":
				cur = -1
				heading := scrape.Text(c)
				if !strings.Contains(strings.ToLower(heading), "in der richtigen reihenfolge") {
					break
				}
				anchor := scrape.Attr(scrape.Find(c, scrape.Tag("span"), scrape.Class("ez-toc-section")), "id")
				if anchor == "" {
					anchor = scrape.Attr(c, "id")
				}
				title, alt := seriesName(heading)
				if !reAnchor.MatchString(anchor) || title == "" {
					break
				}
				ap.sections = append(ap.sections, section{anchor: anchor, title: title, alt: alt})
				cur = len(ap.sections) - 1
			case "ol":
				// The first <ol> of a section is the list of numbered volumes.
				if cur >= 0 && len(ap.sections[cur].vols) == 0 {
					for _, li := range directItems(c) {
						s := &ap.sections[cur]
						s.vols = append(s.vols, parseVolume(li, len(s.vols)+1))
					}
				}
			default:
				if !scrape.Class("buech-content")(c) { // not the ads
					walk(c)
				}
			}
		}
	}
	walk(root)
	return ap
}

func directItems(list *html.Node) []*html.Node {
	var out []*html.Node
	for c := list.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "li" {
			out = append(out, c)
		}
	}
	return out
}

// find returns the series section with the anchor.
func (ap *authorPage) find(anchor string) *section {
	for i := range ap.sections {
		if ap.sections[i].anchor == anchor {
			return &ap.sections[i]
		}
	}
	return nil
}

// author reads an author page by its slug; 404 is ErrNotFound.
func (p *Provider) author(ctx context.Context, slug string) (*authorPage, error) {
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/" + slug + "/", Header: scrape.PageHeader(acceptLang)})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, metadata.ErrNotFound
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the author page is not readable HTML")
	}
	ap := parseAuthor(doc)
	if scrape.Find(doc, scrape.Tag("h1")) == nil {
		return nil, blocked("the author page has no heading (changed layout)")
	}
	return ap, nil
}

func (s *section) firstYear() int {
	if len(s.vols) > 0 {
		return s.vols[0].year
	}
	return 0
}

// SearchSeries implements metadata.Provider. The site finds neither series names nor long titles, so:
//
//  1. the book search (/de/) with the title (and, if that finds nothing and the title is long, its first
//     words); the page of the best hit links its author and names its series ("Serie: Alcatraz 1");
//  2. without such a link, and if the author is known, the author search on the main site;
//  3. the author page, whose series sections are compared with the title and the series of the book.
//
// That is at most four requests (book search, a second search, the book page or the author search, the
// author page); the answers are cached.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		return nil, nil
	}
	var slug, bookSeries string
	hits, err := p.searchBooks(ctx, title)
	if err != nil {
		return nil, err
	}
	if best := bestHit(hits, title, q.Authors); best != nil && slugOf(best.url, "/de") != "" {
		b, err := p.bookPage(ctx, slugOf(best.url, "/de"))
		if err != nil && err != metadata.ErrNotFound {
			return nil, err
		}
		if b != nil {
			slug, bookSeries = b.authorSlug, b.seriesName
		}
	}
	if slug == "" && len(q.Authors) > 0 && strings.TrimSpace(q.Authors[0]) != "" {
		slug, err = p.authorSlug(ctx, q.Authors[0])
		if err != nil {
			return nil, err
		}
	}
	if slug == "" {
		return nil, nil
	}
	ap, err := p.author(ctx, slug)
	if err == metadata.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := append([]string{title}, q.AltTitles...)
	if bookSeries != "" {
		names = append(names, bookSeries)
	}
	var out []metadata.Candidate
	for i := range ap.sections {
		s := &ap.sections[i]
		if len(s.vols) == 0 || !matchesAny(s, names) {
			continue
		}
		c := metadata.Candidate{
			Provider: ID, ExternalID: slug + "#" + s.anchor, Title: s.title, AltTitles: s.alt,
			Year: s.firstYear(), SeriesCount: len(s.vols), Language: "de",
			URL: p.base + "/" + slug + "/#" + s.anchor,
		}
		if ap.name != "" {
			c.Authors = []string{ap.name}
		}
		out = append(out, c)
	}
	return out, nil
}

// matchesAny is true if the title or an alternative title of the section is the same name as one of names.
func matchesAny(s *section, names []string) bool {
	for _, n := range names {
		for _, t := range append([]string{s.title}, s.alt...) {
			if sameName(n, t) {
				return true
			}
		}
	}
	return false
}

// bestHit picks the book hit to read: the one by the wanted author if there is one, else the title that is
// most like the query.
func bestHit(hits []hit, title string, authors []string) *hit {
	var best *hit
	bestScore := -1.0
	for i := range hits {
		a, t := splitBookTitle(hits[i].title)
		score := metadata.TitleSimilarity(title, t)
		for _, w := range authors {
			if a != "" && samePerson(a, w) {
				score += 1
				break
			}
		}
		if score > bestScore {
			best, bestScore = &hits[i], score
		}
	}
	return best
}

// authorSlug finds the author page of a name with the search of the main site.
func (p *Provider) authorSlug(ctx context.Context, name string) (string, error) {
	hits, err := p.search(ctx, "", name)
	if err != nil {
		return "", err
	}
	for _, h := range hits {
		if !strings.Contains(strings.ToLower(h.title), "in der richtigen reihenfolge") {
			continue
		}
		if s := slugOf(h.url, ""); s != "" && samePerson(name, authorOfTitle(h.title)) {
			return s, nil
		}
	}
	return "", nil
}

// authorOfTitle is the name in "Romane von X in der richtigen Reihenfolge".
func authorOfTitle(t string) string {
	if m := reAuthorH1.FindStringSubmatch(t); m != nil {
		return m[1]
	}
	return t
}

// GetSeries implements metadata.Provider; the ID is "<author slug>#<anchor>". The summary and the cover
// are those of the first volume's page, if it has one.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	slug, anchor, ok := strings.Cut(id, "#")
	if !ok || !validSlug(slug) || !reAnchor.MatchString(anchor) {
		return nil, metadata.ErrNotFound
	}
	ap, err := p.author(ctx, slug)
	if err != nil {
		return nil, err
	}
	s := ap.find(anchor)
	if s == nil || len(s.vols) == 0 {
		return nil, metadata.ErrNotFound
	}
	m := &metadata.SeriesMetadata{}
	m.ExternalID = id
	m.Title, m.AltTitles = s.title, s.alt
	m.Language = "de"
	m.Year = s.firstYear()
	if ap.name != "" {
		m.Authors = []metadata.Person{{Name: ap.name, Role: metadata.RoleAuthor}}
	}
	m.Links = []metadata.Link{{Name: "Bücherserien.de", URL: p.base + "/" + slug + "/#" + anchor}}
	for _, v := range s.vols {
		vm := metadata.VolumeMetadata{Number: v.number, Title: v.title}
		if v.year > 0 {
			vm.ReleaseDate = strconv.Itoa(v.year)
		}
		m.Volumes = append(m.Volumes, vm)
	}
	m.TotalVolumes = len(s.vols)
	// No status: the site does not say whether a series is finished.
	if first := s.vols[0]; first.slug != "" {
		b, err := p.bookPage(ctx, first.slug)
		if err != nil && err != metadata.ErrNotFound {
			return nil, err
		}
		if b != nil {
			m.Summary, m.SummaryKind = b.book.Summary, metadata.SummaryBlurb
			m.CoverURLs = b.book.CoverURLs
		}
	}
	return m, nil
}
