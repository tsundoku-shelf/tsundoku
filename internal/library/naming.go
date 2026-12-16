package library

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Kind is the type of a library.
type Kind string

const (
	KindBook  Kind = "book"
	KindManga Kind = "manga"
	KindComic Kind = "comic"
)

// pathInfo is what the folder layout and file name say about a file.
//
//	Books:  {Author}/{Series}/{Number} - {Title}.epub   or   {Author}/{Title} ({Year}).epub
//	Manga:  {Series}/{Series} v01.cbz
//	Comics: {Publisher}/{Series} ({Start year})/{Series} #001 ({Year}).cbz
//
// Deviating layouts are handled gracefully: the deepest folder is the series, files in the library
// root get their series from the file name or the embedded metadata.
type pathInfo struct {
	Author     string // books: the first folder
	AuthorDir  string // relative folder of the author, for author.nfo
	Publisher  string // comics: the first of two or more folders
	Series     string // series title derived from the folder (or file name)
	SeriesYear int    // "(2016)" in a comic series folder
	SeriesDir  string // relative series folder; "" if the series does not come from a folder
	Title      string
	Number     *float64
	// NumberExplicit: the number is unambiguous in the file name ("Series - 042 - Title", "v03",
	// "Band 105"), so it wins over a conflicting embedded number.
	NumberExplicit bool
	Year           int
}

var (
	reTrailingYear = regexp.MustCompile(`\s*\((\d{4})\)\s*$`)
	reBrackets     = regexp.MustCompile(`\s*(\[[^\]]*\]|\{[^}]*\})`)
	reParens       = regexp.MustCompile(`\s*\([^)]*\)`)
	reBookNumber   = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*[-–._]\s*(.+)$`)
	reVolume       = regexp.MustCompile(`(?i)(?:^|[\s_.-])(?:v|vol\.?|volume|band|bd\.?|tome)\s*\.?\s*(\d+(?:\.\d+)?)(?:\b|$)`)
	reIssue        = regexp.MustCompile(`#\s*(\d+(?:\.\d+)?)`)
	// A number enclosed by dashes, followed by a title: "One Piece - 009 - Title". The first one wins.
	reDashNumTitle = regexp.MustCompile(`\s[-–]\s*#?(\d{1,4}(?:\.\d+)?)\s*[-–]\s*(\S.*)$`)
	// Directly after the series name: separator, "#"?, number, then a title or the end.
	reAfterSeries = regexp.MustCompile(`^[\s_.-]*#?(\d{1,4}(?:\.\d+)?)(?:\s*[-–:]\s*(\S.*)|\s*)$`)
	// "Akira 02 - Kay", "Akira #3 - Kay": the head before the first title separator ends in a number.
	reHeadNum     = regexp.MustCompile(`^(.*\S)[\s_.-]+#?(\d{1,4}(?:\.\d+)?)$`)
	reTitleSep    = regexp.MustCompile(`\s[-–:]\s*\S`)
	reTrailingNum = regexp.MustCompile(`(?:^|[\s_.-])(\d+(?:\.\d+)?)\s*$`)
)

