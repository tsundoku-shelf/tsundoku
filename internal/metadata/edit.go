package metadata

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Kinds of metadata_field_sources rows.
const (
	KindProvider = "provider"
	KindNFO      = "nfo"
	KindManual   = "manual"
	// KindPick is a provider value the person chose by hand (compare sheet, field search). The row's
	// provider is that provider. Providers never overwrite it, like a manual value; the origin shown
	// is the provider.
	KindPick = "pick"
	// KindKeep records that the person declined a provider value and kept the current one, also for a
	// field that is empty: it stays empty. The row's provider is the previous owner of the value, or "".
	// Providers never overwrite it.
	KindKeep = "keep"
	// OriginFile is the origin shown for a value without a row: the scanner wrote it (embedded
	// metadata, folder or file name).
	OriginFile = "file"
)

// FieldReadingDirection is edited and locked like the other fields, but providers never deliver it.
const FieldReadingDirection Field = "reading_direction"

// OptFloat is an optional number that can be set to null: Set tells whether the key was present.
type OptFloat struct {
	Set   bool
	Value *float64
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *OptFloat) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// Patch is an edit of a series or book. Fields that are nil are not touched; fields whose value is
// the current one are not touched either, so a form can send everything. Empty values clear a field.
type Patch struct {
	Title            *string   `json:"title"`
	SortTitle        *string   `json:"sort_title"`
	OriginalTitle    *string   `json:"original_title"`
	AltTitles        *[]string `json:"alt_titles"`
	Summary          *string   `json:"summary"`
	Publisher        *string   `json:"publisher"`
	ReleaseDate      *string   `json:"release_date"` // books
	Year             *int      `json:"year"`
	Language         *string   `json:"language"`
	Status           *string   `json:"status"` // series
	TotalVolumes     *int      `json:"total_volumes"`
	AgeRating        *string   `json:"age_rating"`
	ReadingDirection *string   `json:"reading_direction"` // series
	Genres           *[]string `json:"genres"`
	Tags             *[]string `json:"tags"`
	Authors          *[]Person `json:"authors"`
	Number           OptFloat  `json:"number"` // books
	ISBN             *string   `json:"isbn"`   // books
	// Locked sets (true) or removes (false) the lock of fields; locked fields are never changed by providers.
	Locked map[string]bool `json:"locked"`
}

