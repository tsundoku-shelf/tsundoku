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

// A book page: h1 "Author: Title", a first paragraph that links the author page, an <ol> of facts ("Infos
// über das Buch", "Serie: Alcatraz 1", "Verlag", "Seiten", "Veröffentlichung" d.m.yyyy, "Buch-ISBN" with
// invisible direction marks), then h2 "Inhaltsangabe von ...": paragraphs, the first with the cover
// (<img data-src>). "Zurück zur Autorenseite" and "Ähnliche Bücher" end the text.

var reDMY = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})$`)

type bookPage struct {
	book       *metadata.BookMetadata
	authorSlug string // of the author page the book links to, "" if none
	seriesName string
}

// GetBook implements metadata.Provider; the ID is the slug of the page under /de/.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !validSlug(id) {
		return nil, metadata.ErrNotFound
	}
	b, err := p.bookPage(ctx, id)
	if err != nil {
		return nil, err
	}
	return b.book, nil
}

// bookPage reads a book page.
func (p *Provider) bookPage(ctx context.Context, slug string) (*bookPage, error) {
	if !validSlug(slug) {
		return nil, metadata.ErrNotFound
	}
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "/de/" + slug + "/", Header: scrape.PageHeader(acceptLang)})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, metadata.ErrNotFound
	}
	doc, err := scrape.Parse(resp.Body)
	if err != nil {
		return nil, blocked("the book page is not readable HTML")
	}
	h1 := scrape.Find(doc, scrape.Tag("h1"))
	author, title := splitBookTitle(scrape.Text(h1))
	if title == "" {
		return nil, blocked("the book page has no title (changed layout)")
	}

	out := &bookPage{book: &metadata.BookMetadata{}}
	b := out.book
	b.ExternalID = slug
	b.Title = title
	b.Language = "de"
	b.Links = []metadata.Link{{Name: "Bücherserien.de", URL: p.base + "/de/" + slug + "/"}}

	// The author's name as the page links it; the title prefix otherwise.
	for _, a := range scrape.FindAll(doc, scrape.Tag("a")) {
		t := scrape.Text(a)
		if s := slugOf(scrape.Attr(a, "href"), ""); s != "" && (strings.HasPrefix(t, "Zurück zur Autorenseite") || (author != "" && samePerson(t, author) && t != "")) {
			out.authorSlug = s
			if !strings.HasPrefix(t, "Zurück") {
				author = t
			}
			break
		}
	}
	if author != "" {
		b.Authors = []metadata.Person{{Name: author, Role: metadata.RoleAuthor}}
	}

	for _, li := range scrape.FindAll(doc, scrape.Tag("li")) {
		strong := scrape.Find(li, scrape.Tag("strong"))
		if strong == nil {
			continue
		}
		label := strings.TrimSpace(strings.TrimSuffix(scrape.Text(strong), ":"))
		value := strings.TrimSpace(strings.TrimPrefix(scrape.Text(li), scrape.Text(strong)))
		switch label {
		case "Serie":
			out.seriesName, b.SeriesIndex = splitSeries(value)
			b.SeriesName = out.seriesName
		case "Verlag":
			b.Publisher = value
		case "Seiten":
			b.PageCount, _ = strconv.Atoi(value)
		case "Veröffentlichung":
			b.ReleaseDate = date(value)
			b.Year = scrape.YearOf(b.ReleaseDate)
		case "Buch-ISBN", "ISBN":
			if b.ISBN == "" {
				b.ISBN = metadata.NormalizeISBN(value)
			}
		}
	}

	var imgs []string
	if h2 := summaryHeading(doc); h2 != nil {
		var paras []string
		for n := h2.NextSibling; n != nil; n = n.NextSibling {
			if n.Type != html.ElementNode {
				continue
			}
			t := scrape.Text(n)
			if n.Data == "h2" || n.Data == "h3" || strings.HasPrefix(t, "Zurück zur Autorenseite") || strings.HasPrefix(t, "Ähnliche Bücher") {
				break
			}
			if n.Data != "p" {
				continue
			}
			for _, img := range scrape.FindAll(n, scrape.Tag("img")) {
				if src := scrape.Attr(img, "data-src"); strings.HasPrefix(src, "http") {
					imgs = append(imgs, src)
				}
			}
			if t != "" {
				paras = append(paras, t)
			}
		}
		b.Summary = strings.Join(paras, "\n\n")
		// The site's own text, close to a publisher's blurb.
		b.SummaryKind = metadata.SummaryBlurb
	}
	if len(imgs) == 0 {
		if m := scrape.Find(doc, scrape.Tag("meta"), scrape.AttrIs("property", "og:image")); m != nil && strings.HasPrefix(scrape.Attr(m, "content"), "http") {
			imgs = append(imgs, scrape.Attr(m, "content"))
		}
	}
	b.CoverURLs = imgs[:min(len(imgs), 1)]
	return out, nil
}

// summaryHeading finds the h2 "Inhaltsangabe von ...".
func summaryHeading(doc *html.Node) *html.Node {
	for _, h := range scrape.FindAll(doc, scrape.Tag("h2")) {
		if strings.HasPrefix(scrape.Text(h), "Inhaltsangabe") {
			return h
		}
	}
	return nil
}

// splitSeries reads "Alcatraz 1": the name and, if the last word is a number, the position.
func splitSeries(v string) (string, *float64) {
	v = strings.TrimSpace(v)
	i := strings.LastIndexByte(v, ' ')
	if i < 0 {
		return v, nil
	}
	if n, err := strconv.ParseFloat(strings.TrimSpace(v[i+1:]), 64); err == nil && n > 0 {
		return strings.TrimSpace(v[:i]), &n
	}
	return v, nil
}

// date turns "5.5.2008" into "2008-05-05"; other forms are left to the scrape helper.
func date(v string) string {
	if m := reDMY.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if d >= 1 && d <= 31 && mo >= 1 && mo <= 12 {
			return m[3] + "-" + pad(mo) + "-" + pad(d)
		}
		return ""
	}
	return scrape.Date(v)
}

func pad(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
