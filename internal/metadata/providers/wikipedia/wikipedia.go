// Package wikipedia is the metadata provider for Wikipedia and Wikidata. It is the one source of
// plot summaries: what happens in the book, not what the publisher wants you to buy. Needs no key.
//
// A search goes to the Wikipedia of the library's language (setting "language"; German by default),
// and every hit is checked against Wikidata before it is accepted: the first hit for a book is often
// its film, so only items that are instances (P31) of a written work, series or manga class count and
// films, TV series, anime and games are rejected. The ID of an entry is the Wikidata item (Q43361).
//
// The summary is the plot section of the article (Handlung, Inhalt ...; Plot, Synopsis ...; あらすじ),
// as plain text cut at a paragraph. When the article of the language has no such section the provider
// follows the sitelinks of the Wikidata item to the English article. Series come from Wikidata series
// items: their parts (P527, or the parts' P179 with the ordinal P1545 as qualifier) give the volume
// list with numbers; per-volume summaries are not fetched for the list, only by GetBook. The list is
// that of the original work, so it is only delivered for a series in the original language (P407)
// of the work, with the titles in that language only.
//
// Wikipedia articles are CC BY-SA 4.0: the summary is stored with a link to the article, and the
// interface says where it comes from. Wikidata is CC0. There are no covers: the images of the
// articles are logos and SVGs. API etiquette: about one request a second and the descriptive
// User-Agent the client sends.
package wikipedia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	ID = "wikipedia"
	// DefaultWikiURL is the site of a language wiki; {lang} is replaced by the language code.
	DefaultWikiURL = "https://{lang}.wikipedia.org"
	// DefaultWikidataURL is Wikidata.
	DefaultWikidataURL = "https://www.wikidata.org"
	// DefaultCommonsURL serves the pictures of Wikidata items (Wikimedia Commons).
	DefaultCommonsURL = "https://commons.wikimedia.org"

	// SettingLanguage names the wiki the summaries are read from; empty means the language of the
	// library (the search knows it, a later refresh only has the ID) and German without one.
	SettingLanguage = "language"
	// DefaultLanguage is used while nothing else is known.
	DefaultLanguage = "de"
	fallbackLang    = "en"

	maxHits       = 5
	maxGenres     = 4
	maxParts      = 50 // one wbgetentities request
	maxPlotLength = 4000
)

// languages the admin can choose; any other code of the library language works for the search as well.
var languages = []string{"de", "en", "fr", "es", "it", "ja", "pt", "nl", "ko", "zh"}

// Info describes the provider.
func Info() metadata.Info {
	f := metadata.SettingField{Name: SettingLanguage, Options: []metadata.SettingOption{{Value: ""}}}
	for _, l := range languages {
		f.Options = append(f.Options, metadata.SettingOption{Value: l, Label: l})
	}
	return metadata.Info{
		ID: ID, Name: "Wikipedia", MediaTypes: []metadata.MediaType{metadata.MediaBook, metadata.MediaManga, metadata.MediaComic},
		Capabilities:   metadata.Capabilities{SeriesSearch: true, BookSearch: true},
		Description:    "Plot summaries from Wikipedia articles (CC BY-SA), with series, authors and year from Wikidata. No key needed.",
		DefaultEnabled: true,
		SettingFields:  []metadata.SettingField{f},
		Rate:           metadata.Rate{PerSecond: 1, Burst: 2},
		CacheTTL:       30 * 24 * time.Hour,
	}
}

// Factory registers the provider.
func Factory() metadata.Factory {
	return metadata.Factory{Info: Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		p := New(env.Client, DefaultWikiURL, DefaultWikidataURL)
		if l, ok := env.Settings[SettingLanguage].(string); ok {
			p.Language = metadata.LanguageCode(l)
		}
		return p, nil
	}}
}

// Provider reads Wikipedia and Wikidata.
type Provider struct {
	// Language is the wiki of the summaries; empty means the library's language, else German.
	Language string
	c        *metadata.Client
	wiki     string // with {lang}
	wikidata string
	commons  string // where the pictures of Wikidata items are served (Special:FilePath)
}