var (
	dateRe     = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)
	languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[a-zA-Z0-9]{2,8})?$`)
	roles      = []string{RoleAuthor, RoleWriter, RoleArtist, RolePenciller, RoleInker, RoleColorist, RoleLetterer,
		RoleCoverArtist, RoleEditor, RoleTranslator, RoleIllustrator, RoleNarrator}
	// roleAliases are spellings that files use for the roles above.
	roleAliases = map[string]string{"cover": RoleCoverArtist, "coverartist": RoleCoverArtist, "cover-artist": RoleCoverArtist,
		"cover artist": RoleCoverArtist, "penciler": RolePenciller, "aut": RoleAuthor, "cre": RoleAuthor, "trl": RoleTranslator,
		"ill": RoleIllustrator, "edt": RoleEditor, "nrt": RoleNarrator, "art": RoleArtist}
	// roleToken is any other role a file may carry: a MARC relator code such as pbl. It is kept as it is, so that
	// editing one person does not fail because of the role of another.
	roleToken  = regexp.MustCompile(`^[a-z]{3}$`)
	statuses   = []string{StatusOngoing, StatusEnded, StatusHiatus, StatusCancelled}
	directions = []string{"ltr", "rtl", "vertical"}
)

// NormalizeRole maps the spelling of a role in a file to the role it stands for.
func NormalizeRole(r string) string {
	r = strings.ToLower(strings.TrimSpace(r))
	if a, ok := roleAliases[r]; ok {
		return a
	}
	return r
}

// Roles returns the roles an author may have.
func Roles() []string { return slices.Clone(roles) }

func bad(field, format string, args ...any) error {
	return &InvalidError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// EditableFields lists the fields of series or books that can be edited and locked.
func EditableFields(t TargetType) []Field {
	if t == TargetSeries {
		return append(slices.Clone(SeriesFields), FieldReadingDirection)
	}
	return slices.Clone(BookFields)
}

// Validate checks the patch for a target type without writing anything, so a caller that applies several
// patches can reject all of them before the first is stored. The patch is trimmed and normalized as Edit does.
func (p *Patch) Validate(typ TargetType) error { return p.clean(typ) }

// Empty reports whether the patch changes nothing: no field is set and no lock is asked for.
func (p *Patch) Empty() bool {
	_, set := p.values()
	return len(set) == 0 && p.ReadingDirection == nil && len(p.Locked) == 0
}

// clean trims, validates and normalizes the patch for a target type; the result is what is stored.
func (p *Patch) clean(typ TargetType) error {
	series := typ == TargetSeries
	only := func(field string, present, ok bool) error {
		if present && !ok {
			if series {
				return bad(field, "%s does not apply to series", field)
			}
			return bad(field, "%s does not apply to books", field)
		}
		return nil
	}
	for _, c := range []struct {
		name    string
		present bool
		ok      bool
	}{
		{"sort_title", p.SortTitle != nil, series}, {"original_title", p.OriginalTitle != nil, series},
		{"alt_titles", p.AltTitles != nil, series}, {"status", p.Status != nil, series},
		{"total_volumes", p.TotalVolumes != nil, series}, {"reading_direction", p.ReadingDirection != nil, series},
		{"genres", p.Genres != nil, series}, {"tags", p.Tags != nil, series},
		{"release_date", p.ReleaseDate != nil, !series}, {"number", p.Number.Set, !series},
		{"isbn", p.ISBN != nil, !series},
	} {
		if err := only(c.name, c.present, c.ok); err != nil {
			return err
		}
	}
	text := func(name string, v *string, max int) error {
		if v == nil {
			return nil
		}
		*v = strings.TrimSpace(strings.ReplaceAll(*v, "\r\n", "\n"))
		if !utf8.ValidString(*v) || utf8.RuneCountInString(*v) > max {
			return bad(name, "%s is too long (at most %d characters)", name, max)
		}
		return nil
	}
	for _, c := range []struct {
		name string
		v    *string
		max  int
	}{
		{"title", p.Title, 500}, {"sort_title", p.SortTitle, 500}, {"original_title", p.OriginalTitle, 500},
		{"summary", p.Summary, 20000}, {"publisher", p.Publisher, 200}, {"age_rating", p.AgeRating, 40},
	} {
		if err := text(c.name, c.v, c.max); err != nil {
			return err
		}
	}
	if p.Title != nil && *p.Title == "" {
		return bad("title", "title must not be empty")
	}
	if p.Year != nil && *p.Year != 0 && (*p.Year < 1000 || *p.Year > 2200) {
		return bad("year", "year must be between 1000 and 2200")
	}
	if p.TotalVolumes != nil && (*p.TotalVolumes < 0 || *p.TotalVolumes > 10000) {
		return bad("total_volumes", "total volumes must be between 0 and 10000")
	}
	if p.Number.Set && p.Number.Value != nil && (*p.Number.Value < 0 || *p.Number.Value > 100000) {
		return bad("number", "number must be between 0 and 100000")
	}
	if p.ReleaseDate != nil {
		*p.ReleaseDate = strings.TrimSpace(*p.ReleaseDate)
		if d := *p.ReleaseDate; d != "" && !dateRe.MatchString(d) {
			return bad("release_date", "release date must look like 2019, 2019-05 or 2019-05-17")
		}
	}
	if p.Language != nil {
		*p.Language = strings.ToLower(strings.TrimSpace(*p.Language))
		if l := *p.Language; l != "" && !languageRe.MatchString(l) {
			return bad("language", "language must be a code such as en or de")
		}
	}
	if p.Status != nil {
		*p.Status = strings.ToLower(strings.TrimSpace(*p.Status))
		if v := *p.Status; v != "" && !slices.Contains(statuses, v) {
			return bad("status", "status must be one of %s", strings.Join(statuses, ", "))
		}
	}
	if p.ReadingDirection != nil {
		*p.ReadingDirection = strings.ToLower(strings.TrimSpace(*p.ReadingDirection))
		if v := *p.ReadingDirection; v != "" && !slices.Contains(directions, v) {
			return bad("reading_direction", "reading direction must be one of %s", strings.Join(directions, ", "))
		}
	}
	if p.ISBN != nil {
		raw := strings.TrimSpace(*p.ISBN)
		*p.ISBN = ""
		if raw != "" {
			if *p.ISBN = NormalizeISBN(raw); *p.ISBN == "" {
				return bad("isbn", "this is not a valid ISBN")
			}
		}
	}
	for _, l := range []struct {
		name string
		v    *[]string
	}{{"alt_titles", p.AltTitles}, {"genres", p.Genres}, {"tags", p.Tags}} {
		if l.v == nil {
			continue
		}
		*l.v = cleanList(*l.v)
		if len(*l.v) > 100 {
			return bad(l.name, "%s has too many entries (at most 100)", l.name)
		}
		for _, e := range *l.v {
			if utf8.RuneCountInString(e) > 200 {
				return bad(l.name, "an entry of %s is too long", l.name)
			}
		}
	}
	if p.Authors != nil {
		var out []Person
		for _, a := range *p.Authors {
			a.Name, a.Role = strings.TrimSpace(a.Name), NormalizeRole(a.Role)
			if a.Name == "" {
				continue
			}
			if a.Role == "" {
				a.Role = RoleAuthor
			}
			if !slices.Contains(roles, a.Role) && !roleToken.MatchString(a.Role) {
				return bad("authors", "unknown role %q", a.Role)
			}
			if utf8.RuneCountInString(a.Name) > 200 {
				return bad("authors", "a name is too long")
			}
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
		if len(out) > 50 {
			return bad("authors", "too many authors (at most 50)")
		}
		*p.Authors = out
	}
	allowed := EditableFields(typ)
	for name := range p.Locked {
		if !slices.Contains(allowed, NormalizeField(name)) {
			return bad("locked", "%q cannot be locked", name)
		}
	}
	return nil
}

// values returns the patch as Fields and the list of fields it sets.
func (p *Patch) values() (Fields, []Field) {
	var f Fields
	var set []Field
	str := func(field Field, dst *string, v *string) {
		if v != nil {
			*dst = *v
			set = append(set, field)
		}
	}
	num := func(field Field, dst *int, v *int) {
		if v != nil {
			*dst = *v
			set = append(set, field)
		}
	}
	list := func(field Field, dst *[]string, v *[]string) {
		if v != nil {
			*dst = *v
			set = append(set, field)
		}
	}
	str(FieldTitle, &f.Title, p.Title)
	str(FieldSortTitle, &f.SortTitle, p.SortTitle)
	str(FieldOriginalTitle, &f.OriginalTitle, p.OriginalTitle)
	list(FieldAltTitles, &f.AltTitles, p.AltTitles)
	str(FieldSummary, &f.Summary, p.Summary)
	str(FieldPublisher, &f.Publisher, p.Publisher)
	str(FieldReleaseDate, &f.ReleaseDate, p.ReleaseDate)
	num(FieldYear, &f.Year, p.Year)
	str(FieldLanguage, &f.Language, p.Language)
	str(FieldStatus, &f.Status, p.Status)
	num(FieldTotalVolumes, &f.TotalVolumes, p.TotalVolumes)
	str(FieldAgeRating, &f.AgeRating, p.AgeRating)
	list(FieldGenres, &f.Genres, p.Genres)
	list(FieldTags, &f.Tags, p.Tags)
	if p.Authors != nil {
		f.Authors = *p.Authors
		set = append(set, FieldAuthors)
	}
	if p.Number.Set {
		f.Number = p.Number.Value
		set = append(set, FieldNumber)
	}
	str(FieldISBN, &f.ISBN, p.ISBN)
	return f, set
}

func lockTable(t TargetType) (table, col string) {
	if t == TargetBook {
		return "book_locked_fields", "book_id"
	}
	return "series_locked_fields", "series_id"
}

func tableOf(t TargetType) string {
	if t == TargetBook {
		return "books"
	}
	return "series"
}

func markSource(ctx context.Context, q db.Queryer, t Target, field Field, provider, kind string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (target_type, target_id, field) DO UPDATE SET provider = excluded.provider, kind = excluded.kind`,
		string(t.Type), t.ID, string(field), provider, kind)
	return err
}

