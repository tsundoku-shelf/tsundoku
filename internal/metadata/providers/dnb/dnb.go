// Package dnb is the metadata provider for the Deutsche Nationalbibliothek (https://www.dnb.de), the
// German national library. It reads MARC 21 records from the SRU interface and needs no key. The
// catalogue data is released under CC0. It is the best source for German editions, with exact titles,
// series volumes and publishers. The records have no summary; the publisher's blurb is fetched from
// the DNB's own blurb service or d-nb.info. The cover service of the DNB sometimes asks for a
// browser check instead of delivering an image, so covers are only offered with search candidates
// (where a missing image costs nothing); GetBook has none, so the merge never counts on a DNB cover.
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

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

const (
	// ID is the provider ID.
	ID = "dnb"
	// DefaultBaseURL is the SRU endpoint.
	DefaultBaseURL = "https://services.dnb.de/sru/dnb"
	// blurbHost is the only host blurbs are fetched from.
	blurbHost = "services.dnb.de"
	// docHost serves the documents of a record, e.g. https://d-nb.info/{IDN}/04.
	docHost = "d-nb.info"

	maxResults = 10
)

// Info describes the provider.
func Info() metadata.Info {
	return metadata.Info{
		ID: ID, Name: "Deutsche Nationalbibliothek", MediaTypes: []metadata.MediaType{metadata.MediaBook},
		Capabilities:   metadata.Capabilities{BookSearch: true, ISBNLookup: true},
		Description:    "Catalogue of the German National Library; exact data and blurbs of German editions; covers only for manual search. No key needed.",
		DefaultEnabled: true,
		Rate:           metadata.Rate{PerSecond: 1, Burst: 1},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return New(env.Client, DefaultBaseURL), nil
	}}
}

// Provider talks to the SRU interface of the DNB.
type Provider struct {
	c    *metadata.Client
	base string
}