// New creates the provider; the URLs can point to a test server ({lang} is replaced in wikiURL).
func New(c *metadata.Client, wikiURL, wikidataURL string) *Provider {
	return &Provider{c: c, wiki: strings.TrimRight(wikiURL, "/"), wikidata: strings.TrimRight(wikidataURL, "/"), commons: DefaultCommonsURL}
}

// Info implements metadata.Provider.
func (p *Provider) Info() metadata.Info { return Info() }

var reLang = regexp.MustCompile(`^[a-z]{2,3}$`)

// lang is the wiki to read: the setting, else the language of the query, else German.
func (p *Provider) lang(queryLang string) string {
	for _, l := range []string{p.Language, metadata.LanguageCode(queryLang)} {
		if reLang.MatchString(l) {
			return l
		}
	}
	return DefaultLanguage
}

// chain is the order of the wikis a summary is looked for in.
func chain(lang string) []string {
	if lang == fallbackLang {
		return []string{lang}
	}
	return []string{lang, fallbackLang}
}

func (p *Provider) wikiAPI(lang string) string {
	return strings.ReplaceAll(p.wiki, "{lang}", lang) + "/w/api.php"
}

func (p *Provider) articleURL(lang, title string) string {
	return strings.ReplaceAll(p.wiki, "{lang}", lang) + "/wiki/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
}

// Classes of Wikidata items (P31) the provider accepts. The IDs are the ones seen on the items of
// Harry Potter (see docs/metadata.md) plus the usual classes of manga and comics.
var (
	// workClasses are single works: a book, a novel, a manga.
	workClasses = set("Q7725634", "Q47461344", "Q8261", "Q571", "Q149537", "Q49084", "Q725377", "Q747381", "Q8274", "Q1004")
	// seriesClasses are series of works.
	seriesClasses = set("Q614101", "Q1667921", "Q277759", "Q53815", "Q47068459", "Q21198342", "Q14406742")
	// rejectedClasses are adaptations that have articles of their own: film, TV series, anime series, video game.
	rejectedClasses = set("Q11424", "Q5398426", "Q63952888", "Q7889")
	mangaClasses    = set("Q8274", "Q21198342", "Q747381")
)