func dropSource(ctx context.Context, q db.Queryer, t Target, field Field) error {
	_, err := q.ExecContext(ctx, `DELETE FROM metadata_field_sources WHERE target_type = ? AND target_id = ? AND field = ?`,
		string(t.Type), t.ID, string(field))
	return err
}

// Edit applies a manual edit. Every field whose value differs from the current one becomes a manual
// value (kind "manual" in metadata_field_sources), which providers never overwrite. Locks are set
// and removed as asked. Nothing is written if the patch is invalid.
func (s *Service) Edit(ctx context.Context, t Target, p Patch) error {
	if err := p.clean(t.Type); err != nil {
		return err // before BEGIN, which takes the write lock
	}
	var after AfterCommit
	if err := db.InTx(ctx, s.DB, func(tx *sql.Tx) (err error) {
		after, err = s.EditTx(ctx, tx, t, p)
		return err
	}); err != nil {
		return err
	}
	return after()
}

// AfterCommit is what is left of a change once its transaction is committed (files, queued jobs). It must not
// be called before, and not at all after a rollback.
type AfterCommit func() error

// EditTx is Edit as part of the caller's transaction, so that several changes are saved together or not at all.
func (s *Service) EditTx(ctx context.Context, tx *sql.Tx, t Target, p Patch) (AfterCommit, error) {
	if err := p.clean(t.Type); err != nil {
		return nil, err
	}
	changed, err := s.edit(ctx, tx, t, &p)
	if err != nil {
		return nil, err
	}
	return func() error {
		if changed {
			s.queueWriteback(ctx, t)
		}
		return nil
	}, nil
}

// queueWriteback schedules the files for a change that was saved; a failure only costs the write.
func (s *Service) queueWriteback(ctx context.Context, t Target) {
	if err := s.QueueWriteback(context.WithoutCancel(ctx), t); err != nil {
		s.log().Warn("metadata: queue write-back", "target", t, "err", err)
	}
}

// edit reports whether it changed a value or a lock.
func (s *Service) edit(ctx context.Context, tx *sql.Tx, t Target, p *Patch) (bool, error) {
	// The first statement of a transaction is a write, see process.
	res, err := tx.ExecContext(ctx, `UPDATE `+tableOf(t.Type)+` SET id = id WHERE id = ?`, t.ID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, ErrTargetGone
	}
	st, err := loadState(ctx, tx, t)
	if err != nil {
		return false, err
	}
	vals, set := p.values()
	merged := st.Current
	var changed []Field
	for _, f := range set {
		if !st.Current.Equal(&vals, f) {
			merged.set(f, &vals)
			changed = append(changed, f)
		}
	}
	if len(changed) > 0 {
		if err := s.write(ctx, tx, &entry{Target: t}, MergeResult{Values: merged, Changed: changed}, nil); err != nil {
			return false, err
		}
		if t.Type == TargetSeries && slices.Contains(changed, FieldAuthors) && len(merged.Authors) == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE series SET author_id = NULL WHERE id = ?`, t.ID); err != nil {
				return false, err
			}
		}
	}
	if p.ReadingDirection != nil {
		var cur sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT reading_direction FROM series WHERE id = ?`, t.ID).Scan(&cur); err != nil {
			return false, err
		}
		if cur.String != *p.ReadingDirection {
			if _, err := tx.ExecContext(ctx, `UPDATE series SET reading_direction = ? WHERE id = ?`, nullStr(*p.ReadingDirection), t.ID); err != nil {
				return false, err
			}
			changed = append(changed, FieldReadingDirection)
		}
	}
	for _, f := range changed {
		if err := markSource(ctx, tx, t, f, "", KindManual); err != nil {
			return false, err
		}
	}
	table, col := lockTable(t.Type)
	for name, on := range p.Locked {
		field := string(NormalizeField(name))
		q := `DELETE FROM ` + table + ` WHERE ` + col + ` = ? AND field = ?`
		if on {
			q = `INSERT OR IGNORE INTO ` + table + ` (` + col + `, field) VALUES (?, ?)`
		}
		if _, err := tx.ExecContext(ctx, q, t.ID, field); err != nil {
			return false, err
		}
	}
	return len(changed) > 0 || len(p.Locked) > 0, nil
}

// View is an entry with the origin of each value.
type View struct {
	LibraryID        int64
	SeriesTitle      string // books: the title of their series, "" if none
	Values           Fields
	ReadingDirection string
	// Origins: "file", "nfo", "manual" or a provider ID (also for a value that was picked by hand) for every field with a value.
	Origins map[Field]string
	Locked  map[Field]bool
}