// parsePath derives author, series, title and number from a path relative to the library root
// (slash-separated).
func parsePath(kind Kind, rel string) pathInfo {
	dir, file := path.Split(rel)
	dir = strings.Trim(dir, "/")
	var dirs []string
	if dir != "" {
		dirs = strings.Split(dir, "/")
	}
	stem := Stem(file)
	var pi pathInfo

	switch kind {
	case KindBook:
		// A grouping folder ("_oneshots", "_misc") above the author folder is not an author.
		if len(dirs) >= 2 && isGroupingDir(dirs[0]) {
			dirs = dirs[1:]
			dir = strings.Join(dirs, "/")
		}
		if len(dirs) >= 1 {
			pi.Author = dirs[0]
			pi.AuthorDir = dirs[0]
		}
		if len(dirs) >= 2 {
			pi.SeriesDir = dir
			pi.Series, _ = splitYear(dirs[len(dirs)-1])
		}
		title := stem
		if m := reBookNumber.FindStringSubmatch(title); m != nil && pi.SeriesDir != "" {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil {
				pi.Number = &n
				title = m[2]
			}
		}
		pi.Title, pi.Year = splitYear(title)

	case KindManga, KindComic:
		if len(dirs) >= 1 {
			pi.SeriesDir = dir
			pi.Series, pi.SeriesYear = splitYear(dirs[len(dirs)-1])
		}
		if kind == KindComic && len(dirs) >= 2 {
			pi.Publisher = dirs[0]
		}
		clean := reBrackets.ReplaceAllString(stem, "")
		_, pi.Year = splitYear(clean)
		noParens := strings.TrimSpace(reParens.ReplaceAllString(clean, ""))

		var loc []int
		if kind == KindComic {
			loc = reIssue.FindStringSubmatchIndex(noParens)
		}
		fileTitle := ""
		trailFrom := 0 // the bare trailing number is only looked for from here on
		if loc == nil {
			loc, fileTitle, pi.NumberExplicit, trailFrom = findSeriesNumTitle(noParens, pi.Series)
		}
		if loc == nil {
			if loc = reVolume.FindStringSubmatchIndex(noParens); loc != nil {
				pi.NumberExplicit = true
			}
		}
		if loc == nil {
			if m := reTrailingNum.FindStringSubmatchIndex(noParens[trailFrom:]); m != nil {
				loc = []int{m[0] + trailFrom, m[1] + trailFrom, m[2] + trailFrom, m[3] + trailFrom}
			}
		}
		if loc != nil {
			if n, err := strconv.ParseFloat(noParens[loc[2]:loc[3]], 64); err == nil {
				pi.Number = &n
			}
			if pi.Series == "" {
				// File directly in the library root: the series is what precedes the number.
				pi.Series = strings.TrimRight(strings.TrimSpace(noParens[:loc[0]]), " -_.,")
			}
		}
		if pi.Series == "" {
			pi.Series = noParens
		}
		pi.Title = strings.TrimSpace(clean)
		if fileTitle != "" {
			pi.Title = fileTitle
		}
	}
	return pi
}

// isGroupingDir reports whether a first-level folder only groups author folders: its name starts
// with an underscore ("_oneshots").
func isGroupingDir(name string) bool { return strings.HasPrefix(name, "_") }

// IsAuthorName reports whether name is the name of the author, ignoring case, punctuation and the
// order of the names: "tolkien, j.r.r." is "J. R. R. Tolkien".
func IsAuthorName(name, author string) bool {
	k := nameKey(name)
	if k == "" || nameKey(author) == "" {
		return false
	}
	return k == nameKey(author) || k == nameKey(naturalName(author)) || k == nameKey(sortName(author))
}

// IsAnyAuthorName reports whether name is the name of one of the authors.
func IsAnyAuthorName(name string, authors []string) bool {
	for _, a := range authors {
		if IsAuthorName(name, a) {
			return true
		}
	}
	return false
}

// reconcileAuthors corrects the reading of a book's folders with the embedded authors. A series folder
// named like an author of the book is no series: it is the author folder ("_oneshots/Angie Thomas/Title"
// or a "Rick Riordan/Rick Riordan/Title" left by an earlier organise). The book then has no series and
// no volume number from its path.
func (pi *pathInfo) reconcileAuthors(kind Kind, people []media.Person) {
	if kind != KindBook || pi.SeriesDir == "" || pi.Series == "" {
		return
	}
	names := make([]string, 0, len(people))
	for _, p := range people {
		names = append(names, p.Name)
	}
	if !IsAnyAuthorName(pi.Series, names) {
		return
	}
	if !IsAnyAuthorName(pi.Author, names) {
		pi.Author = pi.Series
		pi.AuthorDir = ""
	}
	pi.Series, pi.SeriesDir, pi.SeriesYear = "", "", 0
	pi.Number, pi.NumberExplicit = nil, false
}

// findSeriesNumTitle looks for the number in a name like "Series - 009 - Title". loc is
// {series end, number end, number start, number end}-style as used by parsePath (loc[0] = where the
// series ends, loc[2:4] = the number). explicit is set when the number is unambiguous. trailFrom is
// the offset from which the caller may look for a bare trailing number: after a recognised series
// name, so that the digits of "Kaiju No. 8" are not mistaken for a volume number.
func findSeriesNumTitle(name, series string) (loc []int, title string, explicit bool, trailFrom int) {
	if series != "" {
		if pos, ok := seriesPrefixLen(name, series); ok {
			rest := name[pos:]
			if m := reAfterSeries.FindStringSubmatchIndex(rest); m != nil {
				loc = []int{pos, pos + m[3], pos + m[2], pos + m[3]}
				if m[4] >= 0 {
					title = strings.TrimSpace(rest[m[4]:m[5]])
					explicit = true
				}
				return loc, title, explicit, 0
			}
			return nil, "", false, pos
		}
	}
	if m := reDashNumTitle.FindStringSubmatchIndex(name); m != nil {
		return []int{m[0], m[3], m[2], m[3]}, strings.TrimSpace(name[m[4]:m[5]]), true, 0
	}
	if sep := reTitleSep.FindStringIndex(name); sep != nil {
		if m := reHeadNum.FindStringSubmatchIndex(name[:sep[0]]); m != nil {
			return []int{m[3], m[5], m[4], m[5]}, strings.TrimSpace(name[sep[0]:][reTitleSepEnd(name[sep[0]:]):]), true, 0
		}
	}
	return nil, "", false, 0
}

