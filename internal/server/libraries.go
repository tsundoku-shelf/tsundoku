package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
)

// libraryAPI serves libraries, series, books and covers. Every handler only returns what the
// signed-in user may see (see access.go); anything else answers 404, as if it did not exist.
type libraryAPI struct {
	db      *sql.DB
	scans   *library.Manager
	dataDir string
	// organise reports a running organise on the library list; may be nil.
	organise *organise.Service
	// convert answers the duplicate cover counts of the library list; may be nil.
	convert *convert.Service
	// meta looks up author portraits in the background; may be nil.
	meta *metadata.Service
}

func (a *libraryAPI) routes(r chi.Router) {
	r.With(requireRole(auth.RoleAdmin)).Post("/libraries", a.createLibrary)
	r.With(requireRole(auth.RoleAdmin)).Patch("/libraries/{id}", a.updateLibrary)
	r.With(requireRole(auth.RoleAdmin)).Delete("/libraries/{id}", a.deleteLibrary)
	r.With(requireRole(auth.RoleAdmin)).Get("/fs/dirs", a.listDirs)
	r.With(requireRole(auth.RoleLibrarian)).Post("/libraries/{id}/scan", a.startScan)
	r.Get("/libraries", a.listLibraries)
	r.Get("/libraries/{id}", a.getLibrary)
	r.Get("/libraries/{id}/scan", a.scanStatus)
	r.With(requireRole(auth.RoleLibrarian)).Post("/series/{id}/scan", a.startSeriesScan)
	r.With(requireRole(auth.RoleLibrarian)).Get("/series/{id}/scan", a.seriesScanStatus)
	r.Get("/libraries/{id}/series", a.listSeries)
	r.Get("/search", a.search)
	r.Get("/series/{id}", a.getSeries)
	r.Get("/series/{id}/cover", a.seriesCover)
	r.Get("/series/{id}/banner", a.seriesBanner)
	r.Get("/libraries/{id}/items", a.listItems)
	r.Get("/libraries/{id}/authors", a.listAuthors)
	r.Get("/authors", a.listAllAuthors)
	r.Get("/authors/{id}", a.getAuthor)
	r.Get("/authors/{id}/portrait", a.authorPortrait)
	r.With(requireRole(auth.RoleLibrarian)).Post("/authors/{id}/portrait", a.uploadAuthorPortrait)
	r.With(requireRole(auth.RoleLibrarian)).Delete("/authors/{id}/portrait", a.deleteAuthorPortrait)
	r.With(requireRole(auth.RoleLibrarian)).Post("/authors/{id}/portrait/refetch", a.refetchAuthorPortrait)
	// Editing and merging authors (authors_edit.go).
	r.With(requireRole(auth.RoleLibrarian)).Get("/authors/search", a.searchAuthors)
	r.With(requireRole(auth.RoleLibrarian)).Get("/libraries/{id}/authors/duplicates", a.libraryAuthorDuplicates)
	r.With(requireRole(auth.RoleLibrarian)).Get("/authors/{id}/duplicates", a.authorDuplicates)
	r.With(requireRole(auth.RoleLibrarian)).Patch("/authors/{id}", a.patchAuthor)
	r.With(requireRole(auth.RoleLibrarian)).Post("/authors/{id}/merge", a.mergeAuthors)
	r.With(requireRole(auth.RoleLibrarian)).Delete("/authors/{id}/aliases/{name}", a.deleteAuthorAlias)
	r.Get("/library-sort", a.getLibrarySort)
	r.Put("/library-sort/{scope}", a.putLibrarySort)
	r.Delete("/library-sort/{scope}", a.deleteLibrarySort)
	r.Put("/series/{id}/read", a.putSeriesRead)
	r.Get("/libraries/{id}/books", a.listBooks)
	r.Get("/books/recent", a.recentBooks)
	r.Get("/books/continue", a.continueBooks)
	r.Get("/books/spotlight", a.spotlight)
	r.Get("/books/new-volumes", a.newVolumes)
	r.Get("/books/next", a.nextBooks)
	r.Get("/books/by-author", a.booksByAuthor)
	r.Get("/books/{id}", a.getBook)
	r.Get("/books/{id}/cover", a.bookCover)
}

type libraryJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	RootPath string `json:"root_path,omitempty"` // admins only; the first of Paths
	// Paths are the folders of the library (admins only).
	Paths []string `json:"paths,omitempty"`
	Kind  string   `json:"kind"`
	Mode  string   `json:"mode"`
	// Writeback: metadata is written into the files (managed libraries only; read-only ones never are).
	Writeback    bool    `json:"writeback"`
	TargetFormat *string `json:"target_format"`
	// ConvertPDF: PDFs are converted into the target format too (managed libraries with a target format).
	ConvertPDF bool `json:"convert_pdf"`
	// OriginalsKeepDays: days the original of a converted file is kept; 0 deletes it at once, -1 keeps it.
	OriginalsKeepDays int `json:"originals_keep_days"`
	// NamingTemplate and NamingTemplateNoSeries name files of managed libraries (see library.ParseTemplate);
	// null means standard.
	NamingTemplate         *string `json:"naming_template"`
	NamingTemplateNoSeries *string `json:"naming_template_noseries"`
	// NamingAuthor is how {author} and the standard author folder are written: "natural" (J. R. R.
	// Tolkien) or "sorted" (Tolkien, J. R. R.). It also is how the library shows author names.
	NamingAuthor string           `json:"naming_author"`
	Organise     *organise.Status `json:"organise,omitempty"` // only while an organise runs
	// Conversions counts the open conversion jobs of a managed library (the history page links to them).
	Conversions *conversionSummary `json:"conversions,omitempty"`
	// DuplicateCovers counts books with a duplicate cover (librarians and admins only) and carries the
	// progress of a running check or cleanup.
	DuplicateCovers *duplicateSummary `json:"duplicate_covers,omitempty"`
	LastScanAt      *string           `json:"last_scan_at"`
	SeriesCount     int               `json:"series_count"`
	BookCount       int               `json:"book_count"`
	// HasAuthors: some series or volume of the library has an author, so the authors view has something to show.
	HasAuthors bool           `json:"has_authors"`
	Scan       library.Status `json:"scan"`
}

// conversionSummary counts the jobs of a library that are failed or still to do.
type conversionSummary struct {
	Failed  int `json:"failed"`
	Queued  int `json:"queued"`
	Running int `json:"running"`
}