// View loads the metadata of a series or book with the origin and lock of every field.
func (s *Service) View(ctx context.Context, t Target) (*View, error) {
	st, err := loadState(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	v := &View{Values: st.Current, Origins: map[Field]string{}, Locked: st.Locked}
	if t.Type == TargetSeries {
		var dir sql.NullString
		if err := s.DB.QueryRowContext(ctx, `SELECT library_id, reading_direction FROM series WHERE id = ?`, t.ID).Scan(&v.LibraryID, &dir); err != nil {
			return nil, err
		}
		v.ReadingDirection = dir.String
		if dir.String != "" {
			v.Origins[FieldReadingDirection] = originOf(&st, FieldReadingDirection, true)
		}
	} else {
		var st sql.NullString
		if err := s.DB.QueryRowContext(ctx, `SELECT b.library_id, s.title FROM books b LEFT JOIN series s ON s.id = b.series_id WHERE b.id = ?`, t.ID).Scan(&v.LibraryID, &st); err != nil {
			return nil, err
		}
		v.SeriesTitle = st.String
	}
	for _, f := range EditableFields(t.Type) {
		if f != FieldReadingDirection && !st.Current.IsEmpty(f) {
			v.Origins[f] = originOf(&st, f, true)
		}
	}
	return v, nil
}

func originOf(st *entryState, f Field, hasValue bool) string {
	if !hasValue {
		return ""
	}
	if p, ok := st.Owners[f]; ok {
		if p == "" {
			return OriginFile
		}
		return p
	}
	switch k := st.Kinds[f]; k {
	case "":
	case KindPick, KindKeep:
		return cmp.Or(st.RowProviders[f], OriginFile)
	default:
		return k
	}
	return OriginFile
}

// Reset takes a field back to "not set" so providers may fill it again, and queues a refresh. A
// title cannot be empty: it goes back to the folder or file name and may be replaced by providers.
// A reset cover is removed (a series falls back to cover.jpg of its folder at the next scan, a
// volume to the cover of its file when the file is read again).
func (s *Service) Reset(ctx context.Context, t Target, field Field) error {
	var after AfterCommit
	if err := db.InTx(ctx, s.DB, func(tx *sql.Tx) (err error) {
		after, err = s.ResetTx(ctx, tx, t, field)
		return err
	}); err != nil {
		return err
	}
	return after()
}

// ResetTx is Reset as part of the caller's transaction, see EditTx.
func (s *Service) ResetTx(ctx context.Context, tx *sql.Tx, t Target, field Field) (AfterCommit, error) {
	field = NormalizeField(string(field))
	if !slices.Contains(EditableFields(t.Type), field) {
		return nil, bad("field", "unknown field %q", field)
	}
	var coverPath, origPath string
	if err := s.reset(ctx, tx, t, field, &coverPath, &origPath); err != nil {
		return nil, err
	}
	return func() error {
		if origPath != "" {
			_ = os.Remove(origPath)
		}
		if coverPath != "" {
			if err := os.Remove(coverPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.log().Warn("metadata: remove cover", "target", t, "err", err)
			}
		}
		if err := s.Refresh(ctx, t); err != nil && !errors.Is(err, ErrNoProviders) {
			return err
		}
		return nil
	}, nil
}

func (s *Service) reset(ctx context.Context, tx *sql.Tx, t Target, field Field, coverPath, origPath *string) error {
	res, err := tx.ExecContext(ctx, `UPDATE `+tableOf(t.Type)+` SET id = id WHERE id = ?`, t.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTargetGone
	}
	switch field {
	case FieldReadingDirection:
		_, err = tx.ExecContext(ctx, `UPDATE series SET reading_direction = NULL WHERE id = ?`, t.ID)
	case FieldCover:
		*coverPath = library.BookCoverPath(s.DataDir, t.ID)
		if t.Type == TargetSeries {
			*coverPath = library.SeriesCoverPath(s.DataDir, t.ID)
			_, err = tx.ExecContext(ctx, `UPDATE series SET cover_url = NULL, cover_mtime = NULL WHERE id = ?`, t.ID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE books SET cover_url = NULL, has_cover = 0, cover_color = '', updated_at = datetime('now') WHERE id = ?`, t.ID)
			*origPath = library.BookOriginalCoverPath(s.DataDir, t.ID)
		}
	case FieldTitle:
		err = s.resetTitle(ctx, tx, t)
	default:
		st, lerr := loadState(ctx, tx, t)
		if lerr != nil {
			return lerr
		}
		var empty Fields
		merged := st.Current
		merged.set(field, &empty)
		err = s.write(ctx, tx, &entry{Target: t}, MergeResult{Values: merged, Changed: []Field{field}}, nil)
		if err == nil && t.Type == TargetSeries && field == FieldAuthors {
			_, err = tx.ExecContext(ctx, `UPDATE series SET author_id = NULL WHERE id = ?`, t.ID)
		}
	}
	if err != nil {
		return err
	}
	if field == FieldTitle {
		err = markSource(ctx, tx, t, field, "", KindProvider)
	} else {
		err = dropSource(ctx, tx, t, field)
	}
	if err != nil {
		return err
	}
	return nil
}

func (s *Service) resetTitle(ctx context.Context, tx db.Queryer, t Target) error {
	var title string
	if t.Type == TargetSeries {
		var folder sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT folder FROM series WHERE id = ?`, t.ID).Scan(&folder); err != nil {
			return err
		}
		title = filepath.Base(folder.String)
		if folder.String == "" {
			return nil // nothing to go back to; the title stays and may be replaced by a provider
		}
		_, err := tx.ExecContext(ctx, `UPDATE series SET title = ? WHERE id = ?`, title, t.ID)
		return err
	}
	var path string
	if err := tx.QueryRowContext(ctx, `SELECT path FROM books WHERE id = ?`, t.ID).Scan(&path); err != nil {
		return err
	}
	title = library.Stem(filepath.Base(path))
	_, err := tx.ExecContext(ctx, `UPDATE books SET title = ?, updated_at = datetime('now') WHERE id = ?`, title, t.ID)
	return err
}

// MaxCoverBytes is the largest cover upload.
const MaxCoverBytes = 10 << 20

// SetCoverImage stores an uploaded image (JPEG, PNG or WebP) as the cover. The cover becomes a
// manual value that providers do not replace.
func (s *Service) SetCoverImage(ctx context.Context, t Target, data []byte) error {
	c, err := prepareCover(t, data)
	if err != nil {
		return err
	}
	err = db.InTx(ctx, s.DB, func(tx *sql.Tx) error { return s.storeCover(ctx, tx, t, c, "", KindManual) })
	if err == nil && t.Type == TargetBook { // the series cover is not part of any file
		s.queueWriteback(ctx, t)
	}
	return err
}

// preparedCover is an image checked and scaled, ready to be stored in a transaction.
type preparedCover struct {
	data, thumb []byte
	color       string
}

// prepareCover checks an image and makes its thumbnail.
func prepareCover(t Target, data []byte) (*preparedCover, error) {
	if len(data) > MaxCoverBytes {
		return nil, bad("cover", "the image is too large (at most %d MiB)", MaxCoverBytes>>20)
	}
	if !IsImage(data) {
		return nil, bad("cover", "the cover must be a JPEG, PNG or WebP image")
	}
	thumb, err := media.Thumbnail(data)
	if err != nil {
		return nil, bad("cover", "the image cannot be read")
	}
	c := &preparedCover{data: data, thumb: thumb}
	if t.Type == TargetBook {
		c.color = media.DominantColor(thumb)
	}
	return c, nil
}

// storeCover writes a prepared cover and marks the field with the given kind (and provider).
func (s *Service) storeCover(ctx context.Context, tx *sql.Tx, t Target, c *preparedCover, provider, kind string) error {
	dst := library.BookCoverPath(s.DataDir, t.ID)
	if t.Type == TargetSeries {
		dst = library.SeriesCoverPath(s.DataDir, t.ID)
	}
	set := `cover_url = NULL`
	args := []any{}
	if t.Type == TargetBook {
		set += `, has_cover = 1, cover_color = ?, updated_at = datetime('now')`
		args = append(args, c.color)
	}
	res, err := tx.ExecContext(ctx, `UPDATE `+tableOf(t.Type)+` SET `+set+` WHERE id = ?`, append(args, t.ID)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTargetGone
	}
	if err := markSource(ctx, tx, t, FieldCover, provider, kind); err != nil {
		return err
	}
	if err := media.WriteFileAtomic(dst, c.thumb); err != nil {
		return err
	}
	if t.Type == TargetBook {
		return storeOriginalCover(s.DataDir, t.ID, c.data)
	}
	return nil
}

// SetCoverURL downloads a candidate's cover (see FetchImage) and stores it like an upload.
func (s *Service) SetCoverURL(ctx context.Context, t Target, provider, rawURL string) error {
	data, err := s.FetchImage(ctx, t, provider, rawURL)
	if err != nil {
		return err
	}
	return s.SetCoverImage(ctx, t, data)
}

// FetchImage downloads a candidate cover with the image fetcher (images.go), not through the rate
// limited client of the provider, and caches it. Only http(s) URLs of public hosts are fetched, and
// only if the answer is an image.
func (s *Service) FetchImage(ctx context.Context, t Target, provider, rawURL string) ([]byte, error) {
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	return s.fetchImage(ctx, info, provider, rawURL)
}

func (s *Service) fetchImage(ctx context.Context, info *targetInfo, provider, rawURL string) ([]byte, error) {
	a, err := s.activeProvider(ctx, info, provider)
	if err != nil {
		return nil, err
	}
	s.images.init(s)
	return s.images.fetch(ctx, a.Provider, rawURL)
}

// IsImage reports whether data is a JPEG, PNG or WebP image.
func IsImage(data []byte) bool { return ImageType(data) != "" }

// ImageType returns the content type of a JPEG, PNG or WebP image, else "".
func ImageType(data []byte) string {
	switch ct := http.DetectContentType(data); ct {
	case "image/jpeg", "image/png", "image/webp":
		return ct
	}
	return ""
}

// ProviderRef names a provider that can search for an entry.
type ProviderRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Scraper bool   `json:"scraper"`
	// SeriesViaBooks: series are searched through the book search of the provider.
	SeriesViaBooks bool `json:"series_via_books,omitempty"`
	// SeriesCountInDetails: the volume count of a series hit is only known from its details.
	SeriesCountInDetails bool `json:"series_count_in_details,omitempty"`
}

// SearchProviders lists the enabled providers that can search for this series or book, in priority order.
func (s *Service) SearchProviders(ctx context.Context, t Target) ([]ProviderRef, error) {
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	active, err := s.Registry.Active(ctx, info.Media)
	if err != nil {
		return nil, err
	}
	out := []ProviderRef{}
	for _, a := range active {
		if (t.Type == TargetSeries && a.Info.Capabilities.SeriesSearch) || (t.Type == TargetBook && a.Info.Capabilities.BookSearch) {
			out = append(out, ProviderRef{ID: a.Info.ID, Name: a.Info.Name, Scraper: a.Info.Scraper,
				SeriesViaBooks:       t.Type == TargetSeries && a.Info.Capabilities.SeriesViaBooks,
				SeriesCountInDetails: t.Type == TargetSeries && a.Info.Capabilities.SeriesCountInDetails})
		}
	}
	return out, nil
}

// nonPublicPrefixes are the IANA special-purpose ranges (beyond what net.IP reports) that must not be
// reachable from a server-side download. IPv4 ranges are matched against the plain IPv4 form.
var nonPublicPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "240.0.0.0/4",
		"100::/64", "2001::/32", "2001:db8::/32", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

var (
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour   = netip.MustParsePrefix("2002::/16")
)

// isNonPublicIP reports addresses a download must not reach: loopback, private, link-local, unspecified and
// multicast ones, the IANA special-purpose ranges (CGNAT, documentation, benchmarking, reserved, site-local,
// Teredo, ...), and IPv6 forms that embed an IPv4 address (IPv4-mapped, NAT64, 6to4) when that IPv4 address is
// itself non-public. An address that cannot be parsed counts as non-public.
func isNonPublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	return nonPublicAddr(a.Unmap())
}

func nonPublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsUnspecified() || a.IsMulticast() || a.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64Prefix.Contains(a):
			return nonPublicAddr(netip.AddrFrom4([4]byte(b[12:16])))
		case sixToFour.Contains(a):
			return nonPublicAddr(netip.AddrFrom4([4]byte(b[2:6])))
		}
	}
	return false
}

func publicHost(ctx context.Context, host string) error {
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(addrs) == 0 {
			return bad("url", "the host of the cover URL cannot be found")
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	for _, ip := range ips {
		if isNonPublicIP(ip) {
			return bad("url", "the cover URL points to a private address")
		}
	}
	return nil
}

// activeProvider returns the enabled provider with the given ID if it serves the entry's media type.
func (s *Service) activeProvider(ctx context.Context, info *targetInfo, id string) (Active, error) {
	pi, ok := s.Registry.Info(id)
	switch {
	case !ok:
		return Active{}, bad("provider", "unknown provider")
	case !pi.Supports(info.Media):
		return Active{}, bad("provider", "%s does not support %s libraries", pi.Name, info.Media)
	}
	active, err := s.Registry.Active(ctx, info.Media)
	if err != nil {
		return Active{}, err
	}
	i := slices.IndexFunc(active, func(a Active) bool { return a.Info.ID == id })
	if i < 0 {
		paused, err := s.Registry.Paused(ctx, id)
		if err != nil {
			return Active{}, err
		}
		if paused != nil {
			return Active{}, &SearchError{Provider: pi.Name, Err: paused}
		}
		return Active{}, bad("provider", "%s is not enabled", pi.Name)
	}
	return active[i], nil
}

// SearchLanguage is the language (ISO 639-1) a manual search of the entry ranks for: the entry's own,
// else the most common one of its books, else the one in ctx (see WithLanguage); "" if unknown.
func (s *Service) SearchLanguage(ctx context.Context, t Target) (string, error) {
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return "", err
	}
	if info.Query.Language == "" {
		return LanguageFrom(ctx), nil
	}
	return info.Query.Language, nil
}