// reTitleSepEnd returns the offset where the title starts in a string that begins with a separator.
func reTitleSepEnd(s string) int {
	i := strings.IndexFunc(s, func(r rune) bool { return r == '-' || r == '–' || r == ':' })
	if i < 0 {
		return 0
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	j := i + size
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	return j
}

// seriesPrefixLen reports whether name starts with the series name, comparing only letters and
// digits (case-insensitive, so spaces, ".", "_" and other punctuation do not matter), and returns the
// byte length of that prefix in name.
func seriesPrefixLen(name, series string) (int, bool) {
	var want []rune
	for _, r := range series {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			want = append(want, unicode.ToLower(r))
		}
	}
	if len(want) == 0 {
		return 0, false
	}
	j, pos := 0, 0
	for i, r := range name {
		if j == len(want) {
			break
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if unicode.ToLower(r) != want[j] {
			return 0, false
		}
		j++
		pos = i + utf8.RuneLen(r)
	}
	if j < len(want) {
		return 0, false
	}
	if next, _ := utf8.DecodeRuneInString(name[pos:]); pos < len(name) && (unicode.IsLetter(next) || unicode.IsDigit(next)) {
		return 0, false
	}
	return pos, true
}

// splitYear turns "Saga (2012)" into ("Saga", 2012).
func splitYear(s string) (string, int) {
	if m := reTrailingYear.FindStringSubmatchIndex(s); m != nil {
		y, _ := strconv.Atoi(s[m[2]:m[3]])
		if y >= 1800 && y <= 2200 {
			return strings.TrimSpace(s[:m[0]]), y
		}
	}
	return strings.TrimSpace(s), 0
}

// nameSuffixes are generational suffixes ("Jr."); they belong to the surname, not to the given names.
var nameSuffixes = map[string]bool{"jr": true, "sr": true, "ii": true, "iii": true, "iv": true}

func isNameSuffix(w string) bool {
	return nameSuffixes[strings.ToLower(strings.TrimRight(w, ".,"))]
}

// sortName turns "Terry Pratchett" into "Pratchett, Terry". Names that already contain a comma,
// or consist of one word, are returned unchanged. A trailing suffix stays with the surname:
// "Robert Downey Jr." becomes "Downey Jr., Robert".
func sortName(name string) string {
	name = strings.TrimSpace(name)
	if strings.Contains(name, ",") {
		return name
	}
	f := strings.Fields(name)
	if len(f) < 2 {
		return name
	}
	if i := capitalisedSurname(f); i >= 0 {
		rest := append(append([]string{}, f[:i]...), f[i+1:]...)
		return f[i] + ", " + strings.Join(rest, " ")
	}
	cut := len(f) - 1
	if cut >= 2 && isNameSuffix(f[cut]) {
		cut--
	}
	return strings.Join(f[cut:], " ") + ", " + strings.Join(f[:cut], " ")
}

var reRomanNumeral = regexp.MustCompile(`^[IVXLCDM]+$`)

// capitalisedSurname returns the index of the surname in a name written "SURNAME Given" ("FURUDATE
// Haruichi"), or -1. It needs exactly one fully uppercase word (two or more letters, only letters,
// hyphens and apostrophes; no Roman numeral or name suffix) and at least one other word with a
// lowercase letter, so "STAN LEE", "Henry VIII" and "J. R. R. Tolkien" are not affected.
func capitalisedSurname(f []string) int {
	idx, lower := -1, false
	for i, w := range f {
		letters, upper, other := 0, 0, false
		for _, r := range w {
			switch {
			case unicode.IsLetter(r):
				letters++
				if unicode.IsUpper(r) {
					upper++
				}
			case r == '-' || r == '\'' || r == '’':
			default:
				other = true
			}
		}
		if letters > upper {
			lower = true
		}
		if other || letters < 2 || upper != letters || reRomanNumeral.MatchString(w) || isNameSuffix(w) {
			continue
		}
		if idx >= 0 {
			return -1
		}
		idx = i
	}
	if !lower {
		return -1
	}
	return idx
}

// naturalName turns "Tolkien, J. R. R." into "J. R. R. Tolkien". Names without a comma, with more
// than one comma ("Last, First, Jr.") or with only a suffix after the comma ("King, Jr.") are
// returned unchanged.
func naturalName(name string) string {
	name = strings.TrimSpace(name)
	if strings.Count(name, ",") != 1 {
		return name
	}
	last, first, _ := strings.Cut(name, ",")
	last, first = strings.TrimSpace(last), strings.TrimSpace(first)
	if last == "" || first == "" || isNameSuffix(first) {
		return name
	}
	return first + " " + last
}

// Author name order of a library's file names.
const (
	AuthorNatural = "natural" // "J. R. R. Tolkien"
	AuthorSorted  = "sorted"  // "Tolkien, J. R. R."
)

// ValidAuthorOrder reports whether s is a known author order; "" counts as natural.
func ValidAuthorOrder(s string) bool { return s == "" || s == AuthorNatural || s == AuthorSorted }

// AuthorName writes an author for file names in the given order. sortedHint is the stored sort name
// of the author (authors.sort_name), used for the sorted form when present and when it looks like one
// ("Last, First", or a single word); else the sorted form is derived from author. Either input may be in either form.
func AuthorName(author, sortedHint, order string) string {
	author = strings.TrimSpace(author)
	if order == AuthorSorted {
		if h := strings.TrimSpace(sortedHint); h != "" && (strings.Contains(h, ",") || !strings.Contains(h, " ")) {
			return h
		}
		return sortName(author)
	}
	return naturalName(author)
}

// sortTitle drops leading articles so that "The Expanse" sorts under E.
func sortTitle(title string) string {
	lower := strings.ToLower(title)
	for _, a := range []string{"the ", "a ", "an ", "der ", "die ", "das ", "ein ", "eine "} {
		if strings.HasPrefix(lower, a) && len(title) > len(a) {
			return strings.TrimSpace(title[len(a):]) + ", " + strings.TrimSpace(title[:len(a)])
		}
	}
	return title
}

// SortName turns "Terry Pratchett" into "Pratchett, Terry"; see sortName.
func SortName(name string) string { return sortName(name) }

// SortTitle drops leading articles so that "The Expanse" sorts under E; see sortTitle.
func SortTitle(title string) string { return sortTitle(title) }

// Stem returns a file name without its extension. A Kobo EPUB ("Title.kepub.epub") loses both parts.
func Stem(name string) string {
	stem := strings.TrimSuffix(name, path.Ext(name))
	if strings.EqualFold(path.Ext(stem), ".kepub") {
		stem = strings.TrimSuffix(stem, path.Ext(stem))
	}
	return stem
}

// reTitleLead matches what may follow the series name at the start of a volume title: a separator,
// an optional volume marker and number, and the separator before the real title.
var reTitleLead = regexp.MustCompile(`(?i)^[\s_.,:;–—-]*(?:(?:vol\.?|volume|band|bd\.?|tome|v|#)\s*)?(\d{1,4}(?:\.\d+)?)?[\s_.,:;–—-]*`)

var reTitleSepLead = regexp.MustCompile(`^[\s_.,:;–—-]*`)

// CleanVolumeTitle removes the series name from the front of the title of a manga or comic volume:
// "One Piece 108: Piraten" (series "One Piece", number 108) becomes "Piraten", "Series - Title"
// becomes "Title". The rest is kept as it is. A title that is only the series name, or the series
// name and the volume number, becomes "". A number is only removed if it is the volume's own, and
// without a separator or number the title stays: "Naruto Shippuden" is not "Shippuden".
func CleanVolumeTitle(series, title string, number *float64) string {
	title = strings.TrimSpace(title)
	if strings.TrimSpace(series) == "" || title == "" {
		return title
	}
	pos, ok := seriesPrefixLen(title, series)
	if !ok {
		return title
	}
	rest := title[pos:]
	if strings.TrimSpace(rest) == "" {
		return ""
	}
	m := reTitleLead.FindStringSubmatchIndex(rest)
	lead := rest[:m[1]]
	hasNum := m[2] >= 0
	if hasNum {
		n, err := strconv.ParseFloat(rest[m[2]:m[3]], 64)
		if err != nil || number == nil || n != *number {
			// Not the volume's number: part of the title ("Spider-Man 2099"). Keep it, only drop a
			// plain separator in front of the series-less rest.
			hasNum = false
			lead = reTitleSepLead.FindString(rest)
			if !strings.ContainsAny(lead, ":,;–—-") {
				return title
			}
		}
	}
	if !hasNum && !strings.ContainsAny(lead, ":,;–—-") {
		return title
	}
	return strings.TrimSpace(rest[len(lead):])
}
