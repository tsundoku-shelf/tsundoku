package requests

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Wanted is what a release is scored against: the request, reduced to what matters for the match.
type Wanted struct {
	MediaType metadata.MediaType
	Title     string
	Author    string
	// Series is the name of the series of a volume request. Title is the title of the volume if it differs
	// from it; if both are the same, only the series name is known.
	Series   string
	Volume   *float64 // volume or issue; nil for a whole book or series
	Language string   // "de", "German" ...; empty if it does not matter
	// Prefer is the protocol that gets a bonus: "usenet", "torrent" or "" / "none".
	Prefer string
}

// MinScore is the lowest score a release is recommended with in the list of releases.
const MinScore = 50

// AutoMinScore is the lowest score the worker grabs without a person looking at the release. A release
// below it, or one that has a NotAuto reason, can still be picked by hand.
const AutoMinScore = 55

// A book release with an ebook format, or none named, and more than this is no single ebook (unless it says
// it holds a collection or an illustrated edition).
const maxEbookSize = 40 * mib

// The weights. A perfect release reaches about 150 points; rejected releases have none.
const (
	wTitle       = 40.0 // times the share of the wanted title words found in the release
	wAuthor      = 15.0 // times the share of the wanted author words found
	wExtraWord   = 2.0  // per word of the release that belongs to neither title nor author, up to maxExtra
	maxExtra     = 12.0
	wLangMatch   = 20.0
	wLangMissing = -5.0 // wanted a language, the release names none
	wLangWrong   = -60.0
	wVolExact    = 25.0
	wVolPack     = 10.0 // no volume wanted, and the release is a pack
	// wVolInPack is the wanted volume inside a range or "complete": a last resort. The difference to
	// wVolExact (35) beats the largest format gap (26), so a single volume ranks above a pack.
	wVolInPack  = -10.0
	wVolMissing = -10.0
	wVolSingle  = -10.0 // wanted everything, got one volume
	wSeedersMax = 5.0
	// wPrefer is the bonus of the preferred protocol. Availability (seeders of a torrent, age of a
	// usenet post) is worth 0.75 to 5 points for both protocols, usenet 2 to 5. With 3.5 points the
	// preferred protocol wins at equal format and language (worst case 2+3.5 against 5), but never
	// against a better format (the smallest step between two formats is 8 points; best case 5+3.5
	// against 0.75 stays below that) or the right language (20 points).
	wPrefer = 3.5
	wSize   = 5.0

	wInside     = -10.0 // words of the title in order, with other words in between
	wContinues  = -10.0 // the title is followed by more title words
	wBefore     = -8.0  // a content word right before the title
	wBigEbook   = -40.0
	wCollected  = -20.0 // an omnibus, box set or the like that was not asked for
	wVolUnknown = -5.0  // no volume number, but the release has the title of the volume
	wSeriesHit  = 0.8   // share of the title score for a release that names the series and the exact volume
)

// Format points per media type, from the best to the worst.
var formatPoints = map[metadata.MediaType]map[string]float64{
	metadata.MediaBook:  {"epub": 30, "azw3": 22, "mobi": 14, "pdf": 6},
	metadata.MediaManga: {"cbz": 30, "cbr": 22, "cb7": 14, "pdf": 8, "epub": 4},
	metadata.MediaComic: {"cbz": 30, "cbr": 22, "cb7": 14, "pdf": 8, "epub": 4},
}

// Part is one line of a score.
type Part struct {
	Name   string  `json:"name"`
	Points float64 `json:"points"`
}

// Score is how well a release fits a request.
type Score struct {
	Total    float64 `json:"total"`
	Rejected string  `json:"rejected,omitempty"` // why the release is out of the question
	// NotAuto is why the worker does not grab the release by itself, although it is not out of the question.
	NotAuto  string `json:"not_auto,omitempty"`
	Pack     bool   `json:"pack"`     // the wanted volume is only inside a range or "complete"
	Format   string `json:"format"`   // "epub", "cbz" ... or ""
	Language string `json:"language"` // "de", "en" ... or "" if the release names none; "multi"
	Parts    []Part `json:"parts"`
}

func (s *Score) add(name string, pts float64) {
	if pts != 0 {
		s.Parts = append(s.Parts, Part{Name: name, Points: round1(pts)})
		s.Total += pts
	}
}