// MaxSearchResults is how many candidates a manual search returns.
const MaxSearchResults = 20

// Search is a live search at one provider for the manual "Identify" dialog. q is what the person
// typed (a title, or an ISBN); empty means the query the matcher would use. It runs in the request,
// through the provider's rate-limited client. Candidates are scored (see manualQuery) and sorted.
func (s *Service) Search(ctx context.Context, t Target, provider, q string) ([]Candidate, error) {
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	a, err := s.activeProvider(ctx, info, provider)
	if err != nil {
		return nil, err
	}
	query, err := s.searchQuery(ctx, t, info, q)
	if err != nil {
		return nil, err
	}
	return s.searchProvider(ctx, a, t, query)
}

// manualQuery is a manual search: what the provider is asked, and what its hits are judged against.
// They differ for typed text, which is sent without the library's authors (a wrongly filed author
// must not hide results) while the hits are still scored with them.
type manualQuery struct {
	send, score Query
	typed       string // the search text, "" for the matcher's query
}

// scoreFor is the query a candidate is scored against: an author the person typed into the search
// text is the one wanted.
func (m manualQuery) scoreFor(c Candidate) Query {
	q := m.score
	if typed := typedAuthors(m.typed, c.Authors); len(typed) > 0 {
		q.Authors, q.AuthorAliases = typed, nil
	}
	return q
}

// searchQuery builds the queries of a manual search: q is what the person typed, empty means the
// query the matcher would use.
func (s *Service) searchQuery(ctx context.Context, t Target, info *targetInfo, q string) (manualQuery, error) {
	if info.Query.Language == "" {
		// Nothing known about the entry: the language the person uses (see WithLanguage).
		info.Query.Language = LanguageFrom(ctx)
	}
	query := info.Query
	q = strings.TrimSpace(q)
	if q != "" {
		if utf8.RuneCountInString(q) > 200 {
			return manualQuery{}, bad("q", "the search text is too long")
		}
		query = Query{MediaType: info.Media, Title: q, Language: info.Query.Language, ISBN: NormalizeISBN(q),
			// What the library knows about the entry holds whatever the person typed.
			LocalVolumes: info.Query.LocalVolumes, HighestVolume: info.Query.HighestVolume, Publisher: info.Query.Publisher}
		if t.Type == TargetBook {
			// The series assignment improves the search: providers look for series and number, and a
			// generic "Band 1" is replaced by "Series 1".
			query.SeriesTitle, query.VolumeNumber = info.Query.SeriesTitle, info.Query.VolumeNumber
			if n, ok := GenericVolumeLabel(q, query.SeriesTitle); ok {
				if query.VolumeNumber == nil {
					query.VolumeNumber = n
				}
				if query.SeriesTitle != "" {
					query.Title = query.SeriesTitle + " " + strconv.FormatFloat(*query.VolumeNumber, 'f', -1, 64)
					query.ISBN = ""
				}
			}
		}
	}
	score := query
	score.Authors, score.AuthorAliases = info.Query.Authors, info.Query.AuthorAliases
	return manualQuery{send: query, score: score, typed: q}, nil
}

