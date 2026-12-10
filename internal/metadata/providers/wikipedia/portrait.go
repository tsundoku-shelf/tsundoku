package wikipedia

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Portraits of authors: the picture (P18) of the Wikidata item of the person, served by Wikimedia Commons as a
// thumbnail. The item is found through an ID the author's NFO names (Wikidata, or Open Library via P648) or, conservatively,
// by name: only people (P31 = human) whose label is the name, who are writers, cartoonists or similar, and who have a
// picture. Several such people with the same name are told apart by their year of birth if it is known; if that does not
// settle it, there is no portrait (a wrong face is worse than a monogram).

const portraitWidth = 400

// SetCommonsURL changes where the pictures are served from (tests).
func (p *Provider) SetCommonsURL(u string) { p.commons = strings.TrimRight(u, "/") }

var (
	reOLID = regexp.MustCompile(`^OL\d+A$`)
	// reCreator matches the Wikidata description of a person who writes or draws.
	reCreator = regexp.MustCompile(`(?i)\b(writer|author|novelist|poet|playwright|dramatist|screenwriter|journalist|essayist|cartoonist|illustrator|comics|comic|manga|mangaka|artist|storyteller|schriftsteller|autor|zeichner)`)
)

// creatorClasses are occupations (P106) of people whose books or comics are in a library: writer, novelist, author,
// children's writer, screenwriter, poet, playwright, cartoonist.
var creatorClasses = set("Q36180", "Q6625963", "Q482980", "Q4853732", "Q28389", "Q49757", "Q214917", "Q1114448")

// humanClass is "human" (P31).
const humanClass = "Q5"

// foldName makes names comparable: lower case, no accents or punctuation, one space between words.
func foldName(s string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			sb.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

// FindPortrait implements metadata.PortraitProvider.
func (p *Provider) FindPortrait(ctx context.Context, q metadata.AuthorQuery) (*metadata.Portrait, error) {
	var ids []string
	trusted := false // the NFO names the item: no guessing needed
	switch {
	case reQID.MatchString(q.IDs["wikidata"]):
		ids, trusted = []string{q.IDs["wikidata"]}, true
	case reOLID.MatchString(q.IDs["openlibrary"]):
		var res struct {
			Query struct {
				Search []struct {
					Title string `json:"title"`
				} `json:"search"`
			} `json:"query"`
		}
		v := url.Values{"action": {"query"}, "list": {"search"}, "srsearch": {"haswbstatement:P648=" + q.IDs["openlibrary"]}, "srnamespace": {"0"}, "srlimit": {"2"}}
		if err := p.getJSON(ctx, p.wikidata+"/w/api.php", v, 0, &res); err != nil {
			return nil, err
		}
		if len(res.Query.Search) == 1 && reQID.MatchString(res.Query.Search[0].Title) {
			ids, trusted = []string{res.Query.Search[0].Title}, true
		}
	}
	described := map[string]bool{} // by name: items whose description says they write or draw
	if len(ids) == 0 {
		name := strings.TrimSpace(q.Name)
		if foldName(name) == "" {
			return nil, metadata.ErrNotFound
		}
		var res struct {
			Search []struct {
				ID          string `json:"id"`
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"search"`
		}
		v := url.Values{"action": {"wbsearchentities"}, "search": {name}, "language": {"en"}, "uselang": {"en"}, "type": {"item"}, "limit": {"8"}}
		if err := p.getJSON(ctx, p.wikidata+"/w/api.php", v, p.c.SearchTTL(), &res); err != nil {
			return nil, err
		}
		for _, h := range res.Search {
			if reQID.MatchString(h.ID) && foldName(h.Label) == foldName(name) {
				ids = append(ids, h.ID)
				described[h.ID] = reCreator.MatchString(h.Description)
			}
		}
	}
	if len(ids) == 0 {
		return nil, metadata.ErrNotFound
	}
	es, err := p.entities(ctx, false, "", ids, "claims|labels", []string{"en"})
	if err != nil {
		return nil, err
	}
	type cand struct {
		e    *entity
		file string
	}
	var cands []cand
	for _, e := range es {
		if !trusted {
			if !contains(e.items("P31"), humanClass) {
				continue
			}
			isCreator := described[e.ID]
			for _, o := range e.items("P106") {
				isCreator = isCreator || creatorClasses[o]
			}
			if !isCreator {
				continue
			}
		}
		if f := e.image(); f != "" {
			cands = append(cands, cand{e, f})
		}
	}
	if len(cands) > 1 && q.BornYear > 0 {
		var same []cand
		for _, c := range cands {
			if c.e.birthYear() == q.BornYear {
				same = append(same, c)
			}
		}
		cands = same
	}
	if len(cands) != 1 {
		return nil, metadata.ErrNotFound // none, or ambiguous
	}
	c := cands[0]
	return &metadata.Portrait{
		URL:        p.commons + "/wiki/Special:FilePath/" + url.PathEscape(strings.ReplaceAll(c.file, " ", "_")) + "?width=" + strconv.Itoa(portraitWidth),
		ExternalID: c.e.ID,
	}, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// image returns the file name of the picture (P18) of the item: the preferred one, else the first.
func (e *entity) image() string {
	best := ""
	for _, c := range e.live("P18") {
		if c.Mainsnak.Snaktype != "value" {
			continue
		}
		var name string
		if json.Unmarshal(c.Mainsnak.Datavalue.Value, &name) != nil || strings.TrimSpace(name) == "" {
			continue
		}
		if c.Rank == "preferred" {
			return name
		}
		if best == "" {
			best = name
		}
	}
	return best
}

// birthYear returns the year of birth (P569), 0 if unknown.
func (e *entity) birthYear() int {
	for _, c := range e.live("P569") {
		var v struct {
			Time string `json:"time"`
		}
		if c.Mainsnak.Snaktype == "value" && json.Unmarshal(c.Mainsnak.Datavalue.Value, &v) == nil {
			t := strings.TrimLeft(v.Time, "+")
			if i := strings.IndexByte(t, '-'); i > 0 {
				if y, err := strconv.Atoi(t[:i]); err == nil {
					return y
				}
			}
		}
	}
	return 0
}

// ImageHeader implements metadata.ImageHeaderProvider: Wikimedia asks for a descriptive User-Agent, not a browser's.
func (p *Provider) ImageHeader(rawURL string) http.Header {
	if u, err := url.Parse(rawURL); err == nil && strings.HasSuffix(u.Hostname(), "wikimedia.org") {
		return http.Header{"User-Agent": {metadata.UserAgent()}}
	}
	return nil
}