// AutoOK tells whether the worker may grab a release with this score without asking.
func (s Score) AutoOK() bool {
	return s.Rejected == "" && s.NotAuto == "" && s.Total >= AutoMinScore
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// ScoreRelease rates a release for a request. It is pure: now is the time the age is measured at.
// A rejected release has a reason and no score worth anything.
func ScoreRelease(w Wanted, r Release, now time.Time) Score {
	sc := Score{Parts: []Part{}}
	reject := func(why string) Score {
		sc.Rejected, sc.Total = why, 0
		return sc
	}
	words := releaseWords(r.Title)
	sc.Format = detectFormat(r.Title, words)
	sc.Language = detectLanguage(r.Title)

	// Unwanted kinds of media.
	for _, x := range words {
		switch x {
		case "audiobook", "hoerbuch", "unabridged", "m4b", "mp3", "flac", "audible":
			return reject("audiobook")
		}
	}

	notAuto := func(why string) {
		if sc.NotAuto == "" {
			sc.NotAuto = why
		}
	}
	// pack: the release holds several volumes and may be large.
	pack := detectVolumes(r.Title).pack()
	// inRange: an explicit range of a manga or comic release holds the wanted volume.
	inRange := false
	if w.MediaType == metadata.MediaBook {
		if why := scoreBookText(&sc, w, r, notAuto); why != "" {
			return reject(why)
		}
	} else {
		// Title and author.
		titleW, authorW := contentWords(w.Title), contentWords(firstAuthor(w.Author))
		if len(titleW) == 0 {
			return reject("the request has no title")
		}
		set := map[string]bool{}
		for _, x := range words {
			set[x] = true
		}
		cover := func(ws []string) float64 {
			if len(ws) == 0 {
				return 0
			}
			n := 0
			for _, x := range ws {
				if set[x] {
					n++
				}
			}
			return float64(n) / float64(len(ws))
		}
		tc := cover(titleW)
		if tc < 0.75 {
			return reject("the title does not match")
		}
		sc.add("title", wTitle*tc)
		ac, _, authorHits := matchAuthor(words, authorW)
		if len(authorW) > 0 {
			// A short title alone ("Dune") fits too many books; without the author it is not enough.
			if ac == 0 && len(titleW) <= 2 && w.MediaType == metadata.MediaBook {
				return reject("the author does not match")
			}
			sc.add("author", wAuthor*ac)
		}
		known := map[string]bool{}
		for _, x := range append(append([]string{}, titleW...), authorW...) {
			known[x] = true
		}
		maps.Copy(known, authorHits)
		extra := 0.0
		for _, x := range words {
			if !known[x] && !noiseWord(x) {
				extra++
			}
		}
		sc.add("extra words", -math.Min(extra*wExtraWord, maxExtra))

		// Volume. Only series have one.
		if w.Volume != nil {
			vs := detectSeriesVolumes(r.Title, w)
			pack = vs.pack()
			switch {
			case len(vs.ranges) == 0 && slices.Contains(vs.singles, *w.Volume):
				sc.add("volume", wVolExact)
			case vs.containsExact(*w.Volume):
				inRange = len(vs.ranges) > 0
				sc.Pack = true
				sc.add("volume (pack)", wVolInPack)
			case vs.complete && len(vs.ranges) == 0 && len(vs.singles) == 0:
				sc.Pack = true
				sc.add("volume (pack)", wVolInPack)
				notAuto("no volume number") // nobody knows whether it reaches that volume
			case len(vs.singles) > 0 || len(vs.ranges) > 0:
				return reject("another volume")
			default:
				// The wrong volume is worse than none: without a number only the volume's own title will do.
				sc.add("volume unknown", wVolMissing)
				if vs.ambiguous || !hasOwnTitle(w, r.Title) {
					notAuto("no volume number")
				}
			}
		} else {
			switch vs := detectVolumes(r.Title); {
			case vs.pack():
				sc.add("complete", wVolPack)
			case vs.any():
				sc.add("single volume", wVolSingle)
			}
		}
	}

	// Collected editions: omnibus volume 1 is not volume 1. They can still be picked by hand.
	if !collectedName(w.Title) && !collectedName(w.Series) &&
		collectedRelease(w, r.Title, inRange) {
		sc.add("collected edition", wCollected)
		notAuto("collected edition")
	}

	// Format.
	if p, ok := formatPoints[w.MediaType][sc.Format]; ok {
		sc.add("format "+strings.ToUpper(sc.Format), p)
	} else if sc.Format != "" {
		return reject("format " + strings.ToUpper(sc.Format) + " is not wanted")
	}

	// Language.
	if want := LanguageCode(w.Language); want != "" {
		switch {
		case sc.Language == want || sc.Language == "multi":
			sc.add("language", wLangMatch)
		case sc.Language == "":
			// An untagged release is most often English.
			if want == "en" {
				sc.add("language", 5)
			} else {
				sc.add("language unknown", wLangMissing)
			}
		default:
			sc.add("language mismatch", wLangWrong)
		}
	}

	// Availability.
	switch Protocol(r.Protocol) {
	case Torrent:
		if r.Seeders != nil && *r.Seeders <= 0 {
			return reject("no seeders")
		}
		if r.Seeders != nil {
			sc.add("seeders", wSeedersMax*math.Min(1, math.Log10(float64(*r.Seeders)+1)/2))
		}
	case Usenet:
		if !r.PublishDate.IsZero() {
			days := now.Sub(r.PublishDate).Hours() / 24
			switch {
			case days <= 30:
				sc.add("age", 5)
			case days <= 365:
				sc.add("age", 4)
			case days <= 1500:
				sc.add("age", 3)
			default:
				sc.add("age", 2) // may be gone from the providers
			}
		}
	default:
		return reject("unknown protocol")
	}

	// Preferred protocol.
	if w.Prefer != "" && w.Prefer != PreferNone && Protocol(r.Protocol) == Protocol(w.Prefer) {
		sc.add("preferred protocol", wPrefer)
	}

	// Size.
	if why := sizeCheck(w, r.Size, pack); why != "" {
		return reject(why)
	}
	if r.Size > 0 {
		sc.add("size", wSize)
	}
	if w.MediaType == metadata.MediaBook && bigEbook(sc.Format, r.Size, r.Title, pack) {
		sc.add("large for an ebook", wBigEbook)
		notAuto("too large for an ebook")
	}
	sc.Total = round1(sc.Total)
	if sc.NotAuto == "" && sc.Total < AutoMinScore {
		sc.NotAuto = "score too low"
	}
	return sc
}

const (
	kib = 1 << 10
	mib = 1 << 20
	gib = 1 << 30
)

func sizeCheck(w Wanted, size int64, pack bool) string {
	if size <= 0 {
		return ""
	}
	lo, hi := int64(10*kib), int64(gib)
	if w.MediaType != metadata.MediaBook {
		lo, hi = mib, 2*gib
	}
	if pack {
		lo, hi = mib, 100*gib
	}
	switch {
	case size < lo:
		return "too small"
	case size > hi:
		return "too large"
	}
	return ""
}

// Scored is a release with its score.
type Scored struct {
	Release     Release `json:"release"`
	Score       Score   `json:"score"`
	Recommended bool    `json:"recommended"`
}

// Rank scores releases and orders them: acceptable ones by score, rejected ones at the end.
func Rank(w Wanted, rs []Release, now time.Time) []Scored {
	out := make([]Scored, len(rs))
	for i, r := range rs {
		out[i] = Scored{Release: r, Score: ScoreRelease(w, r, now)}
	}
	// Stable insertion by (rejected last, score desc); lists are short (up to a few hundred).
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && better(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	// The recommended release is the one the worker would grab by itself.
	if i := bestAuto(out, nil); i >= 0 {
		out[i].Recommended = true
	}
	return out
}

// bestAuto is the index of the release the worker grabs from a ranked list: the best one it may grab,
// a single volume before any pack. Releases skip returns true for do not count. -1 if there is none.
func bestAuto(ranked []Scored, skip func(Release) bool) int {
	pack := -1
	for i := range ranked {
		if !ranked[i].Score.AutoOK() || skip != nil && skip(ranked[i].Release) {
			continue
		}
		if !ranked[i].Score.Pack {
			return i
		}
		if pack < 0 {
			pack = i
		}
	}
	return pack
}

func better(a, b Scored) bool {
	ar, br := a.Score.Rejected != "", b.Score.Rejected != ""
	if ar != br {
		return !ar
	}
	return a.Score.Total > b.Score.Total
}

// ---- words ----

var germanFold = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "Ä", "ae", "Ö", "oe", "Ü", "ue")

// fold lower-cases, strips diacritics and splits at everything that is not a letter or a digit.
func fold(s string) []string {
	s = norm.NFKD.String(germanFold.Replace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case r == '\'' || r == '’':
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

func releaseWords(title string) []string { return fold(title) }

var stopWords = map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "der": true, "die": true, "das": true,
	"und": true, "ein": true, "eine": true, "le": true, "la": true, "les": true, "el": true, "de": false}

// contentWords are the words of a title that count for the match.
func contentWords(s string) []string {
	var out []string
	for _, w := range fold(s) {
		if !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

func firstAuthor(a string) string {
	for _, sep := range []string{",", ";", " & ", " and ", " und "} {
		if i := strings.Index(a, sep); i > 0 {
			a = a[:i]
		}
	}
	return a
}

// Words that say something about a release's form, not its content.
var noise = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`epub azw3 azw mobi pdf cbz cbr cb7 cbt rar zip 7z ebook ebooks book books retail
		digital scan scans manga comic comics novel vol volume volumes v no issue issues ch chapter chapters
		german deutsch ger deu english eng en de fr french francais spanish es italian it japanese jp jpn multi
		complete collection series batch repack proper true web hq lq oebps kindle kobo calibre ocr
		edition ausgabe hardcover paperback taschenbuch gebundene neuausgabe sonderausgabe roman illustrated nzb
		by from the a of and der die das und
		omnibus compendium kompendium schuber sammelschuber gesamtband doppelband gesamtausgabe boxset bundle `) {
		noise[w] = true
	}
}

func noiseWord(w string) bool {
	if noise[w] || stopWords[w] {
		return true
	}
	if _, err := strconv.Atoi(w); err == nil { // volume numbers, years, counts
		return true
	}
	return false
}

// ---- format, language, volume ----

func detectFormat(title string, words []string) string {
	best := ""
	rank := func(f string) int {
		switch f {
		case "epub":
			return 1
		case "cbz":
			return 2
		case "azw3", "azw":
			return 3
		case "cbr":
			return 4
		case "mobi":
			return 5
		case "cb7":
			return 6
		case "pdf":
			return 7
		}
		return 99
	}
	for _, w := range words {
		switch w {
		case "epub", "cbz", "cbr", "cb7", "mobi", "pdf":
		case "azw3", "azw":
			w = "azw3"
		default:
			continue
		}
		if best == "" || rank(w) < rank(best) {
			best = w
		}
	}
	return best
}

var languageNames = map[string]string{
	"german": "de", "deutsch": "de", "ger": "de", "deu": "de", "de": "de", "ger.": "de",
	"english": "en", "englisch": "en", "eng": "en", "en": "en",
	"french": "fr", "francais": "fr", "fra": "fr", "fre": "fr", "fr": "fr",
	"spanish": "es", "espanol": "es", "spa": "es", "es": "es",
	"italian": "it", "italiano": "it", "ita": "it", "it": "it",
	"japanese": "ja", "jpn": "ja", "jp": "ja", "ja": "ja",
	"dutch": "nl", "nld": "nl", "nl": "nl",
	"portuguese": "pt", "por": "pt", "pt": "pt",
	"russian": "ru", "rus": "ru", "ru": "ru",
	"polish": "pl", "pol": "pl", "pl": "pl",
}

// LanguageCode returns the two letter code of a language given as a code ("de", "de-DE", "deu") or a
// name ("German", "Deutsch"); "" if it is not known.
func LanguageCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "-_"); i > 0 {
		s = s[:i]
	}
	return languageNames[s]
}