// New creates the provider; the SRU URL can point to a test server.
func New(c *metadata.Client, baseURL string) *Provider {
	return &Provider{c: c, base: baseURL}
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
		c.FillFrom(m)
		for _, a := range m.Authors {
			if a.Role == metadata.RoleAuthor {
				c.Authors = append(c.Authors, a.Name)
			}
		}
		if m.ISBN != "" {
			c.ISBNs = []string{m.ISBN}
			c.CoverURL = CoverURL(m.ISBN)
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

// CoverURL is the address of the cover the DNB catalogue shows for an ISBN-13. The service answers
// a browser check page instead of an image now and then; the image fetcher only accepts real
// images, so that just means "no cover". Only search candidates carry it (see GetBook).
func CoverURL(isbn string) string {
	return "https://portal.dnb.de/opac/mvb/cover?isbn=" + url.QueryEscape(isbn)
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
	if b.Summary == "" {
		b.Summary = p.blurb(ctx, &recs[0])
	}
	return b, nil
}

var (
	// reBlurbPath is the path of the blurb service: /plus/idn/{IDN}/blurb/.
	reBlurbPath = regexp.MustCompile(`^/plus/idn/[0-9]{8,12}[0-9Xx]?/blurb/?$`)
	// reDocPath is the path of a document of a record at d-nb.info: /{IDN}/04 (the "Inhaltstext" link
	// of the catalogue) or /{IDN}/34.
	reDocPath = regexp.MustCompile(`^/[0-9]{8,12}[0-9Xx]?/(?:04|34)/?$`)
	// Page parts that are never the text: head, navigation, scripts and forms.
	reChrome = regexp.MustCompile(`(?is)<(head|nav|header|footer|aside|form|noscript|script|style|svg|button|select|iframe)\b.*?</(?:head|nav|header|footer|aside|form|noscript|script|style|svg|button|select|iframe)\s*>`)
	reBody   = regexp.MustCompile(`(?is)<(main|article|body)\b[^>]*>(.*)</(?:main|article|body)\s*>`)
	// reBoiler matches the short lines of site furniture that survive on a full page.
	reBoiler = regexp.MustCompile(`(?i)^(?:zum (?:inhalt|hauptinhalt) springen|skip to (?:main )?content|startseite|home|impressum|datenschutz(?:erkl\S+)?|kontakt|cookies?(?:[- ]\S+)?|inhaltstext|suche|menü|menu|zurück|drucken|deutsche nationalbibliothek|(?:©|copyright)\b.*)$`)
)

// blurbURLs returns the URLs of the "Inhaltstext" links (856 ind1=4, $3) that point to the blurb
// service of the DNB (services.dnb.de/plus/idn/{IDN}/blurb/) or to a document of the record at
// d-nb.info (/{IDN}/04). Links to publisher sites, and anything else, are ignored: they are no text
// we can use and no host we should send requests to on behalf of a record.
func blurbURLs(r *marcRecord) []string {
	var out []string
	for _, f := range r.fields("856") {
		if f.Ind1 != "4" || !strings.EqualFold(strings.TrimSpace(f.sub("3")), "Inhaltstext") {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(f.sub("u")))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil ||
			(u.Port() != "" && u.Port() != "80" && u.Port() != "443") {
			continue
		}
		host := strings.ToLower(u.Hostname())
		switch {
		case host == blurbHost && reBlurbPath.MatchString(u.Path):
		case host == docHost && reDocPath.MatchString(u.Path):
		default:
			continue
		}
		u.Scheme, u.Host, u.RawQuery, u.Fragment = "https", host, "", ""
		if s := u.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// blurbText turns the answer of a blurb link into text. The blurb service sends a bare HTML
// fragment; d-nb.info may send a whole page, of which only the content is kept. Plain text is only
// tidied; a PDF (the table of contents lives at similar addresses) is no text.
func blurbText(body []byte) string {
	if len(body) == 0 || strings.HasPrefix(string(body[:min(len(body), 8)]), "%PDF") {
		return ""
	}
	s := string(body)
	if strings.Contains(s, "<") {
		s = reChrome.ReplaceAllString(s, "")
		if m := reBody.FindStringSubmatch(s); m != nil {
			s = m[2]
		}
	}
	text := metadata.PlainText(s)
	paras := strings.Split(text, "\n\n")
	out := paras[:0]
	for _, p := range paras {
		if !reBoiler.MatchString(strings.TrimSpace(p)) {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

// blurb fetches the publisher's blurb, the only summary the DNB has (the records have no 520). It
// goes through the provider's own rate-limited, cached client. Failing to get it only costs the
// summary, not the whole job.
func (p *Provider) blurb(ctx context.Context, r *marcRecord) string {
	for _, u := range blurbURLs(r) {
		resp, err := p.c.Do(ctx, metadata.Request{URL: u, Header: http.Header{"Accept": {"text/html, text/plain;q=0.9, */*;q=0.5"}}})
		if err != nil || resp.Status != http.StatusOK {
			if ctx.Err() != nil {
				return ""
			}
			continue
		}
		if s := blurbText(resp.Body); s != "" {
			return s
		}
	}
	return ""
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

// roleTexts maps the German role text of $e to roles, for the persons that have no relator code
// in $4 (some 700 fields lack it).
var roleTexts = map[string]string{
	"verfasser": metadata.RoleAuthor, "autor": metadata.RoleAuthor, "herausgeber": metadata.RoleEditor,
	"übersetzer": metadata.RoleTranslator, "illustrator": metadata.RoleArtist, "zeichner": metadata.RoleArtist,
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
			if f.sub("t") != "" {
				// An analytical entry: the work this one is based on ($a is its author, $t its
				// title), not a contributor of this book. $t is used as the original title below.
				continue
			}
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
				// No relator code: the role text ("Illustrator", "Übersetzer"), else the main entry is
				// the author, and a further person without any role is not credited.
				for _, e := range f.subs("e") {
					if rr, ok := roleTexts[strings.ToLower(strings.Trim(e, " .,;"))]; ok {
						role, known = rr, true
						break
					}
				}
				if !known && (tag == "100" || !hasMain) {
					role, known = metadata.RoleAuthor, true
				}
			}
			if !known || role == "" || seen[name+"|"+role] {
				continue
			}
			seen[name+"|"+role] = true
			b.Authors = append(b.Authors, metadata.Person{Name: name, Role: role})
		}
	}

	// Publisher and date: the first 264 $b of the publication statements (second indicator 1; any
	// 264 if there is none, else 260). A record may have several, e.g. "Carlsen Manga" without a
	// place, then Hamburg : Carlsen; the first one is taken.
	pubs := r.fields("264")
	if pi := slices.IndexFunc(pubs, func(f dataField) bool { return f.Ind2 == "1" }); pi >= 0 {
		pubs = slices.DeleteFunc(slices.Clone(pubs), func(f dataField) bool { return f.Ind2 != "1" })
	}
	pubs = append(pubs, r.fields("260")...)
	for _, f := range pubs {
		if b.Publisher == "" {
			b.Publisher = clean(f.sub("b"))
		}
		if b.ReleaseDate == "" {
			b.ReleaseDate = metadata.NormalizeDate(f.sub("c"))
		}
	}
	b.Year = atoi(b.ReleaseDate)

	// ISBN: 020 $a; qualifiers such as "(Pb.)" follow the number.
	for _, f := range r.fields("020") {
		for _, v := range append(f.subs("a"), f.subs("9")...) {
			if n := metadata.NormalizeISBN(strings.Fields(v + " ")[0]); n != "" && b.ISBN == "" {
				b.ISBN = n
			}
		}
	}

	b.SeriesName, b.SeriesIndex = series(r, b.Publisher)

	b.Language = language(r)
	// A translation (041 $h names the original language) lists its original work in a 700 with $t
	// (analytical entry); that title is the original title.
	if len(r.fields("041")) > 0 && r.first("041", "h") != "" {
		for _, f := range r.fields("700") {
			if t := clean(f.sub("t")); t != "" {
				b.OriginalTitle = t
				break
			}
		}
	}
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

// series returns the story series of the record and the volume number, or "" if there is none.
//
// Sources: 490 with first indicator 0 ($a only: the series as printed, no authorized entry; e.g.
// "One Piece"), 830 (authorized series added entry, with $v) and 490 with first indicator 1 (traced
// statement, with $v). Publishers also number their paperback lines ("Carlsen" 1693, "dtv" 12345,
// "Fischer Taschenbuch" 90210); that is a catalogue series, not the series of the story, so such
// names are rejected, see publisherSeries. 830 comes before 490, and an entry with a volume before one
// without; a name with a volume found in a later field fills in the number of an earlier one of the
// same name.
func series(r *marcRecord, publisher string) (string, *float64) {
	type cand struct {
		name string
		idx  *float64
	}
	var cands []cand
	for _, tag := range []string{"830", "490"} {
		for _, f := range r.fields(tag) {
			if tag == "490" && f.Ind1 == "0" && f.sub("v") != "" {
				continue // not a form that exists; ignore the odd record
			}
			name := clean(f.sub("a"))
			if name == "" || publisherSeries(name, publisher, r) {
				continue
			}
			cands = append(cands, cand{name, metadata.ParseVolume(f.sub("v"))})
		}
	}
	for _, c := range cands {
		if c.idx != nil {
			return c.name, c.idx
		}
	}
	if len(cands) > 0 {
		name := cands[0].name
		for _, c := range cands {
			if c.idx != nil && strings.EqualFold(c.name, name) {
				return name, c.idx
			}
		}
		return name, nil
	}
	return "", nil
}

// imprintSeries are well-known paperback lines of publishers that are numbered like a series.
var imprintSeries = []string{
	"dtv", "dtv-taschenbuch", "fischer taschenbuch", "rororo", "rowohlt taschenbuch", "goldmann", "heyne", "piper", "knaur",
	"ullstein taschenbuch", "list taschenbuch", "bastei lübbe taschenbuch", "suhrkamp taschenbuch", "insel-taschenbuch",
	"diogenes taschenbuch", "btb", "cbt", "cbj", "blanvalet", "reclams universal-bibliothek", "penguin books", "penguin classics",
	"carlsen",
}

// publisherSeries reports whether the series name is that of a publisher's own numbered line and not
// a story series. It is, if the name equals the publisher of the book or one of the publishers in the
// record (ignoring case, punctuation and a trailing "Verlag" or "Taschenbuch"; "Carlsen" equals
// "Carlsen Manga" and "Carlsen Verlag", because one is the start of the other), or is in the list of
// known paperback lines. A real series that happens to carry the name of the publisher is lost; that is
// the lesser evil: the title decides in the matching anyway, and series metadata can come from other
// providers.
func publisherSeries(name, publisher string, r *marcRecord) bool {
	n := metadata.NormalizeTitle(name)
	if n == "" {
		return true
	}
	if slices.Contains(imprintSeries, strings.ToLower(strings.TrimSpace(name))) {
		return true
	}
	pubs := []string{publisher}
	for _, tag := range []string{"264", "260"} {
		for _, f := range r.fields(tag) {
			pubs = append(pubs, f.subs("b")...)
		}
	}
	for _, p := range pubs {
		p = metadata.NormalizeTitle(clean(p))
		if p == "" {
			continue
		}
		if n == p || strings.HasPrefix(p, n+" ") || strings.HasPrefix(n, p+" ") {
			return true
		}
	}
	return false
}
