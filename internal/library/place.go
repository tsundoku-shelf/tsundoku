package library

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Volume is what the file name of a new file in a managed library is made of.
type Volume struct {
	Title  string   // title of the book; for manga and comics the series is used
	Author string   // books: first folder
	Series string   // series title; manga and comics: defaults to Title
	Number *float64 // volume or issue
	Year   int

	// Only used by naming templates (Place ignores them, except SeriesYear for comic folders).
	AuthorSort string // "Herbert, Frank"; derived from Author when empty
	SeriesYear int    // year the series started; Year when zero
	Publisher  string
	Language   string
	ISBN       string
	// What decides whether a single book is a one-shot (see oneShot); SeriesBooks 0 means unknown.
	SeriesBooks  int    // books in the series
	SeriesStatus string // "ongoing", "ended", "hiatus", "cancelled" or ""
	SeriesTotal  int    // volumes the series has in all, from metadata; 0 if unknown
	FileStem     string // the current file name without folder and extension
}

// oneShot reports whether the volume is the only one of a series that is not going on: it then has
// no volume number in its name. An ended or cancelled series with one book, or one whose metadata says
// it has one volume, is a one-shot; an ongoing one keeps its number. With no status known, a single
// book whose file name is just the series name is one.
func (v Volume) oneShot() bool {
	return IsOneShot(v.SeriesBooks, v.SeriesStatus, v.SeriesTotal, v.FileStem, v.Series)
}

// IsOneShot is the rule behind Volume.oneShot, exported so that the shelf shows exactly the series the
// naming treats as one-shots. books is the number of books in the series, status its status ("" if
// unknown), total the volumes its metadata says it has (0 if unknown) and fileStem the file name of the
// book without folder and extension.
func IsOneShot(books int, status string, total int, fileStem, series string) bool {
	if books != 1 {
		return false
	}
	switch status {
	case "ongoing", "hiatus":
		return false
	case "ended", "cancelled":
		return true
	}
	if total == 1 {
		return true
	}
	return total == 0 && nameKey(fileStem) != "" && nameKey(fileStem) == nameKey(series)
}

// seriesYear is the year of the series folder of a comic: its own, else the volume's. A negative
// SeriesYear says "none, and no fallback" (see Namer.Place).
func (v Volume) seriesYear() int {
	if v.SeriesYear > 0 {
		return v.SeriesYear
	}
	if v.SeriesYear < 0 {
		return 0
	}
	return v.Year
}

// Placement is where a new file goes, relative to the library root, in the naming scheme the
// scanner reads (see parsePath): slash-separated, without the extension.
type Placement struct {
	Dir  string // "" for the library root
	Name string // file name without extension
}

// Path returns Dir/Name.ext.
func (p Placement) Path(ext string) string {
	if p.Dir == "" {
		return p.Name + ext
	}
	return p.Dir + "/" + p.Name + ext
}