var reToken = regexp.MustCompile(`[\pL\pN]+`)

// ambiguous are tags that are also words or other things: they count as a language only when
// written in capitals, as release names do ("GER", "DE", "EN").
var ambiguous = map[string]bool{"de": true, "en": true, "it": true, "es": true, "pl": true, "pt": true, "ger": true,
	"jp": true, "fr": true, "nl": true, "ru": true, "ja": true, "por": true, "pol": true, "spa": true, "ita": true,
	"rus": true, "eng": true, "deu": true, "fra": true, "fre": true, "jpn": true, "nld": true}

// detectLanguage reads language tags from a release name: German, Deutsch, GER, DE, English, EN,
// "MULTi". "" if there is none; "multi" if it names several languages.
func detectLanguage(title string) string {
	found := map[string]bool{}
	multi := false
	for _, tok := range reToken.FindAllString(title, -1) {
		low := strings.ToLower(norm.NFKD.String(tok))
		low = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, low)
		if low == "multi" || low == "dual" {
			multi = true
			continue
		}
		code, ok := languageNames[low]
		if !ok {
			continue
		}
		if ambiguous[low] && tok != strings.ToUpper(tok) {
			continue
		}
		found[code] = true
	}
	switch {
	case multi || len(found) > 1:
		return "multi"
	case len(found) == 1:
		for c := range found {
			return c
		}
	}
	return ""
}

