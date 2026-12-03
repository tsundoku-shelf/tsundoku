package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// OPDS 2.0: JSON feeds (https://drafts.opds.io/opds-2.0).

const opdsJSONType = "application/opds+json"

type o2Feed struct {
	Metadata     o2Meta    `json:"metadata"`
	Links        []o2Link  `json:"links"`
	Navigation   []o2Link  `json:"navigation,omitempty"`
	Publications []o2Pub   `json:"publications,omitempty"`
	Groups       []o2Group `json:"groups,omitempty"`
}

type o2Meta struct {
	Title         string `json:"title"`
	NumberOfItems *int   `json:"numberOfItems,omitempty"`
	ItemsPerPage  *int   `json:"itemsPerPage,omitempty"`
	CurrentPage   *int   `json:"currentPage,omitempty"`
}

type o2Link struct {
	Href       string         `json:"href"`
	Type       string         `json:"type,omitempty"`
	Rel        string         `json:"rel,omitempty"`
	Title      string         `json:"title,omitempty"`
	Templated  bool           `json:"templated,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
}

type o2Group struct {
	Metadata     o2Meta   `json:"metadata"`
	Links        []o2Link `json:"links,omitempty"`
	Publications []o2Pub  `json:"publications"`
}

type o2Pub struct {
	Metadata o2PubMeta `json:"metadata"`
	Links    []o2Link  `json:"links"`
	Images   []o2Link  `json:"images,omitempty"`
}

type o2Contributor struct {
	Name string `json:"name"`
}

type o2Series struct {
	Name     string   `json:"name"`
	Position *float64 `json:"position,omitempty"`
	Links    []o2Link `json:"links,omitempty"`
}

type o2BelongsTo struct {
	Series []o2Series `json:"series"`
}

type o2PubMeta struct {
	Type          string          `json:"@type"`
	Title         string          `json:"title"`
	Author        []o2Contributor `json:"author,omitempty"`
	Identifier    string          `json:"identifier"`
	Modified      string          `json:"modified,omitempty"`
	Published     string          `json:"published,omitempty"`
	Language      []string        `json:"language,omitempty"`
	Publisher     string          `json:"publisher,omitempty"`
	Description   string          `json:"description,omitempty"`
	NumberOfPages *int            `json:"numberOfPages,omitempty"`
	BelongsTo     *o2BelongsTo    `json:"belongsTo,omitempty"`
}

func (o *opdsAPI) renderV2(w http.ResponseWriter, _ *http.Request, f *opdsFeed) {
	base := opdsV2.base()
	feed := o2Feed{Metadata: o2Meta{Title: f.title}}
	self := f.path
	if f.paged {
		self = f.pageHref(f.page)
	} else if len(f.query) > 0 {
		self += "?" + f.query.Encode()
	}
	feed.Links = append(feed.Links, o2Link{Rel: "self", Href: self, Type: opdsJSONType},
		o2Link{Rel: "start", Href: base + "/catalog", Type: opdsJSONType})
	if f.up != "" {
		feed.Links = append(feed.Links, o2Link{Rel: "up", Href: f.up, Type: opdsJSONType})
	}
	if f.root {
		feed.Links = append(feed.Links,
			o2Link{Rel: "search", Href: base + "/search{?query}", Type: opdsJSONType, Templated: true},
			o2Link{Rel: "alternate", Href: opdsV1.base() + "/catalog", Type: atomNavType, Title: "OPDS 1.2"})
	}
	if f.paged {
		last := f.lastPage()
		n, per, cur := f.total, opdsPageSize, f.page
		feed.Metadata.NumberOfItems, feed.Metadata.ItemsPerPage, feed.Metadata.CurrentPage = &n, &per, &cur
		feed.Links = append(feed.Links, o2Link{Rel: "first", Href: f.pageHref(1), Type: opdsJSONType})
		if f.page > 1 {
			feed.Links = append(feed.Links, o2Link{Rel: "previous", Href: f.pageHref(min(f.page-1, last)), Type: opdsJSONType})
		}
		if f.page < last {
			feed.Links = append(feed.Links, o2Link{Rel: "next", Href: f.pageHref(f.page + 1), Type: opdsJSONType})
		}
		feed.Links = append(feed.Links, o2Link{Rel: "last", Href: f.pageHref(last), Type: opdsJSONType})
	}
	for _, n := range f.navs {
		l := o2Link{Href: n.href, Title: n.title, Type: opdsJSONType, Rel: "subsection"}
		if n.thumb != "" {
			l.Properties = map[string]any{"thumbnail": n.thumb}
		}
		feed.Navigation = append(feed.Navigation, l)
	}
	for _, b := range f.books {
		feed.Publications = append(feed.Publications, o.publication(b))
	}
	for _, g := range f.groups {
		og := o2Group{Metadata: o2Meta{Title: g.title}, Publications: []o2Pub{},
			Links: []o2Link{{Rel: "self", Href: g.href, Type: opdsJSONType, Title: g.title}}}
		for _, b := range g.books {
			og.Publications = append(og.Publications, o.publication(b))
		}
		feed.Groups = append(feed.Groups, og)
	}

	w.Header().Set("Content-Type", opdsJSONType)
	_ = json.NewEncoder(w).Encode(feed)
}

func (o *opdsAPI) publication(b opdsBook) o2Pub {
	base := opdsV2.base()
	m := o2PubMeta{
		Type: "http://schema.org/Book", Title: b.Title, Identifier: fmt.Sprintf("urn:tsundoku:book:%d", b.ID),
		Modified: rfc3339(b.UpdatedAt, o.now()), Published: b.issued(),
	}
	if b.Language != nil && *b.Language != "" {
		m.Language = []string{*b.Language}
	}
	if b.Publisher != nil {
		m.Publisher = *b.Publisher
	}
	if b.Summary != nil {
		m.Description = *b.Summary
	}
	if b.PageCount != nil && *b.PageCount > 0 {
		m.NumberOfPages = b.PageCount
	}
	for _, a := range b.Authors {
		m.Author = append(m.Author, o2Contributor{Name: a})
	}
	if b.SeriesID != nil && b.SeriesTitle != nil {
		m.BelongsTo = &o2BelongsTo{Series: []o2Series{{Name: *b.SeriesTitle, Position: b.Number, Links: []o2Link{{
			Rel: "related", Href: fmt.Sprintf("%s/series/%d", base, *b.SeriesID), Type: opdsJSONType}}}}}
	}
	p := o2Pub{Metadata: m, Links: []o2Link{{Rel: relAcquisition, Href: fmt.Sprintf("%s/books/%d/file", base, b.ID), Type: opdsMime(b.Format)}}}
	if b.HasCover {
		p.Images = []o2Link{
			{Rel: "cover", Href: fmt.Sprintf("%s/books/%d/cover", base, b.ID), Type: "image/jpeg"},
			{Rel: "thumbnail", Href: fmt.Sprintf("%s/books/%d/thumbnail", base, b.ID), Type: "image/jpeg"},
		}
	}
	if b.streamable() {
		props := map[string]any{"numberOfItems": *b.PageCount}
		if page, at, ok := b.lastRead(); ok {
			props["lastRead"] = page
			props["lastReadDate"] = at
		}
		p.Links = append(p.Links, o2Link{Rel: relPSEStream, Type: "image/jpeg", Templated: true, Properties: props,
			Href: base + "/books/" + strconv.FormatInt(b.ID, 10) + "/pages/{pageNumber}?maxWidth={maxWidth}"})
	}
	return p
}
