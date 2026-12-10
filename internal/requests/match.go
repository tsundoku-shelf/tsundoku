package requests

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Matching of book releases: the wanted title is looked for as a sequence of words in the release name
// (not as a bag of words), the author by surname with a little tolerance for spelling, and the volume
// number by the markers release names use. See docs/requests.md.

// bookMatch is what the text of a release name says about a wanted book.
type bookMatch struct {
	tokens []string // the words of the release name, without the scene group tag
	// cover is the share of the content words of the title found anywhere in the release.
	cover float64
	// whole: the title is in the release as one run of words (only stop words and noise may sit in it).
	whole bool
	// gaps: the words of the title are in the release in order, with other words in between.
	gaps bool
	// continues: the title is followed by more title words ("Dune Messiah" for "Dune").
	continues bool
	// before: a content word sits right before the title ("Children of Dune").
	before bool
	// extra is the number of words that belong neither to title, author, series nor to the noise.
	extra       int
	authorCover float64
	surname     bool // the surname of the author is in the release (or nothing is known about the author)
	hasAuthor   bool
	seriesFound bool // the series name is in the release as one run of words
	titleNums   map[float64]bool
}

var (
	reScene = regexp.MustCompile(`-([A-Za-z0-9]{2,20})\s*$`)
	reExt   = regexp.MustCompile(`(?i)\.(epub|mobi|azw3?|pdf|nzb|zip|rar|cbz|cbr)$`)
)

// passWords are words that may sit between a title and what follows it without being part of either.
var passWords = map[string]bool{"by": true, "von": true, "from": true, "par": true}

var articleWords = map[string]bool{"the": true, "a": true, "an": true, "der": true, "die": true, "das": true, "ein": true, "eine": true,
	"le": true, "la": true, "les": true, "el": true}

// stripScene removes the extension and a scene group tag ("-BitBook", "-CALIBRE") from a release name.
// A tag is the text after the last "-" when it is a single word that is not part of what is wanted.
func stripScene(title string, keep map[string]bool) string {
	t := strings.TrimSpace(title)
	t = reExt.ReplaceAllString(t, "")
	m := reScene.FindStringSubmatchIndex(t)
	if m == nil {
		return t
	}
	for _, f := range fold(t[m[2]:m[3]]) {
		if keep[f] {
			return t
		}
	}
	if len(fold(t[:m[0]])) < 3 {
		return t
	}
	return t[:m[0]]
}

func wantedTitle(s string) string {
	if t := metadata.StripEdition(s); len(fold(t)) > 0 {
		return t
	}
	return s
}

