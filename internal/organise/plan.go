package organise

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Kinds of an Item.
const (
	KindRename   = "rename"
	KindConvert  = "convert"
	KindConflict = "conflict"
)

// Reasons a book is skipped (Item.ConflictReason).
const (
	ReasonDuplicate = "duplicate_target" // another book wants, or already has, that name
	ReasonExists    = "target_exists"    // something else is at the target
	ReasonNoName    = "no_name"          // the template gives the book no file name
	ReasonOutside   = "outside_library"  // the file is not inside a folder of the library
	ReasonBusy      = "busy"             // a conversion of the book is queued or running
)

// Item is one book the plan changes or skips. Paths are relative to the library folder the book is in.
type Item struct {
	BookID         int64  `json:"book_id"`
	From           string `json:"from"`
	To             string `json:"to"`
	FromFormat     string `json:"from_format"`
	ToFormat       string `json:"to_format"`
	Kind           string `json:"kind"`
	ConflictReason string `json:"conflict_reason,omitempty"`

	root   string // library folder of the book (absolute)
	oldExt string
	// dropSeries: the book's series is named like its author; the move detaches the book from it.
	dropSeries bool
	auto       bool   // moved by Settle, not by a person
	renameTo   string // target relative path with the old extension (what the rename step moves to)
}

// Counts of a plan.
type Counts struct {
	Rename    int `json:"rename"`
	Convert   int `json:"convert"`
	Conflict  int `json:"conflict"`
	Unchanged int `json:"unchanged"`
}

// dirMove says that every book below the folder From (relative to Root) ends up below To at the same
// depth, so the files that are not books, such as series.nfo and cover.jpg, should follow.
type dirMove struct {
	Root     string
	From, To string
}

// Plan is what organising a library would do. It lists the books that change or are skipped; books
// that are fine are only counted.
type Plan struct {
	LibraryID int64
	Counts    Counts
	Items     []Item // by current path (natural order), without the unchanged ones
	token     string
	made      time.Time
	dirMoves  []dirMove
	lib       libInfo
}

