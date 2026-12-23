package requests

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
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

// The shortest folded forms that may stand for each other: a single word of a name, and a whole name
// written together. And the most release words a name written apart may be spread over.
const (
	minFoldedWord = 4
	minJoinedName = 6
	maxNameRun    = 4
)

// joinName writes words together and folds the result again, for what meets at the seams.
func joinName(folded []string) string { return library.FoldNameWord(strings.Join(folded, "")) }

// rotations are the joined forms of the folded words, started at each of them ("natsu hyuuga" is also
// "hyuuga natsu").
func rotations(folded []string) []string {
	out := make([]string, len(folded))
	for i := range folded {
		out[i] = joinName(slices.Concat(folded[i:], folded[:i]))
	}
	return out
}

// matchAuthor looks for the words of an author name in the words of a release name. cover is the share of
// the name words found, surname whether the last one is among them, and hits are the release words that
// belong to the name. A word also counts in another spelling ("Otomo", "Ootomo"), and the whole name counts
// if a few adjacent words written together give it, in either order ("Natsu Hyuuga" for "Hyuganatsu").
func matchAuthor(release, author []string) (cover float64, surname bool, hits map[string]bool) {
	hits = map[string]bool{}
	if len(author) == 0 {
		return 0, false, hits
	}
	rel := make([]string, len(release))
	for i, x := range release {
		rel[i] = library.FoldNameWord(x)
	}
	want := make([]string, len(author))
	found := 0
	for ai, a := range author {
		want[ai] = library.FoldNameWord(a)
		long := utf8.RuneCountInString(want[ai]) >= minFoldedWord
		hit := false
		for i, x := range release {
			if nameMatch(x, a) || long && rel[i] == want[ai] {
				hit = true
				hits[x] = true
			}
		}
		if hit {
			found++
			if ai == len(author)-1 {
				surname = true
			}
		}
	}
	cover = float64(found) / float64(len(author))

	names := rotations(want)
	for i := range rel {
		for j := i + 1; j <= len(rel) && j-i <= maxNameRun; j++ {
			for _, joined := range rotations(rel[i:j]) {
				if utf8.RuneCountInString(joined) >= minJoinedName && slices.Contains(names, joined) {
					cover, surname = 1, true
					for _, x := range release[i:j] {
						hits[x] = true
					}
					break
				}
			}
		}
	}
	return cover, surname, hits
}

// withoutAuthor is a search query without the words of the wanted author, in whatever spelling they are
// typed; words of the wanted title or series stay. "" if there is nothing else to ask: the query names no
// author word, or nothing but the author.
func withoutAuthor(q string, w Wanted) string {
	var tokens []string
	fields := strings.Fields(q)
	for _, f := range fields {
		tokens = append(tokens, fold(f)...)
	}
	_, _, hits := matchAuthor(tokens, fold(firstAuthor(w.Author)))
	wanted := map[string]bool{}
	for _, x := range append(fold(w.Title), fold(w.Series)...) {
		wanted[x] = true
	}
	var kept []string
	removed, content := false, false
	for _, f := range fields {
		ts := fold(f)
		if len(ts) == 0 {
			continue // a lone dash or the like
		}
		if !slices.ContainsFunc(ts, func(x string) bool { return !hits[x] || wanted[x] }) {
			removed = true
			continue
		}
		kept = append(kept, f)
		content = content || slices.ContainsFunc(ts, func(x string) bool { return wanted[x] && !stopWords[x] || !noiseWord(x) })
	}
	if !removed || !content {
		return ""
	}
	return strings.Join(kept, " ")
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
		cover, surname, hits := matchAuthor(rt, authorT)
		m.authorCover, m.surname = cover, surname
		maps.Copy(known, hits)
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
	// at the start followed by a dash or dot ("02 - Title.epub"), and a number before a dash (or several,
	// "Title 1 -- Author") that follows text.
	reBarePad   = regexp.MustCompile(`(?:^|[\s._\[(])(0\d(?:\.\d)?)(?:$|[\s._\])-])`)
	reBareStart = regexp.MustCompile(`^\s*0*(\d{1,3}(?:\.\d)?)\s*[-–.]\s*\pL`)
	reBareDash  = regexp.MustCompile(`[\s._]0*(\d{1,2}(?:\.\d)?)[\s._]*-+[\s._]*\pL`)
)

