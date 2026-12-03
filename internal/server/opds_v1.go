package server

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
)

// OPDS 1.2: Atom feeds. Namespaced names are written with their prefix (xml:"dc:language") because
// encoding/xml cannot choose prefixes itself; the feed element declares them.

const (
	atomNavType = "application/atom+xml;profile=opds-catalog;kind=navigation"
	atomAcqType = "application/atom+xml;profile=opds-catalog;kind=acquisition"

	relAcquisition = "http://opds-spec.org/acquisition"
	relImage       = "http://opds-spec.org/image"
	relThumbnail   = "http://opds-spec.org/image/thumbnail"
	relPSEStream   = "http://vaemendis.net/opds-pse/stream"
)

type atomFeed struct {
	XMLName      xml.Name `xml:"feed"`
	Xmlns        string   `xml:"xmlns,attr"`
	XmlnsDC      string   `xml:"xmlns:dc,attr"`
	XmlnsOS      string   `xml:"xmlns:opensearch,attr"`
	XmlnsPSE     string   `xml:"xmlns:pse,attr"`
	ID           string   `xml:"id"`
	Title        string   `xml:"title"`
	Updated      string   `xml:"updated"`
	Author       atomAuthor
	Links        []atomLink  `xml:"link"`
	TotalResults string      `xml:"opensearch:totalResults,omitempty"`
	ItemsPerPage string      `xml:"opensearch:itemsPerPage,omitempty"`
	StartIndex   string      `xml:"opensearch:startIndex,omitempty"`
	Entries      []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	XMLName xml.Name `xml:"author"`
	Name    string   `xml:"name"`
}