// searchProvider asks one provider for candidates and scores them, best first.
func (s *Service) searchProvider(ctx context.Context, a Active, t Target, query manualQuery) ([]Candidate, error) {
	var err error
	caps := a.Info.Capabilities
	var found []Candidate
	if t.Type == TargetSeries {
		if !caps.SeriesSearch {
			return nil, bad("provider", "%s cannot search for series", a.Info.Name)
		}
		found, err = a.Provider.SearchSeries(ctx, query.send)
	} else {
		if !caps.BookSearch {
			return nil, bad("provider", "%s cannot search for books", a.Info.Name)
		}
		found, err = a.Provider.SearchBook(ctx, query.send)
	}
	if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrNotFound) {
		return []Candidate{}, nil
	}
	if err != nil {
		var rl *RateLimitedError
		if errors.As(err, &rl) {
			s.suspendFor(a, err)
		}
		return nil, &SearchError{Provider: a.Info.Name, Err: err}
	}
	out := make([]Candidate, 0, len(found))
	for _, c := range found {
		c.Provider = a.Info.ID
		c.rate(query.scoreFor(c), false)
		if r := []rune(c.Summary); len(r) > 300 {
			c.Summary = strings.TrimSpace(string(r[:300])) + "…"
		}
		out = append(out, c)
	}
	// Best first; a complete record wins between equally good matches (see Candidate.Rank).
	slices.SortStableFunc(out, func(x, y Candidate) int {
		switch {
		case x.Rank > y.Rank:
			return -1
		case x.Rank < y.Rank:
			return 1
		}
		return 0
	})
	if len(out) > MaxSearchResults {
		out = out[:MaxSearchResults]
	}
	return out, nil
}

// CandidateDetails fetches the full record of one search candidate (the search answers only carry a
// short excerpt of the summary) through the provider's cached, rate-limited client. The result has
// the fields the details sheet shows; Score is not set.
func (s *Service) CandidateDetails(ctx context.Context, t Target, provider, externalID string) (*Candidate, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" || len(externalID) > 200 {
		return nil, bad("id", "id is required")
	}
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	a, err := s.activeProvider(ctx, info, provider)
	if err != nil {
		return nil, err
	}
	var c Candidate
	var common *Common
	var lang string
	if t.Type == TargetSeries {
		lang = preferredLanguage(ctx, s.DB, info)
		if lang == "" {
			lang = LanguageFrom(ctx)
		}
		sm, err := a.Provider.GetSeries(WithLanguage(ctx, lang), externalID)
		if err != nil && a.Info.Capabilities.SeriesViaBooks && !errors.Is(err, ErrUnsupported) {
			// The hit may be a single book that stands in for a series.
			if bm, err2 := a.Provider.GetBook(ctx, externalID); err2 == nil {
				common, c.Pages, c.Series, c.SeriesIndex = &bm.Common, bm.PageCount, bm.SeriesName, bm.SeriesIndex
				if bm.ISBN != "" {
					c.ISBNs = []string{bm.ISBN}
				}
				err = nil
			}
		}
		if err != nil {
			return nil, s.detailsError(a, err)
		}
		if common == nil {
			common, c.Status = &sm.Common, sm.Status
			c.SeriesCount, c.Volumes = seriesVolumes(sm, lang)
		}
	} else {
		bm, err := a.Provider.GetBook(ctx, externalID)
		if err != nil {
			return nil, s.detailsError(a, err)
		}
		common, c.Pages, c.Series, c.SeriesIndex = &bm.Common, bm.PageCount, bm.SeriesName, bm.SeriesIndex
		if bm.ISBN != "" {
			c.ISBNs = []string{bm.ISBN}
		}
	}
	f := common.fields()
	c.Provider, c.ExternalID, c.Title, c.AltTitles = provider, externalID, f.Title, f.AltTitles
	c.Summary, c.Publisher, c.Language, c.Year, c.CoverURL = f.Summary, f.Publisher, f.Language, f.Year, f.Cover
	for _, p := range f.Authors {
		if p.Role == RoleAuthor || p.Role == RoleWriter {
			c.Authors = append(c.Authors, p.Name)
		}
	}
	for _, l := range common.Links {
		if l.URL != "" && (strings.HasPrefix(l.URL, "https://") || strings.HasPrefix(l.URL, "http://")) {
			c.URL = l.URL
			break
		}
	}
	return &c, nil
}

func (s *Service) detailsError(a Active, err error) error {
	if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	var rl *RateLimitedError
	if errors.As(err, &rl) {
		s.suspendFor(a, err)
	}
	return &SearchError{Provider: a.Info.Name, Err: err}
}

// SearchError is a failed live search; Temporary tells whether trying again later may help.
type SearchError struct {
	Provider string
	Err      error
}

func (e *SearchError) Error() string { return e.Provider + ": " + e.Err.Error() }
func (e *SearchError) Unwrap() error { return e.Err }

// Temporary reports whether the provider is just busy or unreachable.
func (e *SearchError) Temporary() bool { return IsTemporary(e.Err) }