// detectBookVolumes reads the volume numbers of a book release name. Numbers that are part of the wanted
// title (skip) and years are not volumes, except a number that follows the title or series name.
func detectBookVolumes(title string, w Wanted, skip map[float64]bool) volumes {
	t := reExt.ReplaceAllString(strings.TrimSpace(title), "")
	v := detectVolumes(t)
	add := func(n float64) {
		if !slices.Contains(v.singles, n) {
			v.singles = append(v.singles, n)
		}
	}
	v.singles = slices.DeleteFunc(v.singles, func(n float64) bool { return n >= 1000 || skip[n] })
	if len(v.ranges) > 0 {
		return v
	}
	for _, re := range []*regexp.Regexp{reBookVol, reBarePad, reBareStart, reBareDash} {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil && n < 1000 && !skip[n] {
				add(n)
			}
		}
	}
	// "Die Reihe 3 Das Buch": the title is gone from the text, so its own digits cannot be meant.
	for _, b := range bareNumbers(withoutNames(title, w)) {
		if b.afterName {
			add(b.n)
		}
	}
	return v
}

// ---- volumes of manga and comics ----

// nameMark stands for the wanted title or series name that was taken out of a release name.
const nameMark = "\x01"

var (
	reWord = regexp.MustCompile(`[\pL\pM\pN'’]+`)
	// The number a request title may carry at its end, with or without a marker ("Band 21", "Title 21").
	reTitleNumber = regexp.MustCompile(`(?i)(?:^|[\s_.,:-]+|#\s*)(?:(?:einzelband|sammelband|band|bd|volume|vol|v|tome|issue|no|nr|heft|ausgabe|teil|buch|book|folge|part)\.?\s*|#\s*)?0*(\d+(?:\.\d+)?)\s*$`)
	// Numbers that are never a volume: chapters, dates, sizes and counters of the parts of a post.
	reChapter     = regexp.MustCompile(`(?i)(?:\b(?:chapters?|chap|ch|kapitel|kap)[\s.#]*|\bc)\d+(?:\.\d)?(?:\s*-\s*c?\d+(?:\.\d)?)?\b`)
	reDate        = regexp.MustCompile(`\b(?:(?:\d{1,2}\.\d{1,2}\.|\d{1,2}-\d{1,2}-|\d{1,2}/\d{1,2}/)(?:19|20)\d{2}|(?:19|20)\d{2}[./-]\d{1,2}[./-]\d{1,2})\b`)
	reFileSize    = regexp.MustCompile(`(?i)\b\d+(?:[.,]\d+)?\s*(?:kb|mb|gb|mib|gib|dpi|px|seiten|pages)\b`)
	rePartCounter = regexp.MustCompile(`(?i)[\[(]\s*\d+\s*(?:/|of|von)\s*\d+\s*[\])]|\b\d+\s*/\s*\d+\b`)
	reOfCounter   = regexp.MustCompile(`(?i)\b(\d+)\s*(?:of|von)\s*\d+\b`)
	reMarked      = regexp.MustCompile(`(?i)(?:\b(?:einzelband|sammelband|band|bd|volumes?|vols?|v|tome|issue|no|nr|heft|ausgabe|teil|buch|book|folge|part)[\s.]*#?[\s.]*|#\s*)(\d+)`)
	reEndsMarker  = regexp.MustCompile(`(?i)(?:\b(?:einzelband|sammelband|band|bd|volumes?|vols?|v|tome|issue|no|nr|heft|ausgabe|teil|buch|book|folge|part)[\s.]*#?|#)[\s.]*$`)
	reDigits      = regexp.MustCompile(`\d+`)
	reEdition     = regexp.MustCompile(`(?i)^[\s.-]*(?:auflage|aufl|edition)\b`)
	reSeparators  = regexp.MustCompile(`^[\s.\-–—:,#]*$`)
)

var volumeWords = map[string]bool{"einzelband": true, "sammelband": true, "band": true, "bd": true, "volume": true, "volumes": true,
	"vol": true, "v": true, "tome": true, "issue": true, "no": true, "nr": true, "heft": true, "ausgabe": true, "teil": true,
	"buch": true, "book": true, "folge": true, "part": true}