// Place names a file for a library kind.
//
//	Books:  {Author}/{Series}/{Number} - {Title}   or   {Author}/{Title} ({Year})
//	Manga:  {Series}/{Series} v01
//	Comics: {Series} ({Year})/{Series} #001 ({Year})
//
// A volume without a series gets no number in its name: books are named {Author}/{Title} ({Year}),
// manga {Title}/{Title} and comics {Title} ({Year})/{Title} ({Year}). Series is the series title; callers
// that name manga or comics of an unknown series pass the title as the series.
func Place(kind Kind, v Volume) Placement {
	clean := SafeName
	switch kind {
	case KindBook:
		title := TitleName(v.Title)
		var dirs []string
		if a := clean(v.Author); a != "" {
			dirs = append(dirs, a)
		}
		name := title
		if s := clean(v.Series); s != "" && len(dirs) > 0 {
			dirs = append(dirs, s)
			if v.Number != nil {
				name = FormatNumber(*v.Number, 2) + " - " + title
			}
		} else if v.Year > 0 {
			name = fmt.Sprintf("%s (%d)", title, v.Year)
		}
		return Placement{Dir: strings.Join(dirs, "/"), Name: name}
	case KindManga:
		s := clean(firstNonEmpty(v.Series, v.Title))
		name := s
		if v.Number != nil && strings.TrimSpace(v.Series) != "" { // no series, no number
			name += " v" + FormatNumber(*v.Number, 2)
		}
		return Placement{Dir: s, Name: name}
	default:
		s := clean(firstNonEmpty(v.Series, v.Title))
		dir, name := s, s
		if v.Number != nil && strings.TrimSpace(v.Series) != "" { // no series, no number
			name += " #" + FormatNumber(*v.Number, 3)
		}
		if y := v.seriesYear(); y > 0 {
			dir += fmt.Sprintf(" (%d)", y)
		}
		if v.Year > 0 {
			name += fmt.Sprintf(" (%d)", v.Year)
		}
		return Placement{Dir: dir, Name: name}
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// FormatNumber writes a volume number with at least width integer digits: 1 -> "01", 1.5 -> "01.5".
func FormatNumber(n float64, width int) string {
	s := strconv.FormatFloat(n, 'f', -1, 64)
	ip, frac, _ := strings.Cut(s, ".")
	for len(ip) < width {
		ip = "0" + ip
	}
	if frac != "" {
		return ip + "." + frac
	}
	return ip
}

// lookalikes maps the characters Windows does not allow in a file name to look-alike characters that it
// does. "/" gets blanks around it, as the slash is also what separates words ("AC/DC" -> "AC ∕ DC").
var lookalikes = map[rune]string{
	'*': "\uFE61", ':': "\uA789", '<': "\uFF1C", '>': "\uFF1E", '?': "\uFF1F",
	'|': "\u01C0", '"': "\u2033", '/': " \u2215 ", '\\': "\u29F5",
}

// SafeName makes s usable as one file or folder name on any file system, Windows included: characters
// Windows forbids become look-alikes ("/" -> " ∕ ", ":" -> "꞉", "?" -> "？"), control characters go,
// reserved device names (CON, NUL, COM1, ...) get a "_" appended, there are no leading or trailing dots
// and blanks, and at most 120 characters.
func SafeName(s string) string { return safeName(s, 120) }

// safeName is SafeName with a limit of max characters.
func safeName(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if f, ok := lookalikes[r]; ok {
			b.WriteString(f)
		} else if !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if r := []rune(out); len(r) > max {
		out = cutWords(r, max)
	}
	return avoidReserved(strings.Trim(trimDangling(out), ". "))
}

// cutWords shortens r to at most max characters, at a word boundary if there is one in the second half.
func cutWords(r []rune, max int) string {
	if len(r) <= max {
		return string(r)
	}
	cut := max
	if r[max] != ' ' {
		for i := max - 1; i > max/2; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
	}
	return strings.TrimSpace(string(r[:cut]))
}

// danglingTail is what a name must not end in: separators and punctuation that lead into more text
// (also as the look-alikes SafeName makes of ":", old fullwidth ones included).
const danglingTail = " .,;:_-–—，；：꞉、－"

const openBrackets, closeBrackets = "([{（［｛", ")]}）］｝"

// trimDangling removes what a cut leaves at the end of a name: trailing separators and punctuation
// and a bracket group that was never closed ("Title (Das Buch für,").
func trimDangling(s string) string {
	for {
		s = strings.TrimRight(s, danglingTail)
		var stack []int
		for i, r := range s {
			switch {
			case strings.ContainsRune(openBrackets, r):
				stack = append(stack, i)
			case strings.ContainsRune(closeBrackets, r) && len(stack) > 0:
				stack = stack[:len(stack)-1]
			}
		}
		if len(stack) == 0 {
			return s
		}
		s = s[:stack[0]]
	}
}

// maxTitleRunes is how long the title part of a name may be before its subtitle is dropped.
const maxTitleRunes = 80

// shortTitle drops the subtitle ("Title: Subtitle", "Title - Subtitle") of a title that is longer than
// maxTitleRunes. A title without a subtitle is left to SafeName's limit.
func shortTitle(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxTitleRunes {
		return s
	}
	cut := -1
	for _, sep := range []string{":", "꞉", "：", " - ", " – ", " — "} {
		i := strings.Index(s, sep)
		if sep == ":" && i >= 0 && !strings.HasPrefix(s[i+1:], " ") {
			i = -1 // "3:30" is no separator
		}
		if i > 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	if cut <= 0 {
		return s
	}
	head := strings.TrimSpace(s[:cut])
	if head == "" {
		return s
	}
	return cutWords([]rune(head), maxTitleRunes)
}

// TitleName is SafeName for the title of a book: a long subtitle is dropped first.
func TitleName(s string) string { return SafeName(shortTitle(s)) }

// avoidReserved appends "_" to the base of a Windows device name: "CON" -> "CON_", "nul.txt" -> "nul_.txt".
func avoidReserved(s string) string {
	base, ext := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		base, ext = s[:i], s[i:]
	}
	switch u := strings.ToUpper(strings.TrimRight(base, " ")); {
	case u == "CON", u == "PRN", u == "AUX", u == "NUL",
		len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '1' && u[3] <= '9':
		return strings.TrimRight(base, " ") + "_" + ext
	}
	return s
}

func nameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		// "ǀ" (U+01C0) is a letter, but only stands in for "|".
		if (unicode.IsLetter(r) && r != '\u01C0') || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FindExisting looks for a file of the same volume in the folder of a placement: the same number
// for numbered volumes, else the same title. It returns the path of the first one, or "".
// Any supported format counts.
func FindExisting(kind Kind, root string, p Placement, v Volume) string {
	dir := filepath.Join(root, filepath.FromSlash(p.Dir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || media.DetectFormat(e.Name()) == "" {
			continue
		}
		pi := parsePath(kind, path.Join(p.Dir, e.Name()))
		same := false
		switch {
		case v.Number != nil:
			same = pi.Number != nil && *pi.Number == *v.Number
		case kind == KindBook:
			same = pi.Number == nil && nameKey(pi.Title) == nameKey(v.Title)
		default:
			same = pi.Number == nil
		}
		if same {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// NumberOf returns the volume or issue number a file name says ("Berserk v03.cbz" -> 3), or nil.
func NumberOf(kind Kind, name string) *float64 {
	return parsePath(kind, path.Base(name)).Number
}