type atomLink struct {
	Rel          string `xml:"rel,attr,omitempty"`
	Href         string `xml:"href,attr"`
	Type         string `xml:"type,attr,omitempty"`
	Title        string `xml:"title,attr,omitempty"`
	PSECount     string `xml:"pse:count,attr,omitempty"`
	PSELastRead  string `xml:"pse:lastRead,attr,omitempty"`
	PSELastReadD string `xml:"pse:lastReadDate,attr,omitempty"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type atomEntry struct {
	ID        string       `xml:"id"`
	Title     string       `xml:"title"`
	Updated   string       `xml:"updated"`
	Authors   []atomAuthor `xml:"author"`
	Language  string       `xml:"dc:language,omitempty"`
	Issued    string       `xml:"dc:issued,omitempty"`
	Publisher string       `xml:"dc:publisher,omitempty"`
	Summary   *atomText    `xml:"summary"`
	Content   *atomText    `xml:"content"`
	Links     []atomLink   `xml:"link"`
}

func (o *opdsAPI) renderV1(w http.ResponseWriter, r *http.Request, f *opdsFeed) {
	now := o.now().UTC().Format("2006-01-02T15:04:05Z")
	typ := atomNavType
	if f.acq {
		typ = atomAcqType
	}
	feed := atomFeed{
		Xmlns: "http://www.w3.org/2005/Atom", XmlnsDC: "http://purl.org/dc/terms/",
		XmlnsOS: "http://a9.com/-/spec/opensearch/1.1/", XmlnsPSE: "http://vaemendis.net/opds-pse/1.0",
		ID: f.id, Title: f.title, Updated: now, Author: atomAuthor{Name: "Tsundoku"},
	}
	self := f.path
	if f.paged {
		self = f.pageHref(f.page)
	} else if len(f.query) > 0 {
		self += "?" + f.query.Encode()
	}
	base := opdsV1.base()
	feed.Links = append(feed.Links,
		atomLink{Rel: "self", Href: self, Type: typ},
		atomLink{Rel: "start", Href: base + "/catalog", Type: atomNavType})
	if f.up != "" {
		feed.Links = append(feed.Links, atomLink{Rel: "up", Href: f.up, Type: atomNavType})
	}
	if f.root {
		feed.Links = append(feed.Links,
			atomLink{Rel: "search", Href: base + "/search.xml", Type: "application/opensearchdescription+xml", Title: "Search"},
			atomLink{Rel: "search", Href: base + "/search?q={searchTerms}", Type: atomAcqType, Title: "Search"},
			atomLink{Rel: "alternate", Href: opdsV2.base() + "/catalog", Type: opdsJSONType, Title: "OPDS 2.0"})
	}
	if f.paged {
		last := f.lastPage()
		feed.TotalResults = strconv.Itoa(f.total)
		feed.ItemsPerPage = strconv.Itoa(opdsPageSize)
		feed.StartIndex = strconv.Itoa((f.page-1)*opdsPageSize + 1)
		feed.Links = append(feed.Links, atomLink{Rel: "first", Href: f.pageHref(1), Type: typ})
		if f.page > 1 {
			feed.Links = append(feed.Links, atomLink{Rel: "previous", Href: f.pageHref(min(f.page-1, last)), Type: typ})
		}
		if f.page < last {
			feed.Links = append(feed.Links, atomLink{Rel: "next", Href: f.pageHref(f.page + 1), Type: typ})
		}
		feed.Links = append(feed.Links, atomLink{Rel: "last", Href: f.pageHref(last), Type: typ})
	}

	for _, n := range f.navs {
		t := atomNavType
		if n.acq {
			t = atomAcqType
		}
		e := atomEntry{ID: n.id, Title: n.title, Updated: now,
			Links: []atomLink{{Rel: "subsection", Href: n.href, Type: t}}}
		if n.summary != "" {
			e.Content = &atomText{Type: "text", Text: n.summary}
		}
		if n.thumb != "" {
			e.Links = append(e.Links, atomLink{Rel: relThumbnail, Href: n.thumb, Type: "image/jpeg"},
				atomLink{Rel: relImage, Href: n.thumb, Type: "image/jpeg"})
		}
		feed.Entries = append(feed.Entries, e)
	}
	for _, b := range f.books {
		feed.Entries = append(feed.Entries, o.bookEntryV1(b, now))
	}

	w.Header().Set("Content-Type", typ+"; charset=utf-8")
	out, err := xml.Marshal(feed)
	if err != nil {
		serverError(w, err)
		return
	}
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}

func (o *opdsAPI) bookEntryV1(b opdsBook, now string) atomEntry {
	base := opdsV1.base()
	e := atomEntry{
		ID:      fmt.Sprintf("urn:tsundoku:book:%d", b.ID),
		Title:   b.Title,
		Updated: rfc3339(b.UpdatedAt, o.now()),
		Issued:  b.issued(),
	}
	if b.Language != nil {
		e.Language = *b.Language
	}
	if b.Publisher != nil {
		e.Publisher = *b.Publisher
	}
	if b.Summary != nil && *b.Summary != "" {
		e.Summary = &atomText{Type: "text", Text: *b.Summary}
	}
	for _, a := range b.Authors {
		e.Authors = append(e.Authors, atomAuthor{Name: a})
	}
	e.Links = append(e.Links, atomLink{Rel: relAcquisition, Href: fmt.Sprintf("%s/books/%d/file", base, b.ID), Type: opdsMime(b.Format)})
	if b.HasCover {
		e.Links = append(e.Links,
			atomLink{Rel: relImage, Href: fmt.Sprintf("%s/books/%d/cover", base, b.ID), Type: "image/jpeg"},
			atomLink{Rel: relThumbnail, Href: fmt.Sprintf("%s/books/%d/thumbnail", base, b.ID), Type: "image/jpeg"})
	}
	if b.streamable() {
		l := atomLink{Rel: relPSEStream, Type: "image/jpeg", PSECount: strconv.Itoa(*b.PageCount),
			Href: fmt.Sprintf("%s/books/%d/pages/{pageNumber}?maxWidth={maxWidth}", base, b.ID)}
		if p, at, ok := b.lastRead(); ok {
			l.PSELastRead = strconv.Itoa(p)
			l.PSELastReadD = at
		}
		e.Links = append(e.Links, l)
	}
	if b.SeriesID != nil {
		title := ""
		if b.SeriesTitle != nil {
			title = *b.SeriesTitle
		}
		e.Links = append(e.Links, atomLink{Rel: "related", Href: fmt.Sprintf("%s/series/%d", base, *b.SeriesID),
			Type: atomAcqType, Title: title})
	}
	return e
}