// maxCandidateVolumes bounds the volume list of a details answer (long running comics).
const maxCandidateVolumes = 500

// preferredLanguage is the language (ISO 639-1) a series or book is in: its own language, else for a
// series the most common language of its books; "" if unknown.
func preferredLanguage(ctx context.Context, q db.Queryer, info *targetInfo) string {
	if c := LanguageCode(info.Query.Language); c != "" {
		return c
	}
	if info.Type != TargetSeries {
		return ""
	}
	rows, err := q.QueryContext(ctx, `SELECT language, COUNT(*) FROM books
		WHERE series_id = ? AND language IS NOT NULL AND language <> '' GROUP BY language`, info.ID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var l string
		var n int
		if rows.Scan(&l, &n) != nil {
			return ""
		}
		if c := LanguageCode(l); c != "" {
			counts[c] += n
		}
	}
	if rows.Err() != nil {
		return ""
	}
	best, bestN := "", 0
	for c, n := range counts {
		if n > bestN || (n == bestN && c < best) {
			best, bestN = c, n
		}
	}
	return best
}

// reJunkVolume matches titles that are no single volume: box sets, collections, bundles, audio
// editions and titles that name several books at once. Word boundaries keep ordinary titles such as
// "The Collector" apart from "Collection".
var reJunkVolume = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\bbox(ed)? ?set`, `\bboxset`, `\bcollections?\b`, `\bbundle`,
	`\bbooks? \d+\s*[-–]\s*\d+`, `#\d+\s*[-–]\s*\d+`, `\bseries:? \d+\s*[-–]\s*\d+`, `\b\d+ books\b`,
	`\baudio ?(book|collection|libro)`, `\baudiolibro`, `\bhörbuch`, `\bfull[- ]cast`,
	`\bread by\b`, `\bletto da\b`, `\bgelesen von\b`, ` / `,
}, "|"))

// seriesVolumes turns the volumes of a series into the list of a candidate and gives the number of
// volumes: the total the provider states, else the highest whole volume number, else the length of
// the list. The list is sorted by number. Box sets, collections and audio editions are left out,
// volumes in another language than lang (ISO 639-1, may be "") too as long as others remain, and
// there is one entry per number: the one in the preferred language, else the first.
func seriesVolumes(sm *SeriesMetadata, lang string) (int, []CandidateVolume) {
	var vols []CandidateVolume
	highest := 0.0
	for _, v := range CleanVolumes(sm.Volumes, lang, sm.Title) {
		cv := CandidateVolume{Number: v.Number, Title: strings.TrimSpace(v.Title)}
		if len(v.ReleaseDate) >= 4 {
			cv.Year, _ = strconv.Atoi(v.ReleaseDate[:4])
		}
		if v.Number == math.Trunc(v.Number) && v.Number > highest {
			highest = v.Number
		}
		vols = append(vols, cv)
	}
	out := vols
	slices.SortStableFunc(out, func(a, b CandidateVolume) int { return cmp.Compare(a.Number, b.Number) })
	if len(out) > maxCandidateVolumes {
		out = out[:maxCandidateVolumes]
	}
	count := sm.TotalVolumes
	if count == 0 {
		count = int(highest)
	}
	if count == 0 {
		count = len(out)
	}
	return count, out
}

// CleanVolumes is the cleanup every volume list of a provider goes through, for the details sheet and
// for the known volumes of a series: box sets, collections and audio editions are left out, volumes in
// another language than lang (ISO 639-1, may be "") too as long as others remain, and there is one
// entry per number: the one in the preferred language, else the first. Entries without a number are
// kept (when they have a title). The order of first appearance is kept. series are the titles of the
// series: if one of them is itself a collected edition ("... Omnibus"), such volume titles stay.
func CleanVolumes(in []VolumeMetadata, lang string, series ...string) []VolumeMetadata {
	return dedupeVolumes(filterVolumes(in, lang, series...), lang)
}

// filterVolumes drops junk (box sets, collections, audio editions) and, as long as others remain, the
// volumes in another language than lang.
func filterVolumes(in []VolumeMetadata, lang string, series ...string) []VolumeMetadata {
	collected := slices.ContainsFunc(series, IsCollection)
	var out []VolumeMetadata
	for _, v := range in {
		title := strings.TrimSpace(v.Title)
		if v.Number <= 0 && title == "" {
			continue
		}
		if reJunkVolume.MatchString(title) || (!collected && IsCollection(title)) {
			continue
		}
		out = append(out, v)
	}
	if lang != "" && slices.ContainsFunc(out, func(v VolumeMetadata) bool { c := LanguageCode(v.Language); return c == "" || c == lang }) {
		out = slices.DeleteFunc(out, func(v VolumeMetadata) bool { c := LanguageCode(v.Language); return c != "" && c != lang })
	}
	return out
}

// dedupeVolumes keeps one entry per number: the first, unless a later one is in lang and the first is not.
func dedupeVolumes(in []VolumeMetadata, lang string) []VolumeMetadata {
	type item struct {
		v    VolumeMetadata
		lang string
	}
	var items []item
	for _, v := range in {
		items = append(items, item{v, LanguageCode(v.Language)})
	}
	var out []item
	seen := map[float64]int{} // number -> index in out
	for _, it := range items {
		if it.v.Number > 0 {
			if i, dup := seen[it.v.Number]; dup {
				// Keep the first, unless this one is in the preferred language and the first is not.
				if lang != "" && it.lang == lang && out[i].lang != lang {
					out[i] = it
				}
				continue
			}
			seen[it.v.Number] = len(out)
		}
		out = append(out, it)
	}
	res := make([]VolumeMetadata, len(out))
	for i, it := range out {
		res[i] = it.v
	}
	return res
}