// removeName replaces the first run of the words name in t with nameMark, whatever the case, accents
// and separators in t are. A leading article may be missing.
func removeName(t string, name []string) (string, bool) {
	if len(name) == 0 {
		return t, false
	}
	var words []string
	var spans [][]int
	for _, sp := range reWord.FindAllStringIndex(t, -1) {
		for _, f := range fold(t[sp[0]:sp[1]]) {
			words = append(words, f)
			spans = append(spans, sp)
		}
	}
	for _, v := range titleVariants(name) {
		if i := findSeq(words, v); i >= 0 {
			return t[:spans[i][0]] + nameMark + t[spans[i+len(v)-1][1]:], true
		}
	}
	return t, false
}

// withoutNames is a release name without the extension, the wanted title and the series name (one
// occurrence each) and without the numbers that are never a volume. What digits are left may be one.
func withoutNames(title string, w Wanted) string {
	t := reExt.ReplaceAllString(strings.TrimSpace(title), "")
	t = strings.ReplaceAll(t, "_", " ")
	series := fold(w.Series)
	strip := func(name []string) (string, bool) {
		out, found := removeName(t, name)
		// The series is inside the title or next to it: once each.
		if !slices.Equal(name, series) {
			var s bool
			out, s = removeName(out, series)
			found = found || s
		}
		return clean(out), found
	}
	full := fold(wantedTitle(w.Title))
	out, found := strip(full)
	// A request title such as "Fate-stay night 21" carries the wanted number, which has to stay visible.
	// Not if it is the series name, or the release has that title and a number besides ("Area 51 03").
	if w.Volume == nil || slices.Equal(full, series) {
		return out
	}
	raw := wantedTitle(w.Title)
	m := reTitleNumber.FindStringSubmatchIndex(raw)
	if m == nil {
		return out
	}
	if n, err := strconv.ParseFloat(raw[m[2]:m[3]], 64); err != nil || n != *w.Volume {
		return out
	}
	if found && len(bareNumbers(out))+len(reMarked.FindAllString(out, -1)) > 0 {
		return out
	}
	out, _ = strip(fold(raw[:m[0]]))
	return out
}

// clean blanks the numbers that are never a volume.
func clean(t string) string {
	for _, re := range []*regexp.Regexp{reChapter, reDate, reFileSize, rePartCounter} {
		t = re.ReplaceAllString(t, " | ")
	}
	// "Band 3 von 12" keeps its 3, "1 of 5" goes completely.
	var b strings.Builder
	last := 0
	for _, m := range reOfCounter.FindAllStringSubmatchIndex(t, -1) {
		keep := m[0]
		if reEndsMarker.MatchString(t[:m[0]]) {
			keep = m[3]
		}
		b.WriteString(t[last:keep])
		b.WriteString(" | ")
		last = m[1]
	}
	b.WriteString(t[last:])
	return b.String()
}

// numberAt reads the number whose digits are t[start:end], with one decimal (".5") that may follow, and tells
// where it ends. It fails if the digits are part of a longer word ("2nd") or a year.
func numberAt(t string, start, end int) (float64, int, bool) {
	wordRune := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	if rest := t[end:]; len(rest) > 1 && rest[0] == '.' && rest[1] >= '0' && rest[1] <= '9' {
		if r, _ := utf8.DecodeRuneInString(rest[2:]); !wordRune(r) {
			end += 2
		}
	}
	if r, _ := utf8.DecodeRuneInString(t[end:]); wordRune(r) {
		return 0, 0, false
	}
	n, err := strconv.ParseFloat(t[start:end], 64)
	digits, _, _ := strings.Cut(t[start:end], ".")
	if err != nil || len(digits) > 4 || (n >= 1900 && n < 2100) {
		return 0, 0, false
	}
	return n, end, true
}

// bareNumber is a number without a volume marker.
type bareNumber struct {
	n         float64
	afterName bool // directly after the title or series name
	bracketed bool
	alone     bool // the only content of its brackets
}

