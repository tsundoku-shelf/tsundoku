package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Creating, changing and deleting libraries. Besides SettingError the methods of LibraryService
// return ErrLibraryNotFound, ErrScanRunning, ErrOverlapCheck and database errors.

// SettingError says why a setting of a library is not accepted.
type SettingError struct {
	Msg string
	// Conflict: the setting clashes with another library.
	Conflict bool
}

func (e *SettingError) Error() string { return e.Msg }

func badSetting(msg string) error { return &SettingError{Msg: msg} }

// ErrOverlapCheck: the folders of the other libraries could not be read.
var ErrOverlapCheck = errors.New("internal error")

// LibraryService creates, changes and deletes libraries. Starting scans is left to the caller.
type LibraryService struct {
	DB      *sql.DB
	DataDir string // covers live here
	Scans   *Manager
}

// NewLibrary holds the settings of a library to create.
type NewLibrary struct {
	Name         string
	Paths        []string
	Kind         string
	Mode         string // "" means readonly
	TargetFormat string
	Writeback    *bool // nil means true; only used by managed libraries
	ConvertPDF   *bool // nil means false
	KeepDays     *int  // nil means 30
	// Naming, NamingNoSeries and NamingAuthor: nil means standard.
	Naming         *string
	NamingNoSeries *string
	NamingAuthor   *string
}

// LibraryChange holds new settings of a library; nil fields stay as they are.
type LibraryChange struct {
	Name           *string
	Kind           *string // may only be sent unchanged
	Mode           *string
	Paths          *[]string
	TargetFormat   *string
	Writeback      *bool
	ConvertPDF     *bool
	KeepDays       *int
	Naming         *string
	NamingNoSeries *string
	NamingAuthor   *string
}

// maxKeepDays caps originals_keep_days (ten years).
const maxKeepDays = 3650

// validateKeepDays checks originals_keep_days: -1 (keep for ever), 0 (delete at once) or a number of days.
func validateKeepDays(n *int) error {
	if n != nil && (*n < -1 || *n > maxKeepDays) {
		return badSetting(fmt.Sprintf("originals_keep_days must be -1 (keep for ever), 0 (delete at once) or up to %d days", maxKeepDays))
	}
	return nil
}

// validateName checks the trimmed name.
func validateName(name string) error {
	if name == "" {
		return badSetting("name is required")
	}
	return nil
}

func validateMode(mode string) error {
	if mode != "readonly" && mode != "managed" {
		return badSetting("mode must be readonly or managed")
	}
	return nil
}

// validateTargetFormat checks the conversion target against the kind of the library ("" is fine).
func validateTargetFormat(kind, format string) error {
	switch {
	case format == "":
		return nil
	case kind == "book" && (format == "epub" || format == "kepub"):
		return nil
	case kind != "book" && format == "cbz":
		return nil
	case kind == "book":
		return badSetting("target_format must be epub or kepub for book libraries")
	}
	return badSetting("target_format must be cbz for manga and comic libraries")
}