// fillConversions adds the conversion summary to the managed libraries, with one grouped query for all.
func (a *libraryAPI) fillConversions(ctx context.Context, libs []libraryJSON) error {
	managed := false
	for _, l := range libs {
		managed = managed || l.Mode == "managed"
	}
	if !managed {
		return nil
	}
	rows, err := a.db.QueryContext(ctx, `SELECT library_id, status, COUNT(*) FROM conversions
		WHERE status IN ('failed', 'queued', 'running') GROUP BY library_id, status`)
	if err != nil {
		return err
	}
	defer rows.Close()
	by := map[int64]*conversionSummary{}
	for rows.Next() {
		var id int64
		var st string
		var n int
		if err := rows.Scan(&id, &st, &n); err != nil {
			return err
		}
		c := by[id]
		if c == nil {
			c = &conversionSummary{}
			by[id] = c
		}
		switch st {
		case "failed":
			c.Failed = n
		case "queued":
			c.Queued = n
		case "running":
			c.Running = n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range libs {
		if libs[i].Mode != "managed" {
			continue
		}
		c := by[libs[i].ID]
		if c == nil {
			c = &conversionSummary{}
		}
		libs[i].Conversions = c
	}
	return nil
}

// librarySelect returns the query for the libraries u may see, with counts of what u may see in
// them, followed by "WHERE <visible>"; callers append "AND ..." conditions.
func librarySelect(u *auth.User) (string, []any) {
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	lv, largs := libraryVisible(u, "l.id")
	q := `
	SELECT l.id, l.name, l.root_path, l.kind, l.mode, l.target_format, l.last_scan_at, l.writeback,
	       l.convert_pdf, l.originals_keep_days, l.naming_template, l.naming_template_noseries,
	       l.naming_author,
	       (SELECT COUNT(*) FROM series s WHERE s.library_id = l.id AND ` + sv + `),
	       (SELECT COUNT(*) FROM books b WHERE b.library_id = l.id AND ` + bv + `),
	       EXISTS (SELECT 1 FROM book_authors ba JOIN books b2 ON b2.id = ba.book_id WHERE b2.library_id = l.id)
	         OR EXISTS (SELECT 1 FROM series s2 WHERE s2.library_id = l.id AND s2.author_id IS NOT NULL)
	         OR EXISTS (SELECT 1 FROM series_authors sa JOIN series s3 ON s3.id = sa.series_id WHERE s3.library_id = l.id)
	FROM libraries l WHERE ` + lv
	return q, append(append(sargs, bargs...), largs...)
}

func (a *libraryAPI) scanLibrary(u *auth.User, row interface{ Scan(...any) error }) (libraryJSON, error) {
	var l libraryJSON
	err := row.Scan(&l.ID, &l.Name, &l.RootPath, &l.Kind, &l.Mode, &l.TargetFormat, &l.LastScanAt, &l.Writeback,
		&l.ConvertPDF, &l.OriginalsKeepDays, &l.NamingTemplate, &l.NamingTemplateNoSeries, &l.NamingAuthor, &l.SeriesCount, &l.BookCount, &l.HasAuthors)
	if err == nil {
		l.Scan = a.scans.Status(l.ID)
		if a.organise != nil {
			if st := a.organise.Status(l.ID); st.Running {
				l.Organise = &st
			}
		}
	}
	if !u.IsAdmin() {
		l.RootPath = "" // server paths are none of a reader's business
	}
	return l, err
}

// fillPaths loads the folders of the libraries for admins; others never see server paths.
func (a *libraryAPI) fillPaths(ctx context.Context, u *auth.User, libs []libraryJSON) error {
	if !u.IsAdmin() {
		return nil
	}
	rows, err := a.db.QueryContext(ctx, `SELECT library_id, path FROM library_paths ORDER BY library_id, position, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byLib := map[int64][]string{}
	for rows.Next() {
		var id int64
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return err
		}
		byLib[id] = append(byLib[id], p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range libs {
		libs[i].Paths = byLib[libs[i].ID]
		if len(libs[i].Paths) == 0 && libs[i].RootPath != "" {
			libs[i].Paths = []string{libs[i].RootPath}
		}
	}
	return nil
}

// queryLibrary loads one library if u may see it.
func (a *libraryAPI) queryLibrary(r *http.Request, id int64) (libraryJSON, error) {
	u := currentUser(r)
	q, args := librarySelect(u)
	l, err := a.scanLibrary(u, a.db.QueryRowContext(r.Context(), q+` AND l.id = ?`, append(args, id)...))
	if err != nil {
		return l, err
	}
	one := []libraryJSON{l}
	if err := a.fillPaths(r.Context(), u, one); err != nil {
		return l, err
	}
	return one[0], nil
}

// canSeeLibrary answers 404 and returns false if the library does not exist for u.
func (a *libraryAPI) canSeeLibrary(w http.ResponseWriter, r *http.Request, id int64) bool {
	lv, args := libraryVisible(currentUser(r), "id")
	var n int
	err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM libraries WHERE id = ? AND `+lv,
		append([]any{id}, args...)...).Scan(&n)
	if err != nil {
		serverError(w, err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "library not found")
		return false
	}
	return true
}

func (a *libraryAPI) listLibraries(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q, args := librarySelect(u)
	rows, err := a.db.QueryContext(r.Context(), q+` ORDER BY l.name COLLATE NOCASE`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []libraryJSON{}
	for rows.Next() {
		l, err := a.scanLibrary(u, rows)
		if err != nil {
			serverError(w, err)
			return
		}
		out = append(out, l)
	}
	rows.Close()
	if err := a.fillPaths(r.Context(), u, out); err != nil {
		serverError(w, err)
		return
	}
	if err := a.fillConversions(r.Context(), out); err != nil {
		serverError(w, err)
		return
	}
	if err := a.fillDuplicates(r.Context(), u, out); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *libraryAPI) getLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	l, err := a.queryLibrary(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// maxKeepDays caps originals_keep_days (ten years).
const maxKeepDays = 3650

// validateKeepDays checks originals_keep_days: -1 (keep for ever), 0 (delete at once) or a number of days.
func validateKeepDays(n int) string {
	if n < -1 || n > maxKeepDays {
		return fmt.Sprintf("originals_keep_days must be -1 (keep for ever), 0 (delete at once) or up to %d days", maxKeepDays)
	}
	return ""
}

// validateTargetFormat checks the conversion target against the kind of the library ("" is fine).
func validateTargetFormat(kind, format string) string {
	switch {
	case format == "":
		return ""
	case kind == "book" && (format == "epub" || format == "kepub"):
		return ""
	case kind != "book" && format == "cbz":
		return ""
	case kind == "book":
		return "target_format must be epub or kepub for book libraries"
	}
	return "target_format must be cbz for manga and comic libraries"
}

// nullIfEmpty stores "" as NULL.
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// normalizeNaming validates the naming templates of a request (nil: not sent) and returns them in
// canonical form; "" means standard. It answers 400 and returns false if one is invalid.
func normalizeNaming(w http.ResponseWriter, in ...*string) ([2]string, bool) {
	var out [2]string
	fields := [2]string{"naming_template", "naming_template_noseries"}
	for i, p := range in {
		if p == nil {
			continue
		}
		norm := library.NormalizeTemplate
		if i == 1 {
			norm = library.NormalizeNoSeriesTemplate
		}
		n, err := norm(*p)
		if err != nil {
			writeError(w, http.StatusBadRequest, fields[i]+": "+err.Error())
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// validAuthorOrder checks the naming_author of a request (nil: not sent). It answers 400 and returns
// false if the value is unknown.
func validAuthorOrder(w http.ResponseWriter, in *string) bool {
	if in != nil && *in != library.AuthorNatural && *in != library.AuthorSorted {
		writeError(w, http.StatusBadRequest, "naming_author must be natural or sorted")
		return false
	}
	return true
}

// checkPaths validates the folders of a library and returns them cleaned. self is the library being
// changed (0 when it is created); its own current folders do not count as overlapping. On failure it
// returns the HTTP status and message to answer with.
func (a *libraryAPI) checkPaths(ctx context.Context, in []string, self int64) ([]string, int, string) {
	if len(in) == 0 {
		return nil, http.StatusBadRequest, "at least one folder is required"
	}
	paths := make([]string, 0, len(in))
	for _, p := range in {
		if !filepath.IsAbs(p) || hasParentElement(p) {
			return nil, http.StatusBadRequest, "folders must be absolute paths"
		}
		p = filepath.Clean(p)
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return nil, http.StatusBadRequest, fmt.Sprintf("%s is not a folder the server can read", p)
		}
		if _, err := os.ReadDir(p); err != nil {
			return nil, http.StatusBadRequest, fmt.Sprintf("%s is not a folder the server can read", p)
		}
		for _, q := range paths {
			if pathsOverlap(p, q) {
				return nil, http.StatusBadRequest, fmt.Sprintf("folders %s and %s overlap", q, p)
			}
		}
		paths = append(paths, p)
	}
	// Nested libraries would list the same files twice.
	rows, err := a.db.QueryContext(ctx, `
		SELECT id, name, path FROM (
			SELECT l.id, l.name, p.path FROM library_paths p JOIN libraries l ON l.id = p.library_id
			UNION
			SELECT id, name, root_path FROM libraries)`)
	if err != nil {
		return nil, http.StatusInternalServerError, "internal error"
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, other string
		if rows.Scan(&id, &name, &other) != nil || id == self {
			continue
		}
		for _, p := range paths {
			if pathsOverlap(p, other) {
				return nil, http.StatusConflict, fmt.Sprintf("folder overlaps with library %q", name)
			}
		}
	}
	return paths, 0, ""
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

func (a *libraryAPI) createLibrary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string   `json:"name"`
		RootPath     string   `json:"root_path"` // legacy: a single folder
		Paths        []string `json:"paths"`
		Kind         string   `json:"kind"`
		Mode         string   `json:"mode"`
		TargetFormat string   `json:"target_format"`
		Writeback    *bool    `json:"writeback"`           // default true; only used by managed libraries
		ConvertPDF   *bool    `json:"convert_pdf"`         // default false
		KeepDays     *int     `json:"originals_keep_days"` // default 30
		Naming       *string  `json:"naming_template"`
		NamingNoSer  *string  `json:"naming_template_noseries"`
		NamingAuthor *string  `json:"naming_author"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.TargetFormat = strings.ToLower(strings.TrimSpace(in.TargetFormat))
	if in.Mode == "" {
		in.Mode = "readonly"
	}
	if len(in.Paths) == 0 && in.RootPath != "" {
		in.Paths = []string{in.RootPath}
	}
	switch {
	case in.Name == "":
		writeError(w, http.StatusBadRequest, "name is required")
		return
	case in.Kind != "book" && in.Kind != "manga" && in.Kind != "comic":
		writeError(w, http.StatusBadRequest, "kind must be book, manga or comic")
		return
	case in.Mode != "readonly" && in.Mode != "managed":
		writeError(w, http.StatusBadRequest, "mode must be readonly or managed")
		return
	}
	if msg := validateTargetFormat(in.Kind, in.TargetFormat); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	keepDays := 30
	if in.KeepDays != nil {
		if msg := validateKeepDays(*in.KeepDays); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		keepDays = *in.KeepDays
	}
	naming, ok := normalizeNaming(w, in.Naming, in.NamingNoSer)
	if !ok {
		return
	}
	if !validAuthorOrder(w, in.NamingAuthor) {
		return
	}
	authorOrder := library.AuthorNatural
	if in.NamingAuthor != nil {
		authorOrder = *in.NamingAuthor
	}
	paths, status, msg := a.checkPaths(r.Context(), in.Paths, 0)
	if status != 0 {
		writeError(w, status, msg)
		return
	}

	var target any
	if in.TargetFormat != "" {
		target = in.TargetFormat
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	writeback := in.Writeback == nil || *in.Writeback
	var id int64
	err = tx.QueryRowContext(r.Context(),
		`INSERT INTO libraries (name, root_path, kind, mode, target_format, writeback, convert_pdf, originals_keep_days,
		                        naming_template, naming_template_noseries, naming_author)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		in.Name, paths[0], in.Kind, in.Mode, target, writeback, in.ConvertPDF != nil && *in.ConvertPDF, keepDays,
		nullIfEmpty(naming[0]), nullIfEmpty(naming[1]), authorOrder).Scan(&id)
	if err == nil {
		err = setPaths(r.Context(), tx, id, paths)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.scans.Start(id, false); err != nil {
		serverError(w, err)
		return
	}
	l, err := a.queryLibrary(r, id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

// updateLibrary changes settings of a library. All fields are optional; the kind may only be sent
// unchanged. Changing the folders starts a scan.
func (a *libraryAPI) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name         *string   `json:"name"`
		Kind         *string   `json:"kind"`
		Mode         *string   `json:"mode"`
		Paths        *[]string `json:"paths"`
		TargetFormat *string   `json:"target_format"`
		Writeback    *bool     `json:"writeback"`
		ConvertPDF   *bool     `json:"convert_pdf"`
		KeepDays     *int      `json:"originals_keep_days"`
		Naming       *string   `json:"naming_template"`
		NamingNoSer  *string   `json:"naming_template_noseries"`
		NamingAuthor *string   `json:"naming_author"`
	}
	if !decode(w, r, &in) {
		return
	}
	naming, ok := normalizeNaming(w, in.Naming, in.NamingNoSer)
	if !ok {
		return
	}
	if !validAuthorOrder(w, in.NamingAuthor) {
		return
	}
	if in.KeepDays != nil {
		if msg := validateKeepDays(*in.KeepDays); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	ctx := r.Context()
	var kind, mode string
	var target sql.NullString
	err := a.db.QueryRowContext(ctx, `SELECT kind, mode, target_format FROM libraries WHERE id = ?`, id).Scan(&kind, &mode, &target)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if in.Kind != nil && *in.Kind != kind {
		writeError(w, http.StatusBadRequest, "kind cannot be changed")
		return
	}
	var name string
	if in.Name != nil {
		if name = strings.TrimSpace(*in.Name); name == "" {
			writeError(w, http.StatusBadRequest, "name is required")
			return
		}
	}
	if in.Mode != nil {
		if *in.Mode != "readonly" && *in.Mode != "managed" {
			writeError(w, http.StatusBadRequest, "mode must be readonly or managed")
			return
		}
		mode = *in.Mode
	}
	var format string
	if in.TargetFormat != nil {
		format = strings.ToLower(strings.TrimSpace(*in.TargetFormat))
		if msg := validateTargetFormat(kind, format); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	var paths []string
	pathsChanged := false
	if in.Paths != nil {
		var status int
		var msg string
		if paths, status, msg = a.checkPaths(ctx, *in.Paths, id); status != 0 {
			writeError(w, status, msg)
			return
		}
		old, err := a.libraryPaths(ctx, id)
		if err != nil {
			serverError(w, err)
			return
		}
		if pathsChanged = !slices.Equal(old, paths); pathsChanged && a.scans.Status(id).Running {
			writeError(w, http.StatusConflict, library.ErrScanRunning.Error())
			return
		}
	}

	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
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
	if in.NamingNoSer != nil {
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
		serverError(w, err)
		return
	}
	if pathsChanged {
		if err := a.scans.Start(id, false); err != nil && !errors.Is(err, library.ErrScanRunning) {
			serverError(w, err)
			return
		}
	}
	l, err := a.queryLibrary(r, id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// libraryPaths returns the folders of a library in order.
func (a *libraryAPI) libraryPaths(ctx context.Context, id int64) ([]string, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func pathsOverlap(a, b string) bool {
	a, b = filepath.Clean(a)+string(filepath.Separator), filepath.Clean(b)+string(filepath.Separator)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (a *libraryAPI) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if a.scans.Status(id).Running {
		writeError(w, http.StatusConflict, library.ErrScanRunning.Error())
		return
	}
	bookIDs, _ := a.ids(r, `SELECT id FROM books WHERE library_id = ?`, id)
	seriesIDs, _ := a.ids(r, `SELECT id FROM series WHERE library_id = ?`, id)
	res, err := a.db.ExecContext(r.Context(), `DELETE FROM libraries WHERE id = ?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	_, _ = a.db.ExecContext(r.Context(), `DELETE FROM library_sort WHERE scope = ?`, strconv.FormatInt(id, 10))
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	// Only Tsundoku's own data goes; the files in the library folder are never touched here.
	for _, b := range bookIDs {
		os.Remove(library.BookCoverPath(a.dataDir, b))
		os.Remove(library.BookOriginalCoverPath(a.dataDir, b))
	}
	for _, s := range seriesIDs {
		os.Remove(library.SeriesCoverPath(a.dataDir, s))
		os.Remove(library.SeriesBannerPath(a.dataDir, s))
	}
	_, _ = a.db.ExecContext(r.Context(), library.OrphanAuthorsSQL)
	w.WriteHeader(http.StatusNoContent)
}

func (a *libraryAPI) ids(r *http.Request, q string, args ...any) ([]int64, error) {
	rows, err := a.db.QueryContext(r.Context(), q, args...)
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