// bareNumbers lists the numbers of a release name (see withoutNames) that could be a volume by
// their position alone.
func bareNumbers(t string) []bareNumber {
	var out []bareNumber
	done := 0
	for _, m := range reDigits.FindAllStringIndex(t, -1) {
		if m[0] < done {
			continue // the decimal of the number before
		}
		if r, _ := utf8.DecodeLastRuneInString(t[:m[0]]); unicode.IsLetter(r) {
			continue
		}
		n, end, ok := numberAt(t, m[0], m[1])
		if !ok || reEdition.MatchString(t[end:]) {
			continue
		}
		done = end
		b := bareNumber{n: n}
		before := t[:m[0]]
		if i := strings.LastIndex(before, nameMark); i >= 0 {
			b.afterName = reSeparators.MatchString(before[i+len(nameMark):])
		}
		if open := strings.LastIndexAny(before, "([{"); open > strings.LastIndexAny(before, ")]}") {
			b.bracketed = true
			after := strings.TrimSpace(t[end:])
			b.alone = strings.TrimSpace(before[open+1:]) == "" && after != "" && strings.ContainsRune(")]}", rune(after[0]))
		}
		out = append(out, b)
	}
	return out
}

// detectSeriesVolumes reads the volume or issue numbers of a manga or comic release name for a request
// with a volume. Marked numbers and ranges win; without them a number directly after the title or
// series name, else the numbers outside brackets, else a number alone in brackets.
func detectSeriesVolumes(title string, w Wanted) volumes {
	t := withoutNames(title, w)
	v := volumes{complete: reCmpl.MatchString(t), ranges: findRanges(t)}
	if len(v.ranges) > 0 {
		return v
	}
	for _, m := range reMarked.FindAllStringSubmatchIndex(t, -1) {
		if n, _, ok := numberAt(t, m[2], m[3]); ok {
			v.singles = append(v.singles, n)
		}
	}
	if len(v.singles) > 0 {
		return v
	}
	var outside, alone []float64
	for _, b := range bareNumbers(t) {
		switch {
		case b.afterName && !b.bracketed:
			v.singles = []float64{b.n}
			return v
		case !b.bracketed && !slices.Contains(outside, b.n):
			outside = append(outside, b.n)
		case b.alone && !slices.Contains(alone, b.n):
			alone = append(alone, b.n)
		}
	}
	if len(outside) == 0 {
		outside = alone
	}
	// Several numbers, the wanted one among them: which one is the volume is anyone's guess.
	if len(outside) > 1 && w.Volume != nil && slices.Contains(outside, *w.Volume) {
		v.ambiguous = true
		return v
	}
	v.singles = outside
	return v
}

// hasOwnTitle tells whether a volume request has a title of its own, not the series name or a
// placeholder such as "Band 21", and the release spells it out completely.
func hasOwnTitle(w Wanted, release string) bool {
	series, title := fold(w.Series), fold(wantedTitle(w.Title))
	if len(series) == 0 {
		return false
	}
	rest := slices.Clone(title)
	if i := findSeq(rest, series); i >= 0 {
		rest = slices.Delete(rest, i, i+len(series))
	}
	own := slices.ContainsFunc(rest, func(x string) bool { return !volumeWords[x] && !noiseWord(x) })
	return own && findSeq(fold(release), title) >= 0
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
		vs = detectBookVolumes(r.Title, w, m.titleNums)
		exact = vs.containsExact(*w.Volume) && len(vs.ranges) == 0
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
		switch {
		case exact:
			sc.add("volume", wVolExact)
		case vs.containsExact(*w.Volume):
			sc.Pack = true
			sc.add("volume (pack)", wVolInPack)
		case vs.complete && len(vs.ranges) == 0 && len(vs.singles) == 0:
			sc.Pack = true
			sc.add("volume (pack)", wVolInPack)
			notAuto("no volume number") // nobody knows whether it reaches that volume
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

// bigEbook tells whether a release of an ebook format is too large for one book. So is one that names no
// format at all, unless it is a pack of several volumes.
func bigEbook(format string, size int64, title string, pack bool) bool {
	switch format {
	case "":
		if pack {
			return false
		}
	case "epub", "azw3", "mobi":
	default:
		return false
	}
	return size > maxEbookSize && !reCollection.MatchString(title) && !collectedName(title)
}