// cleanTargetFormat is the form a target format is checked and stored in.
func cleanTargetFormat(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// nullIfEmpty stores "" as NULL.
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// validateNaming validates the naming templates (nil: not sent) and the author order, and returns the
// templates in canonical form; "" means standard.
func validateNaming(template, noSeries, author *string) ([2]string, error) {
	var out [2]string
	fields := [2]string{"naming_template", "naming_template_noseries"}
	for i, p := range []*string{template, noSeries} {
		if p == nil {
			continue
		}
		norm := NormalizeTemplate
		if i == 1 {
			norm = NormalizeNoSeriesTemplate
		}
		n, err := norm(*p)
		if err != nil {
			return out, badSetting(fields[i] + ": " + err.Error())
		}
		out[i] = n
	}
	if author != nil && *author != AuthorNatural && *author != AuthorSorted {
		return out, badSetting("naming_author must be natural or sorted")
	}
	return out, nil
}

// checkPaths validates the folders of a library on their own and returns them cleaned. It reads the file
// system, so it runs before the write transaction; checkOverlap compares with the other libraries.
func checkPaths(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, badSetting("at least one folder is required")
	}
	paths := make([]string, 0, len(in))
	for _, p := range in {
		p, ok := CleanFolder(p)
		if !ok {
			return nil, badSetting("folders must be absolute paths")
		}
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return nil, badSetting(fmt.Sprintf("%s is not a folder the server can read", p))
		}
		if _, err := os.ReadDir(p); err != nil {
			return nil, badSetting(fmt.Sprintf("%s is not a folder the server can read", p))
		}
		for _, q := range paths {
			if pathsOverlap(p, q) {
				return nil, badSetting(fmt.Sprintf("folders %s and %s overlap", q, p))
			}
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// checkOverlap refuses folders that overlap with another library. self is the library being changed
// (0 when it is created); its own current folders do not count. It must run in the transaction that
// stores the folders, after the write lock is taken, or two requests could both pass.
func checkOverlap(ctx context.Context, tx *sql.Tx, paths []string, self int64) error {
	// Nested libraries would list the same files twice.
	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, path FROM (
			SELECT l.id, l.name, p.path FROM library_paths p JOIN libraries l ON l.id = p.library_id
			UNION
			SELECT id, name, root_path FROM libraries)`)
	if err != nil {
		return ErrOverlapCheck
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, other string
		if rows.Scan(&id, &name, &other) != nil {
			return ErrOverlapCheck
		}
		if id == self {
			continue
		}
		for _, p := range paths {
			if pathsOverlap(p, other) {
				return &SettingError{Msg: fmt.Sprintf("folder overlaps with library %q", name), Conflict: true}
			}
		}
	}
	if rows.Err() != nil {
		return ErrOverlapCheck
	}
	return nil
}

// CleanFolder cleans a folder of the host that an admin typed or picked, and reports whether it is
// acceptable: absolute and without ".." elements, so it is given in its final form and never as a walk
// through parent folders. Any such folder is allowed on purpose; there is no base folder to confine to.
func CleanFolder(p string) (string, bool) {
	isSep := func(r rune) bool { return r == '/' || r == filepath.Separator }
	if !filepath.IsAbs(p) || slices.Contains(strings.FieldsFunc(p, isSep), "..") {
		return "", false
	}
	clean := filepath.Clean(p)
	root := filepath.VolumeName(clean)
	if clean != root { // a UNC share root is its volume name alone
		root += string(filepath.Separator)
	}
	// Always true here. It pins the path below the root of its volume in a form code scanning understands.
	if !strings.HasPrefix(clean, root) {
		return "", false
	}
	return clean, true
}

func pathsOverlap(a, b string) bool {
	a, b = withSeparator(filepath.Clean(a)), withSeparator(filepath.Clean(b))
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// withSeparator ends a folder with a separator, to be used as a prefix of what lies below it. The root of
// a file system ("/", "C:\") has one already, and a second one would match nothing.
func withSeparator(dir string) string {
	if strings.HasSuffix(dir, string(filepath.Separator)) {
		return dir
	}
	return dir + string(filepath.Separator)
}

// setPaths replaces the folders of a library; libraries.root_path follows the first one.
func setPaths(ctx context.Context, tx *sql.Tx, id int64, paths []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_paths WHERE library_id = ?`, id); err != nil {
		return err
	}
	for i, p := range paths {
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_paths (library_id, path, position) VALUES (?, ?, ?)`, id, p, i); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE libraries SET root_path = ? WHERE id = ?`, paths[0], id)
	return err
}

// Create stores a new library and returns its ID.
func (s *LibraryService) Create(ctx context.Context, in NewLibrary) (int64, error) {
	name := strings.TrimSpace(in.Name)
	format := cleanTargetFormat(in.TargetFormat)
	mode := in.Mode
	if mode == "" {
		mode = "readonly"
	}
	if err := validateName(name); err != nil {
		return 0, err
	}
	if in.Kind != "book" && in.Kind != "manga" && in.Kind != "comic" {
		return 0, badSetting("kind must be book, manga or comic")
	}
	if err := validateMode(mode); err != nil {
		return 0, err
	}
	if err := validateTargetFormat(in.Kind, format); err != nil {
		return 0, err
	}
	if err := validateKeepDays(in.KeepDays); err != nil {
		return 0, err
	}
	keepDays := 30
	if in.KeepDays != nil {
		keepDays = *in.KeepDays
	}
	naming, err := validateNaming(in.Naming, in.NamingNoSeries, in.NamingAuthor)
	if err != nil {
		return 0, err
	}
	authorOrder := AuthorNatural
	if in.NamingAuthor != nil {
		authorOrder = *in.NamingAuthor
	}
	paths, err := checkPaths(in.Paths)
	if err != nil {
		return 0, err
	}

	var target any
	if format != "" {
		target = format
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Write first: the transaction takes the write lock at once, so the overlap check holds until the commit.
	if _, err := tx.ExecContext(ctx, `UPDATE libraries SET id = id WHERE 0`); err != nil {
		return 0, err
	}
	if err := checkOverlap(ctx, tx, paths, 0); err != nil {
		return 0, err
	}
	writeback := in.Writeback == nil || *in.Writeback
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO libraries (name, root_path, kind, mode, target_format, writeback, convert_pdf, originals_keep_days,
		                        naming_template, naming_template_noseries, naming_author)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		name, paths[0], in.Kind, mode, target, writeback, in.ConvertPDF != nil && *in.ConvertPDF, keepDays,
		nullIfEmpty(naming[0]), nullIfEmpty(naming[1]), authorOrder).Scan(&id)
	if err == nil {
		err = setPaths(ctx, tx, id, paths)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Update changes settings of library id and reports whether its folders changed, so that it needs a
// scan. The folders cannot be changed while a scan runs.
func (s *LibraryService) Update(ctx context.Context, id int64, in LibraryChange) (pathsChanged bool, err error) {
	naming, err := validateNaming(in.Naming, in.NamingNoSeries, in.NamingAuthor)
	if err != nil {
		return false, err
	}
	if err := validateKeepDays(in.KeepDays); err != nil {
		return false, err
	}
	var kind, mode string
	var target sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT kind, mode, target_format FROM libraries WHERE id = ?`, id).Scan(&kind, &mode, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrLibraryNotFound
	}
	if err != nil {
		return false, err
	}
	if in.Kind != nil && *in.Kind != kind {
		return false, badSetting("kind cannot be changed")
	}
	var name string
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if err := validateName(name); err != nil {
			return false, err
		}
	}
	if in.Mode != nil {
		if err := validateMode(*in.Mode); err != nil {
			return false, err
		}
		mode = *in.Mode
	}
	var format string
	if in.TargetFormat != nil {
		format = cleanTargetFormat(*in.TargetFormat)
		if err := validateTargetFormat(kind, format); err != nil {
			return false, err
		}
	}
	var paths []string
	if in.Paths != nil {
		if paths, err = checkPaths(*in.Paths); err != nil {
			return false, err
		}
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Write first: the transaction takes the write lock at once, so the overlap check holds until the commit.
	if _, err := tx.ExecContext(ctx, `UPDATE libraries SET id = id WHERE id = ?`, id); err != nil {
		return false, err
	}
	if in.Paths != nil {
		if err := checkOverlap(ctx, tx, paths, id); err != nil {
			return false, err
		}
		old, err := Roots(ctx, tx, id)
		if err != nil {
			return false, err
		}
		if pathsChanged = !slices.Equal(old, paths); pathsChanged && s.Scans.Status(id).Running {
			return false, ErrScanRunning
		}
	}
	exec := func(q string, args ...any) {
		if err == nil {
			_, err = tx.ExecContext(ctx, q, args...)
		}
	}
	if in.Name != nil {
		exec(`UPDATE libraries SET name = ? WHERE id = ?`, name, id)
	}
	if in.Mode != nil {
		exec(`UPDATE libraries SET mode = ? WHERE id = ?`, mode, id)
	}
	if in.TargetFormat != nil {
		var t any
		if format != "" {
			t = format
		}
		exec(`UPDATE libraries SET target_format = ? WHERE id = ?`, t, id)
	}
	if in.Writeback != nil {
		exec(`UPDATE libraries SET writeback = ? WHERE id = ?`, *in.Writeback, id)
	}
	if in.ConvertPDF != nil {
		exec(`UPDATE libraries SET convert_pdf = ? WHERE id = ?`, *in.ConvertPDF, id)
	}
	if in.KeepDays != nil {
		exec(`UPDATE libraries SET originals_keep_days = ? WHERE id = ?`, *in.KeepDays, id)
	}
	if in.Naming != nil {
		exec(`UPDATE libraries SET naming_template = ? WHERE id = ?`, nullIfEmpty(naming[0]), id)
	}
	if in.NamingNoSeries != nil {
		exec(`UPDATE libraries SET naming_template_noseries = ? WHERE id = ?`, nullIfEmpty(naming[1]), id)
	}
	if in.NamingAuthor != nil {
		exec(`UPDATE libraries SET naming_author = ? WHERE id = ?`, *in.NamingAuthor, id)
	}
	if pathsChanged && err == nil {
		err = setPaths(ctx, tx, id, paths)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return false, err
	}
	return pathsChanged, nil
}

// Delete removes a library with its covers. The files in the library folders are never touched.
func (s *LibraryService) Delete(ctx context.Context, id int64) error {
	if s.Scans.Status(id).Running {
		return ErrScanRunning
	}
	// All of them or nothing: once the rows are gone, a cover that was missed stays for good.
	bookIDs, err := s.ids(ctx, `SELECT id FROM books WHERE library_id = ?`, id)
	if err != nil {
		return err
	}
	seriesIDs, err := s.ids(ctx, `SELECT id FROM series WHERE library_id = ?`, id)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM libraries WHERE id = ?`, id)
	if err != nil {
		return err
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM library_sort WHERE scope = ?`, strconv.FormatInt(id, 10))
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrLibraryNotFound
	}
	// Only Tsundoku's own data goes.
	for _, b := range bookIDs {
		os.Remove(BookCoverPath(s.DataDir, b))
		os.Remove(BookOriginalCoverPath(s.DataDir, b))
	}
	for _, se := range seriesIDs {
		os.Remove(SeriesCoverPath(s.DataDir, se))
		os.Remove(SeriesBannerPath(s.DataDir, se))
	}
	_, _ = s.DB.ExecContext(ctx, OrphanAuthorsSQL)
	return nil
}

func (s *LibraryService) ids(ctx context.Context, q string, args ...any) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
