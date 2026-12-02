// Package dnb is the metadata provider for the Deutsche Nationalbibliothek (https://www.dnb.de), the
// German national library. It reads MARC 21 records from the SRU interface and needs no key. The
// catalogue data is released under CC0. It is the best source for German editions, with exact titles,
// series volumes and publishers.
package dnb

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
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
	ID = "dnb"
	// DefaultBaseURL is the SRU endpoint, DefaultCoverURL the cover service of the library.
	DefaultBaseURL  = "https://services.dnb.de/sru/dnb"
	DefaultCoverURL = "https://portal.dnb.de/opac/mvb/cover"

	maxResults = 10
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Deutsche Nationalbibliothek", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:   metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:    "Catalogue of the German National Library; exact data on German editions. No key needed.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 1, Burst: 1},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL, DefaultCoverURL), nil
	}}
}

// Provider talks to the SRU interface of the DNB.
type Provider struct {
	c           *metadata.Client
	base, cover string
}

// New creates the provider; the URLs can point to a test server.
func New(c *metadata.Client, baseURL, coverURL string) *Provider {
	return &Provider{c: c, base: baseURL, cover: coverURL}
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

// The SRU answer. Names are matched without namespace, so it does not matter how the server
// prefixes them.
type sruResponse struct {
	Diagnostics []struct {
		URI     string `xml:"uri"`
		Message string `xml:"message"`
	} `xml:"diagnostics>diagnostic"`
	Records []marcRecord `xml:"records>record>recordData>record"`
}

type marcRecord struct {
	Leader        string         `xml:"leader"`
	ControlFields []controlField `xml:"controlfield"`
	DataFields    []dataField    `xml:"datafield"`
}

type controlField struct {
	Tag   string `xml:"tag,attr"`
	Value string `xml:",chardata"`
}

type dataField struct {
	Tag       string     `xml:"tag,attr"`
	Ind1      string     `xml:"ind1,attr"`
	Ind2      string     `xml:"ind2,attr"`
	Subfields []subfield `xml:"subfield"`
}

type subfield struct {
	Code  string `xml:"code,attr"`
	Value string `xml:",chardata"`
}

func (r *marcRecord) control(tag string) string {
	for _, f := range r.ControlFields {
		if f.Tag == tag {
			return strings.TrimSpace(f.Value)
		}
	}
	return ""
}

// fields returns the data fields with the tag.
func (r *marcRecord) fields(tag string) []dataField {
	var out []dataField
	for _, f := range r.DataFields {
		if f.Tag == tag {
			out = append(out, f)
		}
	}
	return out
}

// first returns the first value of a subfield of the first field with the tag.
func (r *marcRecord) first(tag, code string) string {
	for _, f := range r.fields(tag) {
		if v := f.sub(code); v != "" {
			return v
		}
	}
	return ""
}

func (f dataField) sub(code string) string {
	for _, s := range f.Subfields {
		if s.Code == code {
			return strings.TrimSpace(s.Value)
		}
	}
	return ""
}

func (f dataField) subs(code string) []string {
	var out []string
	for _, s := range f.Subfields {
		if s.Code == code && strings.TrimSpace(s.Value) != "" {
			out = append(out, strings.TrimSpace(s.Value))
		}
	}
	return out
}

// search runs a CQL query and returns the records.
func (p *Provider) search(ctx context.Context, cql string, max int, ttl time.Duration) ([]marcRecord, error) {
	v := url.Values{}
	v.Set("version", "1.1")
	v.Set("operation", "searchRetrieve")
	v.Set("query", cql)
	v.Set("recordSchema", "MARC21-xml")
	v.Set("maximumRecords", strconv.Itoa(max))
	resp, err := p.c.Do(ctx, metadata.Request{URL: p.base + "?" + v.Encode(), TTL: ttl,
		Header: http.Header{"Accept": {"application/xml, text/xml;q=0.9, */*;q=0.5"}}})
	if err != nil {
		return nil, err
	}
	if resp.Status == http.StatusNotFound {
		return nil, metadata.ErrNotFound
	}
	var r sruResponse
	if err := xml.Unmarshal(resp.Body, &r); err != nil {
		return nil, fmt.Errorf("invalid XML answer: %w", err)
	}
	if len(r.Diagnostics) > 0 && len(r.Records) == 0 {
		// A query the server does not understand: retrying does not help.
		return nil, metadata.Permanent(fmt.Errorf("SRU error: %s", strings.TrimSpace(r.Diagnostics[0].Message)))
	}
	return r.Records, nil
}

// cqlQuote makes a value safe inside a CQL string.
func cqlQuote(s string) string {
	s = strings.NewReplacer(`"`, " ", `\`, " ").Replace(s)
	return `"` + strings.Join(strings.Fields(s), " ") + `"`
}

// SearchBook implements metadata.Provider: by ISBN (num=), else by title and first author
// (tit=, per=), without a result by title alone. German records come first.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	var recs []marcRecord
	var err error
	if isbn := metadata.NormalizeISBN(q.ISBN); isbn != "" {
		recs, err = p.search(ctx, "num="+isbn, maxResults, p.c.SearchTTL())
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, err
		}
	}
	if len(recs) == 0 && strings.TrimSpace(q.Title) != "" {
		author := ""
		if len(q.Authors) > 0 {
			author = q.Authors[0]
		}
		for _, a := range []string{author, ""} {
			cql := "tit=" + cqlQuote(q.Title)
			if a != "" {
				cql += " and per=" + cqlQuote(a)
			}
			if recs, err = p.search(ctx, cql, maxResults, p.c.SearchTTL()); err != nil {
				if errors.Is(err, metadata.ErrNotFound) {
					err = nil
				}
				return nil, err
			}
			if len(recs) > 0 {
				break
			}
		}
	}
	var out []metadata.Candidate
	for i := range recs {
		m := p.book(&recs[i])
		if m.ExternalID == "" || m.Title == "" {
			continue
		}
		c := metadata.Candidate{Provider: ID, ExternalID: m.ExternalID, Title: m.Title, AltTitles: m.AltTitles, Year: m.Year,
			URL: "https://d-nb.info/" + m.ExternalID, Summary: metadata.Excerpt(m.Summary, 300)}
		for _, a := range m.Authors {
			if a.Role == metadata.RoleAuthor {
				c.Authors = append(c.Authors, a.Name)
			}
		}
		if m.ISBN != "" {
			c.ISBNs = []string{m.ISBN}
			c.CoverURL = p.coverURL(m.ISBN)
		}
		out = append(out, c)
	}
	// Prefer German records when the library is German or the language is not known.
	if l := q.Language; l == "" || metadata.LanguageCode(l) == "de" {
		german := map[string]bool{}
		for i := range recs {
			german[idn(&recs[i])] = language(&recs[i]) == "de"
		}
		slices.SortStableFunc(out, func(a, b metadata.Candidate) int {
			switch {
			case german[a.ExternalID] == german[b.ExternalID]:
				return 0
			case german[a.ExternalID]:
				return -1
			}
			return 1
		})
	}
	return out, nil
}

// GetBook implements metadata.Provider; the ID is the IDN of the record.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	if !reIDN.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	recs, err := p.search(ctx, "idn="+id, 1, 0)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, metadata.ErrNotFound
	}
	b := p.book(&recs[0])
	if b.ISBN != "" {
		// The cover service answers 200 with a page instead of an image if it has none.
		if u := p.coverURL(b.ISBN); p.hasCover(ctx, u) {
			b.CoverURLs = []string{u}
		}
	}
	return b, nil
}

func (p *Provider) coverURL(isbn string) string {
	return p.cover + "?isbn=" + url.QueryEscape(isbn)
}

// hasCover reports whether the cover URL serves an image. Failures count as "no cover": a cover is
// not worth failing the whole job for.
func (p *Provider) hasCover(ctx context.Context, u string) bool {
	resp, err := p.c.Do(ctx, metadata.Request{URL: u, NoCache: true, Header: http.Header{"Accept": {"image/*"}}})
	if err != nil || resp.Status != http.StatusOK || len(resp.Body) == 0 {
		return false
	}
	return strings.HasPrefix(http.DetectContentType(resp.Body), "image/")
}

func idn(r *marcRecord) string { return r.control("001") }

// language returns the ISO 639-1 code of the record: 041 $a, else positions 35 to 37 of field 008.
func language(r *marcRecord) string {
	for _, f := range r.fields("041") {
		for _, c := range f.subs("a") {
			if l := metadata.LanguageCode(c); l != "" {
				return l
			}
		}
	}
	if f := r.control("008"); len(f) >= 38 {
		return metadata.LanguageCode(f[35:38])
	}
	return ""
}

var (
	reIDN      = regexp.MustCompile(`^[0-9]{8,12}[0-9Xx]?$`)
	rePages    = regexp.MustCompile(`(\d+)\s*(?:S\.|Seiten|Seite|p\b|pages|Bl\.|Blatt)`)
	reTrailing = regexp.MustCompile(`[\s/:;,=+.]+$`)
)

// clean removes the ISBD punctuation that trails MARC subfields and the characters that mark
// non-sorting words ("¬Der¬ Hobbit").
func clean(s string) string {
	s = strings.NewReplacer("¬", "", "\u0098", "", "\u009c", "").Replace(s)
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "...") || strings.HasSuffix(s, ".)") {
		return strings.TrimSpace(strings.TrimRight(s, " /:;,="))
	}
	return strings.TrimSpace(reTrailing.ReplaceAllString(s, ""))
}

// cleanName removes ISBD punctuation but keeps the full stop of initials ("Tolkien, J. R. R.").
func cleanName(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), " ,;:/="))
}

// relators maps MARC relator codes (subfield $4) to roles; other contributors (readers, authors of
// forewords, ...) are not credited.
var relators = map[string]string{
	"aut": metadata.RoleAuthor, "cre": metadata.RoleAuthor, "edt": metadata.RoleEditor, "trl": metadata.RoleTranslator,
	"ill": metadata.RoleArtist, "art": metadata.RoleArtist, "cov": metadata.RoleCoverArtist,
}

// book maps a MARC 21 record to metadata.
func (p *Provider) book(r *marcRecord) *metadata.BookMetadata {
	b := &metadata.BookMetadata{}
	b.ExternalID = idn(r)

	// Title: 245 $a, with part number and part name ($n, $p); the subtitle ($b) is an alternative.
	if f := r.fields("245"); len(f) > 0 {
		main := clean(f[0].sub("a"))
		title := main
		for _, part := range append(f[0].subs("n"), f[0].subs("p")...) {
			title += ". " + clean(part)
		}
		b.Title = strings.TrimPrefix(title, ". ")
		if sub := clean(f[0].sub("b")); sub != "" {
			b.AltTitles = append(b.AltTitles, b.Title+" : "+sub)
		}
	}

	// People: 100 (main author) and 700 (further persons) with relator codes in $4.
	seen := map[string]bool{}
	hasMain := len(r.fields("100")) > 0
	for _, tag := range []string{"100", "700"} {
		for _, f := range r.fields(tag) {
			name := metadata.InvertName(cleanName(f.sub("a")))
			if name == "" {
				continue
			}
			role, known := "", false
			for _, code := range f.subs("4") {
				code = strings.TrimPrefix(strings.ToLower(code), "http://id.loc.gov/vocabulary/relators/")
				if rr, ok := relators[code]; ok {
					role, known = rr, true
					break
				}
			}
			if len(f.subs("4")) == 0 {
				switch {
				case tag == "100" || !hasMain:
					role, known = metadata.RoleAuthor, true
				default:
					known = false
				}
			}
			if !known || role == "" || seen[name+"|"+role] {
				continue
			}
			seen[name+"|"+role] = true
			b.Authors = append(b.Authors, metadata.Person{Name: name, Role: role})
		}
	}

	// Publisher and date: 264 with second indicator 1 (publication), else any 264, else 260.
	var pub *dataField
	for _, tag := range []string{"264", "260"} {
		for _, f := range r.fields(tag) {
			f := f
			if pub == nil || (tag == "264" && f.Ind2 == "1" && pub.Ind2 != "1") {
				pub = &f
			}
		}
		if pub != nil {
			break
		}
	}
	if pub != nil {
		b.Publisher = clean(pub.sub("b"))
		b.ReleaseDate = metadata.NormalizeDate(pub.sub("c"))
		b.Year = atoi(b.ReleaseDate)
	}

	// ISBN: 020 $a; qualifiers such as "(Pb.)" follow the number.
	for _, f := range r.fields("020") {
		for _, v := range append(f.subs("a"), f.subs("9")...) {
			if n := metadata.NormalizeISBN(strings.Fields(v + " ")[0]); n != "" && b.ISBN == "" {
				b.ISBN = n
			}
		}
	}

	// Series: 830 (series added entry) is the authorized form; 490 is the statement as printed.
	for _, tag := range []string{"830", "490"} {
		for _, f := range r.fields(tag) {
			if name := clean(f.sub("a")); name != "" && b.SeriesName == "" {
				b.SeriesName = name
				b.SeriesIndex = metadata.ParseVolume(f.sub("v"))
			}
		}
	}

	b.Language = language(r)
	for _, f := range r.fields("520") {
		if s := metadata.PlainText(strings.Join(f.subs("a"), "\n\n")); s != "" {
			b.Summary = s
			break
		}
	}
	for _, f := range r.fields("300") {
		if m := rePages.FindStringSubmatch(f.sub("a")); m != nil {
			b.PageCount, _ = strconv.Atoi(m[1])
			break
		}
	}
	if b.ExternalID != "" {
		b.Links = []metadata.Link{{Name: "Deutsche Nationalbibliothek", URL: "https://d-nb.info/" + b.ExternalID}}
	}
	return b
}

func atoi(s string) int {
	if len(s) < 4 {
		return 0
	}
	n, _ := strconv.Atoi(s[:4])
	return n
}
