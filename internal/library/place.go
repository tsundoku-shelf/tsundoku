package library

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/Jeansy91/tsundoku/internal/media"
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
		title := clean(v.Title)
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

// SafeName makes s usable as one file or folder name on any file system: no separators or reserved
// characters, no leading or trailing dots and blanks, at most 120 characters.
func SafeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune(' ')
		case unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if r := []rune(out); len(r) > 120 {
		out = strings.TrimSpace(string(r[:120]))
	}
	return strings.Trim(out, ". ")
}

func nameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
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