// volumes are the volume numbers a release name mentions.
type volumes struct {
	singles  []float64
	ranges   [][2]float64
	complete bool
	// ambiguous: several unmarked numbers, one of them the wanted one (see detectSeriesVolumes).
	ambiguous bool
}

var (
	reRange  = regexp.MustCompile(`(?i)\b(?:v(?:ol(?:ume)?s?)?\.?|band|bd\.?|tome|#|no\.?)?\s*0*(\d{1,4}(?:\.\d)?)\s*(?:-|–|to|bis)\s*(?:v(?:ol(?:ume)?)?\.?\s*)?0*(\d{1,4}(?:\.\d)?)\b`)
	reVolume = regexp.MustCompile(`(?i)(?:\bv(?:ol(?:ume)?s?)?\.?|\bband|\bbd\.?|\btome|\bissue|\bno\.?|#)\s*0*(\d{1,4}(?:\.\d)?)\b`)
	reCmpl   = regexp.MustCompile(`(?i)\b(complete|collection|batch|gesamtausgabe|komplett|alle baende|all volumes|vol\.? ?1 ?-)`)
	reYear   = regexp.MustCompile(`\b(19|20)\d{2}\b`)
)

func detectVolumes(title string) volumes {
	var v volumes
	t := title
	if reCmpl.MatchString(t) {
		v.complete = true
	}
	v.ranges = findRanges(t)
	if len(v.ranges) == 0 {
		for _, m := range reVolume.FindAllStringSubmatch(t, -1) {
			n, _ := strconv.ParseFloat(m[1], 64)
			v.singles = append(v.singles, n)
		}
	}
	return v
}