func set(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// acceptable reports whether one of the classes is in the accepted sets and none is rejected.
func acceptable(types []string, accepted ...map[string]bool) bool {
	ok := false
	for _, t := range types {
		if rejectedClasses[t] {
			return false
		}
		for _, a := range accepted {
			ok = ok || a[t]
		}
	}
	return ok
}

// ---- Wikidata ----

type snak struct {
	Snaktype  string `json:"snaktype"`
	Datavalue struct {
		Value json.RawMessage `json:"value"`
	} `json:"datavalue"`
}

type claim struct {
	Mainsnak   snak              `json:"mainsnak"`
	Qualifiers map[string][]snak `json:"qualifiers"`
	Rank       string            `json:"rank"`
}

type entity struct {
	ID        string                            `json:"id"`
	Missing   *string                           `json:"missing"`
	Claims    map[string][]claim                `json:"claims"`
	Labels    map[string]struct{ Value string } `json:"labels"`
	Sitelinks map[string]struct{ Title string } `json:"sitelinks"`
}

// valid says the entity exists.
func (e *entity) valid() bool { return e.Missing == nil && strings.HasPrefix(e.ID, "Q") }

func (s snak) item() string {
	var v struct {
		ID string `json:"id"`
	}
	if s.Snaktype == "value" && json.Unmarshal(s.Datavalue.Value, &v) == nil {
		return v.ID
	}
	return ""
}

func (s snak) text() string {
	var str string
	if s.Snaktype == "value" && json.Unmarshal(s.Datavalue.Value, &str) == nil {
		return strings.TrimSpace(str)
	}
	var m struct {
		Text string `json:"text"`
	}
	if s.Snaktype == "value" && json.Unmarshal(s.Datavalue.Value, &m) == nil {
		return strings.TrimSpace(m.Text)
	}
	return ""
}

func (e *entity) live(prop string) []claim {
	var out []claim
	for _, c := range e.Claims[prop] {
		if c.Rank != "deprecated" {
			out = append(out, c)
		}
	}
	return out
}

// items returns the item IDs of a property.
func (e *entity) items(prop string) []string {
	var out []string
	for _, c := range e.live(prop) {
		if id := c.Mainsnak.item(); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ended reports a series item with an end time (P582): the series is finished. An item without it
// says nothing (Wikidata rarely records "ongoing"), so the status stays empty then.
func (e *entity) ended() bool {
	for _, c := range e.live("P582") {
		if c.Mainsnak.Snaktype == "value" {
			return true
		}
	}
	return false
}

// date returns the earliest publication date (P577) as YYYY, YYYY-MM or YYYY-MM-DD.
func (e *entity) date() string {
	best, bestPrec := "", 0
	for _, c := range e.live("P577") {
		var v struct {
			Time      string `json:"time"`
			Precision int    `json:"precision"`
		}
		if c.Mainsnak.Snaktype != "value" || json.Unmarshal(c.Mainsnak.Datavalue.Value, &v) != nil || len(v.Time) < 11 || v.Time[0] != '+' || v.Precision < 9 {
			continue
		}
		if best == "" || v.Time < best {
			best, bestPrec = v.Time, v.Precision
		}
	}
	switch {
	case best == "":
		return ""
	case bestPrec >= 11:
		return best[1:11]
	case bestPrec == 10:
		return best[1:8]
	}
	return best[1:5]
}

func (e *entity) label(langs ...string) string {
	for _, l := range langs {
		if v := strings.TrimSpace(e.Labels[l].Value); v != "" {
			return v
		}
	}
	return ""
}

func (e *entity) sitelink(lang string) string {
	return strings.TrimSpace(e.Sitelinks[lang+"wiki"].Title)
}

// ordinal reads the series ordinal (P1545) of a claim as an integer.
func ordinal(c claim) (float64, bool) {
	for _, q := range c.Qualifiers["P1545"] {
		if n, ok := metadata.ParseNumber(q.text()); ok && n > 0 && n == float64(int(n)) {
			return n, true
		}
	}
	return 0, false
}

// apiError is an answer with status 200 that reports an error.
func apiError(b []byte) error {
	var e struct {
		Error *struct {
			Code string `json:"code"`
			Info string `json:"info"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != nil {
		return fmt.Errorf("wikipedia: API error %s: %s", e.Error.Code, e.Error.Info)
	}
	return nil
}

// getJSON asks the API; ttl 0 means the client's cache time.
func (p *Provider) getJSON(ctx context.Context, endpoint string, v url.Values, ttl time.Duration, out any) error {
	v.Set("format", "json")
	v.Set("formatversion", "2")
	req := metadata.Request{URL: endpoint + "?" + v.Encode(), TTL: ttl, Header: map[string][]string{"Accept": {"application/json"}}}
	resp, err := p.c.Do(ctx, req)
	if err != nil {
		return err
	}
	if resp.Status == 404 {
		return metadata.ErrNotFound
	}
	if err := apiError(resp.Body); err != nil {
		return err
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("wikipedia: invalid JSON answer: %w", err)
	}
	return nil
}

// entities requests Wikidata items by ID or by the titles of one wiki.
func (p *Provider) entities(ctx context.Context, byTitle bool, wikiLang string, keys []string, props string, langs []string) ([]*entity, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	v := url.Values{"action": {"wbgetentities"}, "props": {props}, "languages": {strings.Join(langs, "|")}}
	v.Set("sitefilter", strings.Join(sitefilter(), "|"))
	if byTitle {
		v.Set("sites", wikiLang+"wiki")
		v.Set("titles", strings.Join(keys, "|"))
		// Wikidata only allows normalize with exactly one site and one title (params-illegal otherwise).
		if len(keys) == 1 {
			v.Set("normalize", "1")
		}
	} else {
		v.Set("ids", strings.Join(keys, "|"))
	}
	var out struct {
		Entities map[string]*entity `json:"entities"`
	}
	if err := p.getJSON(ctx, p.wikidata+"/w/api.php", v, 0, &out); err != nil {
		return nil, err
	}
	var res []*entity
	for _, e := range out.Entities {
		if e != nil && e.valid() {
			res = append(res, e)
		}
	}
	slices.SortFunc(res, func(a, b *entity) int { return strings.Compare(a.ID, b.ID) })
	return res, nil
}

func sitefilter() []string {
	f := make([]string, 0, len(languages)+1)
	for _, l := range languages {
		f = append(f, l+"wiki")
	}
	return f
}

// labels returns the labels (first language that has one) of Wikidata items.
func (p *Provider) labels(ctx context.Context, ids []string, langs []string) (map[string]string, error) {
	out := map[string]string{}
	for len(ids) > 0 {
		n := min(len(ids), maxParts)
		es, err := p.entities(ctx, false, "", ids[:n], "labels", langs)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			out[e.ID] = e.label(langs...)
		}
		ids = ids[n:]
	}
	return out, nil
}

// ---- search ----

// SearchSeries implements metadata.Provider.
func (p *Provider) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	accepted := []map[string]bool{seriesClasses}
	if q.MediaType != metadata.MediaBook {
		accepted = append(accepted, workClasses) // a manga has one article, not one per volume
	}
	return p.search(ctx, q, accepted, true)
}

// SearchBook implements metadata.Provider.
func (p *Provider) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	accepted := []map[string]bool{workClasses}
	if q.MediaType != metadata.MediaBook {
		accepted = append(accepted, seriesClasses)
	}
	return p.search(ctx, q, accepted, false)
}

// search finds articles in the wiki of the language and keeps those whose Wikidata item is accepted.
func (p *Provider) search(ctx context.Context, q metadata.Query, accepted []map[string]bool, series bool) ([]metadata.Candidate, error) {
	term := strings.TrimSpace(q.Title)
	if term == "" {
		return nil, nil
	}
	lang := p.lang(q.Language)
	var res struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	v := url.Values{"action": {"query"}, "list": {"search"}, "srsearch": {term}, "srlimit": {strconv.Itoa(maxHits)}, "srprop": {""}}
	if err := p.getJSON(ctx, p.wikiAPI(lang), v, p.c.SearchTTL(), &res); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var titles []string
	for _, h := range res.Query.Search {
		if t := strings.TrimSpace(h.Title); t != "" && !slices.Contains(titles, t) {
			titles = append(titles, t)
		}
	}
	es, err := p.entities(ctx, true, lang, titles, "claims|sitelinks|labels", chain(lang))
	if err != nil {
		return nil, err
	}
	byTitle := map[string]*entity{}
	for _, e := range es {
		byTitle[e.sitelink(lang)] = e
	}
	var picked []*entity
	for _, t := range titles { // the order of the search
		if e := byTitle[t]; e != nil && acceptable(e.items("P31"), accepted...) {
			picked = append(picked, e)
		}
	}
	names, err := p.personLabels(ctx, picked, lang)
	if err != nil {
		return nil, err
	}
	var out []metadata.Candidate
	for _, e := range picked {
		c := metadata.Candidate{Provider: ID, ExternalID: e.ID, Title: p.title(e, lang), URL: p.articleURL(lang, e.sitelink(lang)),
			Year: yearOf(e.date())}
		for _, a := range e.items("P50") {
			if n := names[a]; n != "" {
				c.Authors = append(c.Authors, n)
			}
		}
		c.AltTitles = p.altTitles(e, lang, c.Title)
		if series {
			c.SeriesCount = len(e.items("P527"))
			if e.ended() {
				c.Status = metadata.StatusEnded
			}
		} else if s := e.items("P179"); len(s) > 0 {
			c.Series = names[s[0]]
		}
		out = append(out, c)
	}
	return out, nil
}

// personLabels reads the labels of the authors of the entities (and of their series, for books).
func (p *Provider) personLabels(ctx context.Context, es []*entity, lang string) (map[string]string, error) {
	var ids []string
	for _, e := range es {
		for _, prop := range []string{"P50", "P179"} {
			for _, id := range e.items(prop) {
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
	}
	return p.labels(ctx, ids, chain(lang))
}

var reParen = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

// title is the label of the item in the wiki's language, else its article title without the
// disambiguation in parentheses.
func (p *Provider) title(e *entity, lang string) string {
	if l := e.label(chain(lang)...); l != "" {
		return l
	}
	for _, l := range chain(lang) {
		if t := reParen.ReplaceAllString(e.sitelink(l), ""); t != "" {
			return t
		}
	}
	return ""
}

// altTitles are the English label and the titles of the articles, the way the book may be known.
func (p *Provider) altTitles(e *entity, lang, title string) []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(reParen.ReplaceAllString(s, ""))
		if s != "" && !strings.EqualFold(s, title) && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, s) }) {
			out = append(out, s)
		}
	}
	add(e.label(fallbackLang))
	add(e.sitelink(lang))
	add(e.sitelink(fallbackLang))
	return out
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	n, _ := strconv.Atoi(date[:4])
	return n
}

var reQID = regexp.MustCompile(`^Q[1-9]\d*$`)

// ---- details ----

// item loads one Wikidata item and checks that it is something the provider accepts.
func (p *Provider) item(ctx context.Context, id string, lang string) (*entity, error) {
	if !reQID.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	es, err := p.entities(ctx, false, "", []string{id}, "claims|sitelinks|labels", chain(lang))
	if err != nil {
		return nil, err
	}
	if len(es) == 0 || !acceptable(es[0].items("P31"), workClasses, seriesClasses) {
		return nil, metadata.ErrNotFound
	}
	return es[0], nil
}

// common fills what a series and a book share. lang is the wiki of the summary.
func (p *Provider) common(ctx context.Context, e *entity, lang string) (metadata.Common, error) {
	var c metadata.Common
	c.ExternalID = e.ID
	c.Title = p.title(e, lang)
	if c.Title == "" {
		return c, metadata.ErrNotFound
	}
	c.AltTitles = p.altTitles(e, lang, c.Title)
	c.ReleaseDate = e.date()
	c.Year = yearOf(c.ReleaseDate)
	c.ReleaseDate = "" // the date of the first edition says little about this one
	c.OriginalTitle = p.originalTitle(e, c.Title)

	var ids []string
	authors := e.items("P50")
	genres := e.items("P136")
	if len(genres) > maxGenres {
		genres = genres[:maxGenres]
	}
	ids = append(append(ids, authors...), genres...)
	names, err := p.labels(ctx, ids, chain(lang))
	if err != nil {
		return c, err
	}
	for _, a := range authors {
		if n := names[a]; n != "" {
			c.Authors = append(c.Authors, metadata.Person{Name: n, Role: metadata.RoleAuthor})
		}
	}
	for _, g := range genres {
		if n := names[g]; n != "" {
			c.Genres = append(c.Genres, n)
		}
	}

	c.Links = []metadata.Link{{Name: "Wikidata", URL: p.wikidata + "/wiki/" + e.ID}}
	for _, l := range chain(lang) {
		title := e.sitelink(l)
		if title == "" {
			continue
		}
		plot, err := p.plot(ctx, l, title)
		if err != nil {
			return c, err
		}
		if plot == "" {
			continue
		}
		c.Summary, c.SummaryKind = plot, metadata.SummaryPlot
		c.Links = append([]metadata.Link{{Name: "Wikipedia", URL: p.articleURL(l, title)}}, c.Links...)
		break
	}
	return c, nil
}

// originalTitle is P1476, else the title of the English (the Japanese for manga) article.
func (p *Provider) originalTitle(e *entity, title string) string {
	var ot string
	for _, c := range e.live("P1476") {
		if t := c.Mainsnak.text(); t != "" {
			ot = t
			break
		}
	}
	if ot == "" {
		l := fallbackLang
		if slices.ContainsFunc(e.items("P31"), func(t string) bool { return mangaClasses[t] }) && e.sitelink("ja") != "" {
			l = "ja"
		}
		ot = e.sitelink(l)
	}
	ot = strings.TrimSpace(reParen.ReplaceAllString(ot, ""))
	if strings.EqualFold(ot, title) {
		return ""
	}
	return ot
}

// GetBook implements metadata.Provider; the ID is the Wikidata item of the work.
func (p *Provider) GetBook(ctx context.Context, id string) (*metadata.BookMetadata, error) {
	lang := p.lang(metadata.LanguageFrom(ctx))
	e, err := p.item(ctx, id, lang)
	if err != nil {
		return nil, err
	}
	c, err := p.common(ctx, e, lang)
	if err != nil {
		return nil, err
	}
	b := &metadata.BookMetadata{Common: c}
	if s := e.items("P179"); len(s) > 0 {
		names, err := p.labels(ctx, s[:1], chain(lang))
		if err != nil {
			return nil, err
		}
		b.SeriesName = names[s[0]]
		for _, cl := range e.live("P179") {
			if n, ok := ordinal(cl); ok && cl.Mainsnak.item() == s[0] && b.SeriesName != "" {
				b.SeriesIndex = &n
				break
			}
		}
	}
	return b, nil
}

// GetSeries implements metadata.Provider; the ID is the Wikidata item of the series.
func (p *Provider) GetSeries(ctx context.Context, id string) (*metadata.SeriesMetadata, error) {
	queryLang := metadata.LanguageCode(metadata.LanguageFrom(ctx))
	lang := p.lang(queryLang)
	e, err := p.item(ctx, id, lang)
	if err != nil {
		return nil, err
	}
	c, err := p.common(ctx, e, lang)
	if err != nil {
		return nil, err
	}
	s := &metadata.SeriesMetadata{Common: c}
	if e.ended() {
		s.Status = metadata.StatusEnded
	}
	// The volumes wanted are those of the series' language; without one, those of the wiki's language.
	want := queryLang
	if !reLang.MatchString(want) {
		want = lang
	}
	s.Volumes, s.TotalVolumes, err = p.volumes(ctx, e, want)
	return s, err
}

// wikidataLanguages maps the Wikidata items of languages (P407, P364) to ISO 639-1 codes; only the
// languages the provider knows (see languages). Any other item counts as an unknown language.
var wikidataLanguages = map[string]string{
	"Q188": "de", "Q1860": "en", "Q150": "fr", "Q1321": "es", "Q652": "it", "Q5287": "ja",
	"Q5146": "pt", "Q7411": "nl", "Q9176": "ko", "Q7850": "zh", "Q727694": "zh", "Q13955": "ar",
}

// originalLanguage is the language the work was written in (P407, else P364), "" if unknown or if the
// statements name several languages.
func (e *entity) originalLanguage() string {
	for _, prop := range []string{"P407", "P364"} {
		ids := e.items(prop)
		if len(ids) == 0 {
			continue
		}
		lang := wikidataLanguages[ids[0]]
		for _, id := range ids[1:] {
			if wikidataLanguages[id] != lang {
				return ""
			}
		}
		return lang
	}
	return ""
}

// volumes lists the parts of a series item with their numbers: the ordinal of the P527 statement, else
// the ordinal of the part's own P179 statement that points back to the series.
//
// The parts are the volumes of the original work, not of an edition in another language (a translation
// may split the work differently), so the list is only delivered when lang, the language wanted, is the
// original language of the work (P407 of the series item, else of the parts). Titles are the labels in
// that language only, never a fallback; a part without such a label keeps its number and date.
func (p *Provider) volumes(ctx context.Context, series *entity, lang string) ([]metadata.VolumeMetadata, int, error) {
	if own := series.originalLanguage(); own != "" && own != lang {
		return nil, 0, nil
	}
	parts := series.live("P527")
	if len(parts) > maxParts {
		parts = parts[:maxParts]
	}
	var ids []string
	for _, c := range parts {
		if id := c.Mainsnak.item(); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, 0, nil
	}
	es, err := p.entities(ctx, false, "", ids, "claims|labels", []string{lang})
	if err != nil {
		return nil, 0, err
	}
	byID := map[string]*entity{}
	for _, e := range es {
		byID[e.ID] = e
	}
	if series.originalLanguage() == "" {
		// The series item says nothing: the accepted parts must agree on the language wanted.
		known := false
		for _, e := range es {
			if !acceptable(e.items("P31"), workClasses, seriesClasses) {
				continue
			}
			ol := e.originalLanguage()
			if ol != "" && ol != lang {
				return nil, 0, nil
			}
			known = known || ol == lang
		}
		if !known {
			return nil, 0, nil
		}
	}
	var vols []metadata.VolumeMetadata
	seen := map[float64]bool{}
	total := 0
	for _, pc := range parts {
		part := byID[pc.Mainsnak.item()]
		if part == nil || !acceptable(part.items("P31"), workClasses, seriesClasses) {
			continue
		}
		total++
		n, ok := ordinal(pc)
		if !ok {
			for _, c := range part.live("P179") {
				if c.Mainsnak.item() == series.ID {
					n, ok = ordinal(c)
					break
				}
			}
		}
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		vols = append(vols, metadata.VolumeMetadata{Number: n, Title: part.label(lang), ReleaseDate: part.date(), Language: lang})
	}
	slices.SortFunc(vols, func(a, b metadata.VolumeMetadata) int {
		switch {
		case a.Number < b.Number:
			return -1
		case a.Number > b.Number:
			return 1
		}
		return 0
	})
	return vols, max(total, len(vols)), nil
}

// ---- article text ----

var reHeading = regexp.MustCompile(`^(={2,6})\s*(.+?)\s*={2,6}$`)

// plotHeadings are the headings of plot sections by language, lower case.
var plotHeadings = map[string][]string{
	"de": {"handlung", "inhalt", "inhaltsangabe", "zusammenfassung", "plot", "kurzinhalt", "handlungsübersicht", "inhaltsübersicht"},
	"en": {"plot", "plot summary", "synopsis", "summary", "premise", "story", "plot overview", "storyline"},
	"fr": {"résumé", "synopsis", "intrigue", "histoire", "argument", "scénario", "trame"},
	"es": {"argumento", "trama", "sinopsis", "resumen"},
	"it": {"trama", "sinossi", "riassunto"},
	"ja": {"あらすじ", "ストーリー", "物語"},
	"pt": {"enredo", "sinopse", "resumo", "trama"},
	"nl": {"verhaal", "samenvatting", "plot", "inhoud", "synopsis"},
	"ko": {"줄거리", "내용", "시놉시스"},
	"zh": {"劇情", "剧情", "故事", "情节", "劇情簡介", "剧情简介"},
}

// plot returns the plot section of an article, "" if it has none.
func (p *Provider) plot(ctx context.Context, lang, title string) (string, error) {
	var res struct {
		Query struct {
			Pages []struct {
				Missing bool   `json:"missing"`
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	v := url.Values{"action": {"query"}, "prop": {"extracts"}, "explaintext": {"1"}, "exsectionformat": {"wiki"},
		"titles": {title}, "redirects": {"1"}}
	if err := p.getJSON(ctx, p.wikiAPI(lang), v, 0, &res); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	if len(res.Query.Pages) == 0 || res.Query.Pages[0].Missing {
		return "", nil
	}
	return PlotSection(res.Query.Pages[0].Extract, lang), nil
}

// PlotSection returns the plot section of the plain text of an article (headings written as
// "== Handlung =="): the text up to the next heading of the same or a higher level, without its own
// sub-headings, cut at a paragraph boundary after about 4000 characters. "" if there is none.
func PlotSection(extract, lang string) string {
	wanted := plotHeadings[lang]
	if wanted == nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(extract, "\r\n", "\n"), "\n")
	level := 0 // level of the plot heading while inside the section
	var paras []string
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if m := reHeading.FindStringSubmatch(ln); m != nil {
			l := len(m[1])
			switch {
			case level == 0 && isPlotHeading(m[2], wanted):
				level = l
			case level != 0 && l <= level:
				return cut(paras)
			}
			continue
		}
		if level != 0 && ln != "" {
			paras = append(paras, ln)
		}
	}
	return cut(paras)
}

func isPlotHeading(h string, wanted []string) bool {
	h = strings.ToLower(strings.TrimSpace(h))
	for _, w := range wanted {
		if h == w || strings.HasPrefix(h, w+" (") || strings.HasPrefix(h, w+" des ") || strings.HasPrefix(h, w+" der ") {
			return true
		}
	}
	return false
}

// cut joins paragraphs with blank lines and stops before the paragraph that would pass the limit; a
// single paragraph that is too long is cut at the end of a sentence.
func cut(paras []string) string {
	var out []string
	n := 0
	for _, para := range paras {
		para = metadata.PlainText(para)
		if para == "" {
			continue
		}
		l := len([]rune(para))
		if n+l > maxPlotLength {
			if len(out) == 0 {
				r := []rune(para)[:maxPlotLength]
				for i := len(r) - 1; i > len(r)/2; i-- {
					if strings.ContainsRune(".!?。", r[i]) {
						r = r[:i+1]
						break
					}
				}
				out = append(out, string(r))
			}
			break
		}
		out = append(out, para)
		n += l + 2
	}
	return strings.Join(out, "\n\n")
}