// findSeq returns the start of the run n in h, or -1.
func findSeq(h, n []string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		ok := true
		for j := range n {
			if h[i+j] != n[j] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

// findGapped looks for the words n in h in order and returns the shortest stretch that holds them, and
// the words of that stretch that are not part of n.
func findGapped(h, n []string) (start, end int, gap []string, ok bool) {
	best := -1
	for i := range h {
		if h[i] != n[0] {
			continue
		}
		j, k := i, 0
		for j < len(h) && k < len(n) {
			if h[j] == n[k] {
				k++
			}
			j++
		}
		if k == len(n) && (best < 0 || j-i < best) {
			best, start, end = j-i, i, j
		}
	}
	if best < 0 {
		return 0, 0, nil, false
	}
	k := 0
	for _, x := range h[start:end] {
		if k < len(n) && x == n[k] {
			k++
		} else {
			gap = append(gap, x)
		}
	}
	return start, end, gap, true
}

// variants of the title as a word sequence: complete, and without a leading article.
func titleVariants(tt []string) [][]string {
	out := [][]string{tt}
	if len(tt) > 1 && articleWords[tt[0]] {
		out = append(out, tt[1:])
	}
	return out
}

func lev1(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if d := len(ra) - len(rb); d > 1 || d < -1 {
		return false
	}
	i := 0
	for i < len(ra) && i < len(rb) && ra[i] == rb[i] {
		i++
	}
	switch {
	case len(ra) == len(rb):
		return string(ra[i+1:]) == string(rb[i+1:])
	case len(ra) > len(rb):
		return string(ra[i+1:]) == string(rb[i:])
	}
	return string(ra[i:]) == string(rb[i+1:])
}

// nameMatch tells whether a release word is the wanted name word: equal, or one letter off for words of
// four letters and more ("Mark" and "Marc").
func nameMatch(rel, want string) bool {
	return rel == want || (len([]rune(want)) >= 4 && len([]rune(rel)) >= 4 && lev1(rel, want))
}

func matchBook(w Wanted, releaseTitle string) bookMatch {
	var m bookMatch
	tt := fold(wantedTitle(w.Title))
	titleW := contentWords(wantedTitle(w.Title))
	authorT := fold(firstAuthor(w.Author))
	seriesT := fold(w.Series)
	keep := map[string]bool{}
	for _, l := range [][]string{tt, authorT, seriesT} {
		for _, x := range l {
			keep[x] = true
		}
	}
	m.titleNums = map[float64]bool{}
	for _, x := range tt {
		if n, err := strconv.ParseFloat(x, 64); err == nil {
			m.titleNums[n] = true
		}
	}
	rt := fold(stripScene(releaseTitle, keep))
	m.tokens = rt
	set := map[string]bool{}
	for _, x := range rt {
		set[x] = true
	}
	if len(titleW) > 0 {
		n := 0
		for _, x := range titleW {
			if set[x] {
				n++
			}
		}
		m.cover = float64(n) / float64(len(titleW))
	}

	// Author.
	known := map[string]bool{}
	for _, l := range [][]string{titleW, authorT, seriesT} {
		for _, x := range l {
			known[x] = true
		}
	}
	m.hasAuthor = len(authorT) > 0
	m.surname = !m.hasAuthor
	if m.hasAuthor {
		found := 0
		for ai, a := range authorT {
			hit := false
			for _, x := range rt {
				if nameMatch(x, a) {
					hit = true
					known[x] = true
				}
			}
			if hit {
				found++
				if ai == len(authorT)-1 {
					m.surname = true
				}
			}
		}
		m.authorCover = float64(found) / float64(len(authorT))
	}

	// Series name as a run.
	if len(seriesT) > 0 && findSeq(rt, seriesT) >= 0 {
		m.seriesFound = true
	}

	// Title as a sequence.
	start, end := -1, -1
	for _, v := range titleVariants(tt) {
		if len(v) == 0 {
			continue
		}
		if i := findSeq(rt, v); i >= 0 {
			start, end, m.whole = i, i+len(v), true
			break
		}
	}
	if !m.whole && len(tt) > 0 {
		for _, v := range titleVariants(tt) {
			if len(v) == 0 {
				continue
			}
			i, j, gap, ok := findGapped(rt, v)
			if !ok {
				continue
			}
			start, end = i, j
			inside := false
			for _, g := range gap {
				if !noiseWord(g) {
					inside = true
				}
			}
			if inside {
				m.gaps = true
			} else {
				m.whole = true
			}
			break
		}
	}
	unknown := func(x string) bool { return !known[x] && !noiseWord(x) }
	if start >= 0 && (m.whole || m.gaps) {
		k := end
		for k < len(rt) && (stopWords[rt[k]] || passWords[rt[k]]) {
			k++
		}
		if k < len(rt) && unknown(rt[k]) && m.whole {
			m.continues = true
		}
		k = start - 1
		for k >= 0 && (stopWords[rt[k]] || passWords[rt[k]]) {
			k--
		}
		if k >= 0 && unknown(rt[k]) {
			m.before = true
		}
	}
	for _, x := range rt {
		if unknown(x) {
			m.extra++
		}
	}
	return m
}

// ---- volumes of books ----

var (
	reBookVol = regexp.MustCompile(`(?i)(?:\bband|\bbd\.?|\bbook|\bbuch|\bteil|\bfolge|\bpart|\bnr\.?|\bvol(?:ume)?s?\.?|\btome|#)[\s._]*0*(\d{1,3}(?:\.\d)?)\b`)
	// A number with a leading zero between separators ("Cryptos.02.-.Canvas", "Olympus 03 - ..."), a number
	// at the start followed by a dash or dot ("02 - Title.epub"), and a number before a dash that follows text.
	reBarePad   = regexp.MustCompile(`(?:^|[\s._\[(])(0\d(?:\.\d)?)(?:$|[\s._\])-])`)
	reBareStart = regexp.MustCompile(`^\s*0*(\d{1,3}(?:\.\d)?)\s*[-–.]\s*\pL`)
	reBareDash  = regexp.MustCompile(`[\s._]0*(\d{1,2}(?:\.\d)?)[\s._]*-[\s._]*\pL`)
)

// detectBookVolumes reads the volume numbers of a book release name. Numbers that are part of the wanted
// title (skip) and years are not volumes.
func detectBookVolumes(title string, skip map[float64]bool) volumes {
	t := reExt.ReplaceAllString(strings.TrimSpace(title), "")
	v := detectVolumes(t)
	add := func(s string) {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || n >= 1000 || skip[n] {
			return
		}
		for _, x := range v.singles {
			if x == n {
				return
			}
		}
		v.singles = append(v.singles, n)
	}
	kept := v.singles[:0]
	for _, n := range v.singles {
		if n < 1000 && !skip[n] {
			kept = append(kept, n)
		}
	}
	v.singles = kept
	if len(v.ranges) > 0 {
		return v
	}
	for _, re := range []*regexp.Regexp{reBookVol, reBarePad, reBareStart, reBareDash} {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			add(m[1])
		}
	}
	return v
}

// containsExact tells whether a single volume number equals n; ranges count only for whole numbers.
func (v volumes) containsExact(n float64) bool {
	for _, s := range v.singles {
		if math.Abs(s-n) < 1e-9 {
			return true
		}
	}
	if n == math.Trunc(n) {
		for _, r := range v.ranges {
			if n >= r[0] && n <= r[1] {
				return true
			}
		}
	}
	return false
}

// scoreBookText scores title, author, extra words and volume of a book release. It returns a reason if the
// release is out of the question; reasons not to grab it automatically go to notAuto.
func scoreBookText(sc *Score, w Wanted, r Release, notAuto func(string)) string {
	if len(contentWords(wantedTitle(w.Title))) == 0 {
		return "the request has no title"
	}
	m := matchBook(w, r.Title)
	titleW := contentWords(wantedTitle(w.Title))

	// Volume first: a release of the series with the exact volume number may stand in for a title the
	// release does not spell out.
	var vs volumes
	exact := false
	if w.Volume != nil {
		vs = detectBookVolumes(r.Title, m.titleNums)
		exact = vs.containsExact(*w.Volume) && !vs.pack()
	}
	seriesRoute := !m.whole && m.cover < 1 && w.Series != "" && m.seriesFound && exact
	if m.cover < 0.75 && !seriesRoute {
		return "the title does not match"
	}

	switch {
	case seriesRoute:
		sc.add("title (series and volume)", wTitle*wSeriesHit)
	case m.whole:
		sc.add("title", wTitle)
	default:
		sc.add("title", wTitle*m.cover)
	}
	switch {
	case m.gaps:
		sc.add("words inside the title", wInside)
		notAuto("words inside the title")
	case !m.whole && !seriesRoute:
		notAuto("the title is incomplete")
	}
	if m.continues {
		sc.add("title continues", wContinues)
		if m.hasAuthor {
			notAuto("the title continues")
		}
	}
	if m.before {
		sc.add("words before the title", wBefore)
		if len(titleW) <= 2 {
			notAuto("the title continues")
		}
	}

	// Author.
	if m.hasAuthor {
		// A short title alone ("Dune") fits too many books; without the author it is not enough.
		if m.authorCover == 0 && len(titleW) <= 2 {
			return "the author does not match"
		}
		sc.add("author", wAuthor*m.authorCover)
		if !m.surname {
			notAuto("the author does not match")
		}
	}
	sc.add("extra words", -math.Min(float64(m.extra)*wExtraWord, maxExtra))

	// Volume.
	if w.Volume != nil {
		fractional := *w.Volume != math.Trunc(*w.Volume)
		switch {
		case exact:
			sc.add("volume", wVolExact)
		case vs.containsExact(*w.Volume):
			sc.add("volume (pack)", wVolPack)
		case vs.complete && len(vs.ranges) == 0 && len(vs.singles) == 0:
			sc.add("volume (pack)", wVolPack)
			if fractional {
				notAuto("no volume number")
			}
		case vs.any() && !(vs.complete && len(vs.singles) == 0 && len(vs.ranges) == 0):
			return "another volume"
		default:
			distinct := w.Series != "" && metadata.NormalizeTitle(w.Title) != metadata.NormalizeTitle(w.Series)
			if distinct && m.whole && !m.continues && !m.before {
				sc.add("volume unknown", wVolUnknown)
			} else {
				sc.add("volume unknown", wVolMissing)
				notAuto("no volume number")
			}
		}
	}
	return ""
}

var reCollection = regexp.MustCompile(`(?i)\b(illustrated|illustriert|collection|omnibus|complete|box ?set|gesamtausgabe|sammlung|bundle|anthology|trilogy|trilogie)\b`)

// bigEbook tells whether a release of an ebook format is too large for one book.
func bigEbook(format string, size int64, title string) bool {
	switch format {
	case "epub", "azw3", "mobi":
		return size > maxEbookSize && !reCollection.MatchString(title)
	}
	return false
}