// Filter returns the items of one kind ("" or "all": every item).
func (p *Plan) Filter(kind string) []Item {
	if kind == "" || kind == "all" {
		return p.Items
	}
	var out []Item
	for _, it := range p.Items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

type libInfo struct {
	ID          int64
	Name        string
	Kind        library.Kind
	Mode        string
	Target      string
	ConvertPDF  bool
	With        string
	Without     string
	AuthorOrder string
	KeepDays    int
	Roots       []string
}

// Errors of the service; the HTTP layer maps them to status codes.
var (
	ErrNotFound = errors.New("library not found")
	ErrReadOnly = errors.New("the library is read-only; its files are never moved or converted")
	ErrRunning  = errors.New("organising this library is already running")
)

func (s *Service) loadLibrary(ctx context.Context, id int64) (libInfo, error) {
	var l libInfo
	var kind string
	var target, with, without sql.NullString
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, name, kind, mode, target_format, convert_pdf, naming_template, naming_template_noseries, naming_author, originals_keep_days
		FROM libraries WHERE id = ?`, id).
		Scan(&l.ID, &l.Name, &kind, &l.Mode, &target, &l.ConvertPDF, &with, &without, &l.AuthorOrder, &l.KeepDays)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if err != nil {
		return l, err
	}
	l.Kind, l.Target, l.With, l.Without = library.Kind(kind), target.String, with.String, without.String
	paths, err := library.Roots(ctx, s.DB, id)
	if err != nil {
		return l, err
	}
	for _, p := range paths {
		if abs, err := filepath.Abs(p); err == nil {
			l.Roots = append(l.Roots, abs)
		}
	}
	if len(l.Roots) == 0 {
		var p string
		if err := s.DB.QueryRowContext(ctx, `SELECT root_path FROM libraries WHERE id = ?`, id).Scan(&p); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				l.Roots = []string{abs}
			}
		}
	}
	return l, nil
}

// bookRec is a book with what the templates need.
type bookRec struct {
	id            int64
	path          string
	title         string
	number        *float64
	year          int
	publisher     string
	language      string
	isbn          string
	series        string
	hasSeries     bool
	serYear       int
	siblings      int // books in the series
	status        string
	total         int
	author        string
	authSort      string
	allAuthors    []string // every creator of the book
	droppedSeries bool     // dropAuthorSeries removed the series
}

// dropAuthorSeries treats a book whose series is named like one of its authors as having no series, and
// so no number. Earlier scans made such series of "Author/Author/Title" and "_oneshots/Author/Title".
func (b *bookRec) dropAuthorSeries() {
	if !b.hasSeries || b.series == "" {
		return
	}
	names := append([]string{b.author}, b.allAuthors...)
	if library.IsAnyAuthorName(b.series, names) {
		b.hasSeries, b.series, b.serYear, b.siblings, b.status, b.total = false, "", 0, 0, "", 0
		b.number = nil
		b.droppedSeries = true
	}
}

func (b bookRec) volume() library.Volume {
	return library.Volume{
		Title: b.title, Author: b.author, AuthorSort: b.authSort, Series: b.series, Number: b.number, Year: b.year,
		SeriesYear: b.serYear, SeriesBooks: b.siblings,
		SeriesStatus: b.status, SeriesTotal: b.total, FileStem: library.Stem(path.Base(filepath.ToSlash(b.path))), Publisher: b.publisher, Language: b.language, ISBN: b.isbn,
	}
}

// recSelect lists the books of a library with their series and first author. It is one query, so a
// library of any size is read in a single streaming pass.
const recSelect = `
	SELECT b.id, b.path, b.title, b.number, COALESCE(b.year, 0),
	       COALESCE(b.publisher, s.publisher, ''), COALESCE(b.language, s.language, ''), COALESCE(b.isbn, ''),
	       s.id IS NOT NULL, COALESCE(s.title, ''), COALESCE(s.year, 0), COALESCE(s.status, ''), COALESCE(s.total_volumes, 0),
	       CASE WHEN s.id IS NULL THEN 0 ELSE (SELECT COUNT(*) FROM books b2 WHERE b2.series_id = s.id) END,
	       COALESCE((SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE ba.book_id = b.id
	                 ORDER BY CASE lower(ba.role) WHEN 'author' THEN 0 WHEN 'aut' THEN 0 WHEN 'writer' THEN 1 ELSE 2 END, ba.rowid LIMIT 1), sa.name, ''),
	       COALESCE((SELECT a.sort_name FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE ba.book_id = b.id
	                 ORDER BY CASE lower(ba.role) WHEN 'author' THEN 0 WHEN 'aut' THEN 0 WHEN 'writer' THEN 1 ELSE 2 END, ba.rowid LIMIT 1), sa.sort_name, ''),
	       COALESCE((SELECT group_concat(a.name, char(31)) FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE ba.book_id = b.id), '')
	FROM books b
	LEFT JOIN series s ON s.id = b.series_id
	LEFT JOIN authors sa ON sa.id = s.author_id`

func scanRec(row interface{ Scan(...any) error }) (bookRec, error) {
	var b bookRec
	var num sql.NullFloat64
	var all string
	err := row.Scan(&b.id, &b.path, &b.title, &num, &b.year, &b.publisher, &b.language, &b.isbn,
		&b.hasSeries, &b.series, &b.serYear, &b.status, &b.total, &b.siblings, &b.author, &b.authSort, &all)
	if all != "" {
		b.allAuthors = strings.Split(all, "\x1f")
	}
	if num.Valid {
		n := num.Float64
		b.number = &n
	}
	b.dropAuthorSeries()
	return b, err
}

// fileExt is the extension of a library file, with ".kepub.epub" as one.
func fileExt(p string) string {
	if strings.HasSuffix(strings.ToLower(p), ".kepub.epub") {
		return p[len(p)-len(".kepub.epub"):]
	}
	return filepath.Ext(p)
}

// token summarises what a plan depends on, so a cached plan can be told from a stale one.
// Volume numbers are REAL (10.5); they are scaled to integers so the sum scans into an int64.
func (s *Service) token(ctx context.Context, l libInfo) (string, error) {
	var bn, bl int64
	var bmax string
	if err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(MAX(updated_at), ''), COALESCE(SUM(LENGTH(path) + LENGTH(title) + COALESCE(year, 0) + CAST(ROUND(COALESCE(number, 0) * 1000) AS INTEGER)), 0)
		FROM books WHERE library_id = ?`, l.ID).Scan(&bn, &bmax, &bl); err != nil {
		return "", err
	}
	var sn, sl int64
	if err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(title) + COALESCE(year, 0)), 0) FROM series WHERE library_id = ?`, l.ID).Scan(&sn, &sl); err != nil {
		return "", err
	}
	var cn, cmax int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(id), 0) FROM conversions WHERE library_id = ? AND status IN ('queued', 'running')`, l.ID).Scan(&cn, &cmax); err != nil {
		return "", err
	}
	return fmt.Sprint(bn, "|", bmax, "|", bl, "|", sn, "|", sl, "|", cn, "|", cmax, "|", l.Kind, "|", l.Mode, "|", l.Target, "|", l.ConvertPDF, "|", l.With, "|", l.Without, "|", l.AuthorOrder, "|", strings.Join(l.Roots, ":")), nil
}