// findRanges are the volume ranges in a release name ("v01-12", "01-20").
func findRanges(t string) (out [][2]float64) {
	for _, m := range reRange.FindAllStringSubmatch(t, -1) {
		a, _ := strconv.ParseFloat(m[1], 64)
		b, _ := strconv.ParseFloat(m[2], 64)
		// A range needs a volume marker, or small numbers; "1999-2004" is a span of years.
		if a < b && b < 1000 && (reVolume.MatchString(m[0]) || strings.ContainsAny(strings.ToLower(m[0]), "v#") || b-a >= 1) && !reYear.MatchString(m[0]) {
			out = append(out, [2]float64{a, b})
		}
	}
	return out
}

// Collected editions, looked for in the folded words of a name. Those of reRenumbered hold several
// volumes in one and count them anew; those of rePackName may also just describe a pack of the ordinary
// volumes. "Sammelband" is neither: German manga releases use it for ordinary volumes.
var (
	reRenumbered = regexp.MustCompile(`\b(omnibus|gesamtband|doppelband|[ck]ompendium|[2-9] ?in ?1)\b`)
	rePackName   = regexp.MustCompile(`\b(box ?set|boxed set|(sammel)?schuber|gesamtausgabe|(complete|ultimate) collection|bundle)\b`)
)

func collectedName(s string) bool {
	t := strings.Join(fold(s), " ")
	return reRenumbered.MatchString(t) || rePackName.MatchString(t)
}

// collectedRelease tells whether a release is a collected edition as far as the request cares. Manga and
// comics without a wanted volume ask for the whole series, which any of them is good for; with one, a
// name for a pack is fine if an explicit range (inRange) shows the ordinary volumes.
func collectedRelease(w Wanted, title string, inRange bool) bool {
	if w.MediaType == metadata.MediaBook {
		return collectedName(title) || w.Volume == nil && holdsRange(title, w)
	}
	if w.Volume == nil || !collectedName(title) {
		return false
	}
	return !inRange || reRenumbered.MatchString(strings.Join(fold(title), " "))
}

// reNumberChain is an ISBN or the like, whose parts are no volume range.
var reNumberChain = regexp.MustCompile(`\d+(?:-\d+){2,}`)

// holdsRange tells whether a release name has a range of two or more volumes ("1-7") besides what the
// wanted title and series name spell out.
func holdsRange(title string, w Wanted) bool {
	t := reNumberChain.ReplaceAllString(withoutNames(title, w), " | ")
	return slices.ContainsFunc(findRanges(t), func(r [2]float64) bool { return r[1]-r[0] >= 1 })
}

func (v volumes) any() bool  { return len(v.singles) > 0 || len(v.ranges) > 0 || v.complete }
func (v volumes) pack() bool { return len(v.ranges) > 0 || v.complete }

func (v volumes) contains(n float64) bool {
	for _, s := range v.singles {
		if s == n {
			return true
		}
	}
	for _, r := range v.ranges {
		if n >= r[0] && n <= r[1] {
			return true
		}
	}
	return false
}