const planTTL = 2 * time.Minute

// Plan returns the plan of a library. It is computed once and cached for a short time; a change of the
// books, of the series or of the library's settings makes the next call compute it again.
func (s *Service) Plan(ctx context.Context, libID int64) (*Plan, error) {
	l, err := s.loadLibrary(ctx, libID)
	if err != nil {
		return nil, err
	}
	if l.Mode != "managed" {
		return nil, ErrReadOnly
	}
	tok, err := s.token(ctx, l)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if c := s.plans[libID]; c != nil && c.token == tok && s.now().Sub(c.made) < planTTL {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	p, err := s.compute(ctx, l, nil)
	if err != nil {
		return nil, err
	}
	p.token = tok
	s.mu.Lock()
	if s.plans == nil {
		s.plans = map[int64]*Plan{}
	}
	s.plans[libID] = p
	s.mu.Unlock()
	return p, nil
}

type agg struct {
	to    string
	mixed bool
}

// compute builds the plan in one pass over the books. Only the targets of books that change are
// looked at on disk. With a filter (Settle), books that are not movable stay where they are.
func (s *Service) compute(ctx context.Context, l libInfo, f *settleFilter) (*Plan, error) {
	namer, err := library.NewNamer(l.Kind, l.With, l.Without, l.AuthorOrder)
	if err != nil {
		return nil, err
	}
	busy := map[int64]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT book_id FROM conversions WHERE library_id = ? AND status IN ('queued', 'running') AND book_id IS NOT NULL`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		busy[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	p := &Plan{LibraryID: l.ID, made: s.now(), lib: l}
	owner := map[string]int64{}  // absolute path (lower case) -> book that is there now
	wanted := map[string]int{}   // absolute target (lower case) -> index into p.Items, or -1 if a book stays there
	dirs := map[string]*agg{}    // root + folder -> where its books go
	stat := make([]int, 0, 1024) // items whose target needs a look at the disk

	brows, err := s.DB.QueryContext(ctx, recSelect+` WHERE b.library_id = ? ORDER BY b.id`, l.ID)
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	for brows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b, err := scanRec(brows)
		if err != nil {
			return nil, err
		}
		owner[strings.ToLower(b.path)] = b.id
		root, rel := splitRoot(l.Roots, b.path)
		if f != nil && !f.movable[b.id] {
			if root != "" { // it owns its path, and its folder does not move as a whole
				key := strings.ToLower(b.path)
				if prev, ok := wanted[key]; ok && prev >= 0 {
					markConflict(p, prev, ReasonExists)
				}
				wanted[key] = -1
				addDir(dirs, root, rel, rel)
			}
			continue
		}
		srcFmt := convert.FormatOf(b.path)
		it := Item{BookID: b.id, From: rel, To: rel, FromFormat: srcFmt, ToFormat: srcFmt, root: root, oldExt: fileExt(b.path), dropSeries: b.droppedSeries}
		if root == "" {
			it.Kind, it.ConflictReason = KindConflict, ReasonOutside
			p.Items = append(p.Items, it)
			continue
		}
		ext := it.oldExt
		needs := l.Mode == "managed" && convert.Needs(l.Kind, l.Target, srcFmt, l.ConvertPDF)
		if needs {
			ext = convert.OutputExt(l.Target)
			it.ToFormat = l.Target
		}
		pl := namer.Place(b.volume())
		if pl.Name == "" {
			it.Kind, it.ConflictReason = KindConflict, ReasonNoName
			p.Items = append(p.Items, it)
			addDir(dirs, root, rel, rel)
			continue
		}
		if f != nil && f.stay[b.id] {
			if pl.Dir = path.Dir(rel); pl.Dir == "." {
				pl.Dir = ""
			}
		}
		it.To = pl.Path(ext)
		it.renameTo = pl.Path(it.oldExt)
		changed := it.To != it.From
		switch {
		case needs:
			it.Kind = KindConvert
		case changed:
			it.Kind = KindRename
		}
		key := strings.ToLower(filepath.Join(root, filepath.FromSlash(it.To)))
		if !changed && !needs { // fine as it is
			p.Counts.Unchanged++
			if prev, ok := wanted[key]; ok && prev >= 0 {
				markConflict(p, prev, ReasonDuplicate)
			}
			wanted[key] = -1
			addDir(dirs, root, rel, rel)
			continue
		}
		if busy[b.id] {
			it.Kind, it.ConflictReason = KindConflict, ReasonBusy
			p.Items = append(p.Items, it)
			continue
		}
		idx := len(p.Items)
		if prev, ok := wanted[key]; ok {
			it.Kind, it.ConflictReason = KindConflict, ReasonDuplicate
			if prev >= 0 {
				markConflict(p, prev, ReasonDuplicate)
			}
		} else {
			wanted[key] = idx
		}
		if it.Kind != KindConflict {
			stat = append(stat, idx)
		}
		p.Items = append(p.Items, it)
	}
	if err := brows.Err(); err != nil {
		return nil, err
	}

	// Targets that exist: another book is there, or some other file. Only the targets of changing books
	// are looked at, and only if no book is known to be there.
	for _, idx := range stat {
		it := &p.Items[idx]
		if it.Kind == KindConflict {
			continue
		}
		abs := filepath.Join(it.root, filepath.FromSlash(it.To))
		if id, ok := owner[strings.ToLower(abs)]; ok {
			if id != it.BookID {
				markConflict(p, idx, ReasonExists)
			}
			continue
		}
		if _, err := os.Lstat(abs); err == nil {
			markConflict(p, idx, ReasonExists)
		}
	}
	// Where the books of each folder go. A skipped book stays where it is, so its folder does not move
	// as a whole.
	for i := range p.Items {
		it := &p.Items[i]
		if it.root == "" {
			continue
		}
		if it.Kind == KindConflict {
			addDir(dirs, it.root, it.From, it.From)
		} else {
			addDir(dirs, it.root, it.From, it.To)
		}
	}
	for i := range p.Items {
		switch p.Items[i].Kind {
		case KindRename:
			p.Counts.Rename++
		case KindConvert:
			p.Counts.Convert++
		case KindConflict:
			p.Counts.Conflict++
		}
	}
	// Shown to the user: alphabetical by current path, not in the order of the book ids.
	sort.SliceStable(p.Items, func(i, j int) bool { return naturalLess(p.Items[i].From, p.Items[j].From) })
	for k, a := range dirs {
		if a.mixed || a.to == "" {
			continue
		}
		root, from, _ := strings.Cut(k, "\x00")
		if from != a.to {
			p.dirMoves = append(p.dirMoves, dirMove{Root: root, From: from, To: a.to})
		}
	}
	return p, nil
}

func markConflict(p *Plan, idx int, reason string) {
	it := &p.Items[idx]
	if it.Kind == KindConflict {
		return
	}
	it.Kind, it.ConflictReason = KindConflict, reason
}

// splitRoot finds the folder of the library a file is in and returns it with the slash-separated path
// relative to it. root is "" if the file is in none.
func splitRoot(roots []string, abs string) (root, rel string) {
	for _, r := range roots {
		if rel, err := filepath.Rel(r, abs); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return r, filepath.ToSlash(rel)
		}
	}
	return "", abs
}

// addDir records where the books below each folder of from go (folder prefixes of to at the same depth).
func addDir(dirs map[string]*agg, root, from, to string) {
	fd := strings.Split(path.Dir(from), "/")
	if path.Dir(from) == "." {
		return
	}
	var td []string
	if path.Dir(to) != "." {
		td = strings.Split(path.Dir(to), "/")
	}
	for k := 1; k <= len(fd); k++ {
		key := root + "\x00" + strings.Join(fd[:k], "/")
		target := ""
		if len(td) >= k {
			target = strings.Join(td[:k], "/")
		}
		a := dirs[key]
		switch {
		case a == nil:
			dirs[key] = &agg{to: target, mixed: target == ""}
		case a.to != target:
			a.mixed = true
		}
	}
}

// naturalLess compares case-insensitively, with runs of digits by their value ("- 9 -" before "- 10 -").
func naturalLess(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if unicode.IsDigit(ra[i]) && unicode.IsDigit(rb[j]) {
			si, sj := i, j
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ra[i] != rb[j] {
			return ra[i] < rb[j]
		}
		i++
		j++
	}
	return len(ra)-i < len(rb)-j
}
