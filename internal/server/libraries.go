package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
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
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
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

func (a *libraryAPI) startScan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	switch err := a.scans.Start(id, force); {
	case errors.Is(err, library.ErrLibraryNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, library.ErrScanRunning):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusAccepted, a.scans.Status(id))
	}
}

func (a *libraryAPI) scanStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	writeJSON(w, http.StatusOK, a.scans.Status(id))
}

// visibleSeriesLibrary returns the path's series and its library, or answers 404 if the user cannot see it.
func (a *libraryAPI) visibleSeriesLibrary(w http.ResponseWriter, r *http.Request) (seriesID, libID int64, ok bool) {
	seriesID, ok = pathID(w, r)
	if !ok {
		return 0, 0, false
	}
	sv, sargs := seriesVisible(currentUser(r))
	err := a.db.QueryRowContext(r.Context(), `SELECT s.library_id FROM series s WHERE s.id = ? AND `+sv,
		append([]any{seriesID}, sargs...)...).Scan(&libID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return 0, 0, false
	}
	if err != nil {
		serverError(w, err)
		return 0, 0, false
	}
	return seriesID, libID, true
}

// startSeriesScan checks the folders of one series for new files. Asking again while it runs changes nothing.
func (a *libraryAPI) startSeriesScan(w http.ResponseWriter, r *http.Request) {
	id, libID, ok := a.visibleSeriesLibrary(w, r)
	if !ok {
		return
	}
	switch err := a.scans.StartSeries(libID, id); {
	case errors.Is(err, library.ErrLibraryNotFound), errors.Is(err, library.ErrSeriesNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil && !errors.Is(err, library.ErrScanRunning):
		serverError(w, err)
	default:
		writeJSON(w, http.StatusAccepted, a.scans.SeriesStatus(id))
	}
}

func (a *libraryAPI) seriesScanStatus(w http.ResponseWriter, r *http.Request) {
	id, _, ok := a.visibleSeriesLibrary(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, a.scans.SeriesStatus(id))
}

type seriesJSON struct {
	ID               int64   `json:"id"`
	LibraryID        int64   `json:"library_id"`
	Title            string  `json:"title"`
	SortTitle        *string `json:"sort_title"`
	Author           *string `json:"author"`    // as the library writes author names (naming_author)
	AuthorID         *int64  `json:"author_id"` // the author the series is filed under; its name links to the author page
	Year             *int    `json:"year"`
	Publisher        *string `json:"publisher"`
	Status           *string `json:"status"`
	Language         *string `json:"language"`
	ReadingDirection *string `json:"reading_direction"`
	AgeRating        *string `json:"age_rating"`
	TotalVolumes     *int    `json:"total_volumes"`
	Summary          *string `json:"summary,omitempty"`
	BookCount        int     `json:"book_count"`
	LibraryKind      string  `json:"library_kind"` // book, manga or comic
	CoverURL         string  `json:"cover_url"`
	// VolumeCovers are the cover URLs of all volumes by volume number (the colour spines' marks; the hover fan uses
	// the first FAN_MAX); "" where a volume has no cover. Only set in series lists.
	VolumeCovers []string `json:"volume_covers,omitempty"`
	// VolumeColors are the cover colours ("#rrggbb", "" if unknown) of all volumes by volume number (one spine each).
	VolumeColors []string `json:"volume_colors,omitempty"`
	// VolumeTitles are the titles of all volumes ("" where a volume has none),
	// for the colour spines.
	VolumeTitles []string `json:"volume_titles,omitempty"`
	// VolumeProgress is the current user's progress (0..1, 1 when completed) in all volumes, in the order of
	// VolumeCovers; absent when the user has none in the series.
	VolumeProgress []float64 `json:"volume_progress,omitempty"`
	// Banner is the version (Unix time) of the series picture, 0 if the series has none. The picture is
	// GET /series/{id}/banner?v=<banner>.
	Banner int64 `json:"banner"`
	// BannerSource says where the picture comes from: "upload", "file" (picture file in the folder), a provider ID
	// ("anilist", "kitsu"), "generated" (cut from a cover) or "" (none).
	BannerSource string `json:"banner_source"`
	// BannerFocus is where the motif of the picture is, [x, y] as fractions (0..1) of its width and height, and
	// BannerAspect its width / height; both are absent while not worked out. The shelf crops the picture around it.
	BannerFocus  []float64 `json:"banner_focus,omitempty"`
	BannerAspect float64   `json:"banner_aspect,omitempty"`
	Genres       []string  `json:"genres,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	// OneShot is the only volume of a one-shot (see library.IsOneShot). Only set in shelf lists, where such a series
	// is shown like a standalone volume.
	OneShot *bookJSON `json:"one_shot,omitempty"`
}

const seriesSelect = `
	SELECT s.id, s.library_id, s.title, s.sort_title, a.name, s.year, s.publisher, s.status, s.language,
	       s.reading_direction, s.age_rating, s.total_volumes, s.summary,
	       (SELECT COUNT(*) FROM books b WHERE b.series_id = s.id), s.banner_version, s.banner_source,
	       s.banner_focus_x, s.banner_focus_y, s.banner_aspect,
	       (SELECT sl.kind FROM libraries sl WHERE sl.id = s.library_id), s.author_id,
	       a.sort_name, (SELECT sl.naming_author FROM libraries sl WHERE sl.id = s.library_id)
	FROM series s LEFT JOIN authors a ON a.id = s.author_id`

func scanSeries(row interface{ Scan(...any) error }) (seriesJSON, error) {
	var s seriesJSON
	var fx, fy, fa sql.NullFloat64
	var authorSort, order sql.NullString
	err := row.Scan(&s.ID, &s.LibraryID, &s.Title, &s.SortTitle, &s.Author, &s.Year, &s.Publisher,
		&s.Status, &s.Language, &s.ReadingDirection, &s.AgeRating, &s.TotalVolumes, &s.Summary, &s.BookCount, &s.Banner, &s.BannerSource,
		&fx, &fy, &fa, &s.LibraryKind, &s.AuthorID, &authorSort, &order)
	if s.Author != nil {
		// The author is shown the way the library of the series writes names.
		d := library.AuthorName(*s.Author, authorSort.String, order.String)
		s.Author = &d
	}
	if fx.Valid && fy.Valid && fa.Valid && fa.Float64 > 0 && s.Banner > 0 {
		s.BannerFocus = []float64{math.Round(fx.Float64*1000) / 1000, math.Round(fy.Float64*1000) / 1000}
		s.BannerAspect = math.Round(fa.Float64*1000) / 1000
	}
	s.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", s.ID)
	return s, err
}

// volumeCover is the cover URL, colour, title and the current user's progress of one volume of a series.
type volumeCover struct {
	url, color, title string
	percent           float64
}

// volumeCovers returns cover, colour, title and progress of every volume of the given series, in volume order, in one query (the
// cost follows the page size, not the library size).
func (a *libraryAPI) volumeCovers(r *http.Request, ids []int64) (map[int64][]volumeCover, error) {
	if len(ids) == 0 {
		return map[int64][]volumeCover{}, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return a.volumeCoversWhere(r, `b.series_id IN (`+marks+`)`, args)
}

// libraryVolumeCovers is volumeCovers for every series of a library in one query (the no-limit list), which stays
// below SQLite's variable limit however many series there are. It runs on idx_books_library.
func (a *libraryAPI) libraryVolumeCovers(r *http.Request, libraryID int64) (map[int64][]volumeCover, error) {
	return a.volumeCoversWhere(r, `b.library_id = ? AND b.series_id IS NOT NULL`, []any{libraryID})
}

func (a *libraryAPI) volumeCoversWhere(r *http.Request, cond string, condArgs []any) (map[int64][]volumeCover, error) {
	out := map[int64][]volumeCover{}
	bv, bargs := bookVisible(currentUser(r))
	// The user of the join comes first: it stands before the WHERE clause.
	args := append(append([]any{currentUser(r).ID}, condArgs...), bargs...)
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT b.series_id, b.id, b.has_cover, COALESCE(b.cover_color, ''), b.title, `+unixUpdated+`,
		       CASE WHEN rp.completed = 1 THEN 1 ELSE COALESCE(rp.percent, 0) END
		FROM books b LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE `+cond+` AND `+bv+`
		ORDER BY b.series_id, b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid, bid, version int64
		var has bool
		var color, title string
		var percent float64
		if err := rows.Scan(&sid, &bid, &has, &color, &title, &version, &percent); err != nil {
			return nil, err
		}
		u := ""
		if has {
			u = bookCoverURL(bid, version)
		}
		out[sid] = append(out[sid], volumeCover{u, color, title, percent})
	}
	return out, rows.Err()
}

func (s *seriesJSON) setVolumeCovers(list []volumeCover) {
	for _, c := range list {
		s.VolumeCovers = append(s.VolumeCovers, c.url)
		s.VolumeColors = append(s.VolumeColors, c.color)
		// The volume's own title, also where it equals the series title (the first book of many book series).
		s.VolumeTitles = append(s.VolumeTitles, strings.TrimSpace(c.title))
	}
	if slices.ContainsFunc(list, func(c volumeCover) bool { return c.percent > 0 }) {
		for _, c := range list {
			s.VolumeProgress = append(s.VolumeProgress, c.percent)
		}
	}
}

func (a *libraryAPI) listSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	limit, offset := paging(r)
	sv, sargs := seriesVisible(currentUser(r))
	rows, err := a.db.QueryContext(r.Context(), seriesSelect+`
		WHERE s.library_id = ? AND `+sv+`
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id
		LIMIT ? OFFSET ?`, append(append([]any{id}, sargs...), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []seriesJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			serverError(w, err)
			return
		}
		s.Summary = nil // keep list responses small
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()
	var covers map[int64][]volumeCover
	if wantsAll(r) {
		covers, err = a.libraryVolumeCovers(r, id)
	} else {
		ids := make([]int64, len(out))
		for i, s := range out {
			ids[i] = s.ID
		}
		covers, err = a.volumeCovers(r, ids)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	for i := range out {
		out[i].setVolumeCovers(covers[out[i].ID])
	}
	var total int
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.library_id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&total)
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": out})
}

type bookJSON struct {
	ID        int64    `json:"id"`
	LibraryID int64    `json:"library_id"`
	SeriesID  *int64   `json:"series_id"`
	Title     string   `json:"title"`
	Number    *float64 `json:"number"`
	Format    string   `json:"format"`
	PageCount *int     `json:"page_count"`
	// PageCountEstimated: page_count is an estimate, the e-book has no fixed pages.
	PageCountEstimated bool    `json:"page_count_estimated"`
	SizeBytes          int64   `json:"size_bytes"`
	Year               *int    `json:"year"`
	ReleaseDate        *string `json:"release_date"`
	Publisher          *string `json:"publisher"`
	Language           *string `json:"language"`
	ISBN               *string `json:"isbn"`
	Summary            *string `json:"summary,omitempty"`
	Path               string  `json:"path,omitempty"` // librarians and admins only
	ScanError          *string `json:"scan_error,omitempty"`
	CoverURL           string  `json:"cover_url"`
	// CoverColor is the dominant colour of the cover as "#rrggbb"; "" if there is no cover or no colour yet.
	CoverColor  string       `json:"cover_color"`
	Authors     []authorJSON `json:"authors"`
	SeriesTitle *string      `json:"series_title"` // null for standalone books
	// AgeRating and Genres are only set by GET /books/{id}; books have no genres of their own, so these are the series' ones.
	AgeRating   *string  `json:"age_rating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	LibraryKind string   `json:"library_kind"` // book, manga or comic
	// Progress is only set by /books/continue.
	Progress *progressJSON `json:"progress,omitempty"`
}

// progressJSON is the current user's reading progress in a book.
type progressJSON struct {
	Percent   float64 `json:"percent"` // 0..1, as stored in read_progress.percent
	UpdatedAt string  `json:"updated_at"`
}

type authorJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// DisplayName is the name as the library of the book writes author names (naming_author); Name is the stored one.
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

// unixUpdated is books.updated_at in unix seconds: the version of a book's cover URL (see bookCoverURL).
const unixUpdated = `COALESCE(CAST(strftime('%s', b.updated_at) AS INTEGER), 0)`

// bookCoverURL is the URL of a book's cover, versioned with the book's updated_at in unix seconds. Cover changes bump
// updated_at, and a book that reuses the id of a deleted one has a different one, so a browser or service worker
// never shows the old cover of an id. The handler ignores the query.
func bookCoverURL(id, version int64) string {
	return fmt.Sprintf("/api/v1/books/%d/cover?v=%d", id, version)
}

const bookSelect = `
	SELECT b.id, b.library_id, b.series_id, b.title, b.number, b.format, b.page_count, b.size_bytes, b.year,
	       b.release_date, b.publisher, b.language, b.isbn, b.summary, b.path, b.scan_error,
	       sr.title, lb.kind, COALESCE(b.cover_color, ''), ` + unixUpdated + `,
	       COALESCE(b.page_count_source, '') = 'estimate'
	FROM books b
	LEFT JOIN series sr ON sr.id = b.series_id
	JOIN libraries lb ON lb.id = b.library_id`

func scanBook(u *auth.User, row interface{ Scan(...any) error }) (bookJSON, error) {
	var b bookJSON
	var version int64
	err := row.Scan(&b.ID, &b.LibraryID, &b.SeriesID, &b.Title, &b.Number, &b.Format, &b.PageCount,
		&b.SizeBytes, &b.Year, &b.ReleaseDate, &b.Publisher, &b.Language, &b.ISBN, &b.Summary, &b.Path,
		&b.ScanError, &b.SeriesTitle, &b.LibraryKind, &b.CoverColor, &version, &b.PageCountEstimated)
	b.CoverURL = bookCoverURL(b.ID, version)
	if !u.Role.AtLeast(auth.RoleLibrarian) {
		b.Path = ""
	}
	b.Authors = []authorJSON{}
	return b, err
}

func (a *libraryAPI) authorsOf(r *http.Request, books []bookJSON) error {
	idx := map[int64]int{}
	for i, b := range books {
		idx[b.ID] = i
	}
	// In chunks, so a list of thousands of books stays below SQLite's variable limit.
	const chunk = 500
	for start := 0; start < len(books); start += chunk {
		part := books[start:min(start+chunk, len(books))]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for i, b := range part {
			args[i] = b.ID
		}
		rows, err := a.db.QueryContext(r.Context(), `
		SELECT ba.book_id, a.id, a.name, ba.role, a.sort_name, (SELECT l.naming_author FROM books b JOIN libraries l ON l.id = b.library_id WHERE b.id = ba.book_id)
		FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id IN (`+ph+`) ORDER BY ba.rowid`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bookID int64
			var au authorJSON
			var sort, order sql.NullString
			if err := rows.Scan(&bookID, &au.ID, &au.Name, &au.Role, &sort, &order); err != nil {
				rows.Close()
				return err
			}
			au.DisplayName = library.AuthorName(au.Name, sort.String, order.String)
			i := idx[bookID]
			books[i].Authors = append(books[i].Authors, au)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *libraryAPI) getSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if rows, err := a.db.QueryContext(r.Context(), `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY value`, id); err == nil {
		for rows.Next() {
			var kind, v string
			if rows.Scan(&kind, &v) == nil {
				if kind == "genre" {
					s.Genres = append(s.Genres, v)
				} else {
					s.Tags = append(s.Tags, v)
				}
			}
		}
		rows.Close()
	}

	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(r.Context(), bookSelect+`
		WHERE b.series_id = ? AND `+bv+` ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE`,
		append([]any{id}, bargs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(u, rows)
		if err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		b.Summary = nil
		books = append(books, b)
	}
	rows.Close()
	if err := a.authorsOf(r, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": s, "books": books})
}

// putSeriesRead marks every visible book of a series as read or unread for the current user in one
// transaction and answers {"changed": n}. Unread keeps zeroed rows (see readerAPI.putRead).
func (a *libraryAPI) putSeriesRead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Read *bool `json:"read"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Read == nil {
		writeError(w, http.StatusBadRequest, "read must be true or false")
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	var one int
	err := a.db.QueryRowContext(r.Context(), `SELECT 1 FROM series s WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	bv, bargs := bookVisible(u)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	// What the write below is about to change, for the client's undo (PUT /progress/restore).
	previous, err := seriesStates(r.Context(), tx, u, id, *in.Read)
	if err != nil {
		serverError(w, err)
		return
	}
	var res sql.Result
	if *in.Read {
		res, err = tx.ExecContext(r.Context(), `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
			SELECT ?, b.id, '', 1, 1, datetime('now') FROM books b WHERE b.series_id = ? AND `+bv+`
			ON CONFLICT (user_id, book_id) DO UPDATE SET percent = 1, completed = 1, updated_at = excluded.updated_at
			WHERE read_progress.completed = 0 OR read_progress.percent < 1`, append([]any{u.ID, id}, bargs...)...)
	} else {
		res, err = tx.ExecContext(r.Context(), `UPDATE read_progress SET locator = '', percent = 0, completed = 0,
			updated_at = datetime('now') WHERE user_id = ? AND (percent <> 0 OR completed <> 0)
			AND book_id IN (SELECT b.id FROM books b WHERE b.series_id = ? AND `+bv+`)`,
			append([]any{u.ID, id}, bargs...)...)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": n, "previous": previous})
}

// seriesStates returns the state of the volumes of a series that marking it read (or unread) will change. The
// conditions mirror the writes of putSeriesRead; a volume without a row has locator "" and percent 0.
func seriesStates(ctx context.Context, tx *sql.Tx, u *auth.User, seriesID int64, read bool) ([]progressState, error) {
	bv, bargs := bookVisible(u)
	cond := `(rp.percent <> 0 OR rp.completed <> 0)`
	if read {
		cond = `(COALESCE(rp.completed, 0) = 0 OR rp.percent < 1)`
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT b.id, COALESCE(rp.locator, ''), COALESCE(rp.percent, 0), COALESCE(rp.completed, 0)
		FROM books b LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE b.series_id = ? AND `+bv+` AND `+cond+` ORDER BY b.id`, append([]any{u.ID, seriesID}, bargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []progressState{}
	for rows.Next() {
		var p progressState
		if err := rows.Scan(&p.BookID, &p.Locator, &p.Percent, &p.Completed); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// queryBooks runs bookSelect with extra joins/conditions and returns the books with authors.
// tail follows the select (joins, WHERE, ORDER BY, LIMIT).
func (a *libraryAPI) queryBooks(r *http.Request, tail string, args []any) ([]bookJSON, error) {
	u := currentUser(r)
	rows, err := a.db.QueryContext(r.Context(), bookSelect+tail, args...)
	if err != nil {
		return nil, err
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(u, rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		b.Summary = nil
		books = append(books, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return books, a.authorsOf(r, books)
}

// listBooks lists the books of a library; standalone=1 limits it to books outside any series.
func (a *libraryAPI) listBooks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	limit, offset := paging(r)
	bv, bargs := bookVisible(currentUser(r))
	cond := ` WHERE b.library_id = ? AND ` + bv
	if r.URL.Query().Get("standalone") == "1" {
		cond += ` AND b.series_id IS NULL`
	}
	args := append([]any{id}, bargs...)
	books, err := a.queryBooks(r, cond+` ORDER BY b.title COLLATE NOCASE, b.id LIMIT ? OFFSET ?`,
		append(append([]any{}, args...), limit, offset))
	if err != nil {
		serverError(w, err)
		return
	}
	var total int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b`+cond, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": books})
}

// limitParam reads ?limit= with a default and a maximum of 50.
func limitParam(r *http.Request, def int) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 {
		return def
	}
	return min(n, 50)
}

// recentBooks lists the newest books across all libraries the user may see.
func (a *libraryAPI) recentBooks(w http.ResponseWriter, r *http.Request) {
	bv, bargs := bookVisible(currentUser(r))
	books, err := a.queryBooks(r, ` WHERE `+bv+` ORDER BY b.created_at DESC, b.id DESC LIMIT ?`,
		append(bargs, limitParam(r, 12)))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// continueBooks lists the books the user has started but not finished, most recently read first.
// read_progress.percent is a fraction from 0 to 1.
func (a *libraryAPI) continueBooks(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	books, err := a.queryBooks(r, ` JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE rp.completed = 0 AND rp.percent > 0 AND `+bv+` ORDER BY rp.updated_at DESC, b.id DESC LIMIT ?`,
		append(append([]any{u.ID}, bargs...), limitParam(r, 6)))
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// attachProgress fills in the user's reading progress of the given books.
func (a *libraryAPI) attachProgress(r *http.Request, userID int64, books []bookJSON) error {
	if len(books) == 0 {
		return nil
	}
	idx := map[int64]*bookJSON{}
	ph := make([]string, len(books))
	args := []any{userID}
	for i := range books {
		idx[books[i].ID] = &books[i]
		ph[i] = "?"
		args = append(args, books[i].ID)
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT book_id, percent, updated_at FROM read_progress
		WHERE user_id = ? AND book_id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p progressJSON
		if err := rows.Scan(&id, &p.Percent, &p.UpdatedAt); err != nil {
			return err
		}
		idx[id].Progress = &p
	}
	return rows.Err()
}

// newVolumes lists volumes that arrived in a series more than an hour after its earliest other
// volume, so the initial scan of a series does not count. Series the user is reading come first.
func (a *libraryAPI) newVolumes(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	books, err := a.queryBooks(r, ` WHERE b.series_id IS NOT NULL AND `+bv+` AND b.created_at > datetime(
			(SELECT MIN(o.created_at) FROM books o WHERE o.series_id = b.series_id AND o.id <> b.id), '+1 hour')
		ORDER BY EXISTS (SELECT 1 FROM read_progress rp JOIN books pb ON pb.id = rp.book_id
			WHERE rp.user_id = ? AND pb.series_id = b.series_id AND (rp.percent > 0 OR rp.completed = 1)) DESC, b.created_at DESC, b.id DESC LIMIT ?`,
		append(append([]any{}, bargs...), u.ID, limitParam(r, 5)))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// spotlight picks one unread book for the home page: the first volume of a series the user has
// not started, or a standalone book without progress. The pick is deterministic in ?seed=.
// It answers 204 when nothing qualifies.
func (a *libraryAPI) spotlight(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	seed, _ := strconv.ParseInt(r.URL.Query().Get("seed"), 10, 64)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	// Each candidate is a book id; series contribute their first visible volume (as in getSeries).
	cand := `
		SELECT fv AS id FROM (
			SELECT (SELECT b.id FROM books b WHERE b.series_id = s.id AND ` + bv + `
			        ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id LIMIT 1) AS fv
			FROM series s
			WHERE ` + sv + ` AND NOT EXISTS (
				SELECT 1 FROM read_progress rp JOIN books pb ON pb.id = rp.book_id
				WHERE rp.user_id = ? AND pb.series_id = s.id AND (rp.percent > 0 OR rp.completed = 1))
		) WHERE fv IS NOT NULL
		UNION ALL
		SELECT b.id FROM books b
		WHERE b.series_id IS NULL AND ` + bv + ` AND NOT EXISTS (
			SELECT 1 FROM read_progress rp WHERE rp.user_id = ? AND rp.book_id = b.id
				AND (rp.percent > 0 OR rp.completed = 1))`
	args := slices.Concat(bargs, sargs, []any{u.ID}, bargs, []any{u.ID})

	var n int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (`+cand+`)`, args...).Scan(&n); err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	off := ((seed % n) + n) % n
	var id int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT id FROM (`+cand+`) ORDER BY id LIMIT 1 OFFSET ?`,
		append(args, off)...).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent) // changed between the queries
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	b, err := scanBook(u, a.db.QueryRowContext(r.Context(), bookSelect+` WHERE b.id = ?`, id))
	if err == nil {
		books = append(books, b)
		err = a.authorsOf(r, books)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	var series *seriesJSON
	if books[0].SeriesID != nil {
		s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ?`, *books[0].SeriesID))
		if err != nil {
			serverError(w, err)
			return
		}
		series = &s
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": books[0], "series": series})
}

func (a *libraryAPI) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	b, err := scanBook(u, a.db.QueryRowContext(r.Context(), bookSelect+` WHERE b.id = ? AND `+bv,
		append([]any{id}, bargs...)...))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "book not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{b}
	if err := a.authorsOf(r, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.db.QueryRowContext(r.Context(), `SELECT age_rating FROM books WHERE id = ?`, id).Scan(&books[0].AgeRating); err != nil {
		serverError(w, err)
		return
	}
	if books[0].SeriesID != nil {
		rows, err := a.db.QueryContext(r.Context(), `SELECT value FROM series_tags WHERE series_id = ? AND kind = 'genre' ORDER BY value`, *books[0].SeriesID)
		if err != nil {
			serverError(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				serverError(w, err)
				return
			}
			books[0].Genres = append(books[0].Genres, g)
		}
		if err := rows.Err(); err != nil {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, books[0])
}

func (a *libraryAPI) bookCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	bv, bargs := bookVisible(currentUser(r))
	var n int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b WHERE b.id = ? AND `+bv,
		append([]any{id}, bargs...)...).Scan(&n); err != nil || n == 0 {
		http.NotFound(w, r)
		return
	}
	serveCover(w, r, library.BookCoverPath(a.dataDir, id))
}

// seriesCover serves cover.jpg from the series folder if there is one, else the cover of the
// first volume that has one.
func (a *libraryAPI) seriesCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	var n int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&n); err != nil || n == 0 {
		http.NotFound(w, r)
		return
	}
	p := library.SeriesCoverPath(a.dataDir, id)
	if _, err := os.Stat(p); err != nil {
		var bookID int64
		bv, bargs := bookVisible(u)
		err := a.db.QueryRowContext(r.Context(), `
			SELECT b.id FROM books b WHERE b.series_id = ? AND b.has_cover = 1 AND `+bv+`
			ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE LIMIT 1`,
			append([]any{id}, bargs...)...).Scan(&bookID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		p = library.BookCoverPath(a.dataDir, bookID)
	}
	serveCover(w, r, p)
}

// seriesBanner serves the series picture (banner.* / fanart.* from the series folder, or the one from AniList).
// 404 if the series has none, or the user cannot see it.
func (a *libraryAPI) seriesBanner(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sv, sargs := seriesVisible(currentUser(r))
	var version int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT s.banner_version FROM series s WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&version); err != nil || version == 0 {
		http.NotFound(w, r)
		return
	}
	serveCover(w, r, library.SeriesBannerPath(a.dataDir, id))
}

func serveCover(w http.ResponseWriter, r *http.Request, p string) {
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// Clients revalidate with If-Modified-Since, which ServeContent answers with 304.
	w.Header().Set("Cache-Control", "private, max-age=3600, stale-while-revalidate=86400")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

// wantsAll reports ?limit=all: the whole list in one response (the library shelves are virtualised in the client).
func wantsAll(r *http.Request) bool { return r.URL.Query().Get("limit") == "all" }

// paging reads ?limit= and ?offset=. limit=all gives -1, which SQLite takes as no limit (offset is then ignored).
func paging(r *http.Request) (limit, offset int) {
	if wantsAll(r) {
		return -1, 0
	}
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 100
	}
	return min(limit, 500), max(offset, 0)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// serverError logs err and answers 500 without details, which could reveal paths or SQL.
func serverError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "err", logsafe.String(err.Error()))
	writeError(w, http.StatusInternalServerError, "internal server error")
}

// itemJSON is an entry of a library shelf: a series bundle or a standalone volume.
type itemJSON struct {
	Type   string      `json:"type"` // "series" or "book"
	Series *seriesJSON `json:"series,omitempty"`
	Book   *bookJSON   `json:"book,omitempty"`
	key    string
	id     int64
	val    sortValue // what a sort other than title orders by
}

// itemKey is what the shelf sorts by: the sort title (leading articles moved to the end) without case.
func itemKey(title string, sortTitle *string) string {
	if sortTitle != nil && strings.TrimSpace(*sortTitle) != "" {
		return strings.ToLower(strings.TrimSpace(*sortTitle))
	}
	return strings.ToLower(strings.TrimSpace(library.SortTitle(title)))
}

// itemScope says which entries shelfItems builds: all of one library (libraryID), or every work of one author across
// the libraries the user may see (authorID). Exactly one is set.
type itemScope struct{ libraryID, authorID int64 }

// authorSeriesIDs selects the series an author is attached to: filed under them, credited on the series, or
// containing a volume they are credited on. It takes the author id three times.
const authorSeriesIDs = `
	SELECT id FROM series WHERE author_id = ?
	UNION SELECT series_id FROM series_authors WHERE author_id = ?
	UNION SELECT b2.series_id FROM book_authors ba2 JOIN books b2 ON b2.id = ba2.book_id WHERE ba2.author_id = ? AND b2.series_id IS NOT NULL`

// authorStandaloneIDs selects the standalone volumes an author is credited on. It takes the author id once.
const authorStandaloneIDs = `
	SELECT ba3.book_id FROM book_authors ba3 JOIN books b3 ON b3.id = ba3.book_id WHERE ba3.author_id = ? AND b3.series_id IS NULL`

// shelfItems builds the shelf entries of a scope: series (with the covers and colours of their first volumes and the
// picture version) and standalone volumes (with the reader's progress), mixed and sorted like a shelf. Only what the
// user may see; the caller checks access to the library itself.
func (a *libraryAPI) shelfItems(r *http.Request, sc itemScope) ([]itemJSON, error) {
	ctx := r.Context()
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	cond, cargs := `s.library_id = ?`, []any{sc.libraryID}
	if sc.authorID != 0 {
		cond, cargs = `s.id IN (`+authorSeriesIDs+`)`, []any{sc.authorID, sc.authorID, sc.authorID}
	}
	rows, err := a.db.QueryContext(ctx, seriesSelect+` WHERE `+cond+` AND `+sv, append(cargs, sargs...)...)
	if err != nil {
		return nil, err
	}
	items := []itemJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		s.Summary = nil
		items = append(items, itemJSON{Type: "series", Series: &s, key: itemKey(s.Title, s.SortTitle), id: s.ID})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var covers map[int64][]volumeCover
	if sc.authorID == 0 {
		covers, err = a.libraryVolumeCovers(r, sc.libraryID)
	} else {
		ids := make([]int64, len(items))
		for i, it := range items {
			ids[i] = it.id
		}
		covers, err = a.volumeCovers(r, ids)
	}
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Series.setVolumeCovers(covers[items[i].id])
	}

	if err := a.attachOneShots(r, items); err != nil {
		return nil, err
	}

	bv, bargs := bookVisible(u)
	bcond, bcargs := `b.library_id = ? AND b.series_id IS NULL`, []any{sc.libraryID}
	if sc.authorID != 0 {
		bcond, bcargs = `b.id IN (`+authorStandaloneIDs+`)`, []any{sc.authorID}
	}
	books, err := a.queryBooks(r, ` WHERE `+bcond+` AND `+bv, append(bcargs, bargs...))
	if err != nil {
		return nil, err
	}
	prog, err := a.standaloneProgress(r, u.ID, sc, books)
	if err != nil {
		return nil, err
	}
	for i := range books {
		b := &books[i]
		if p, ok := prog[b.ID]; ok {
			b.Progress = &p
		}
		items = append(items, itemJSON{Type: "book", Book: b, key: itemKey(b.Title, nil), id: b.ID})
	}
	sortItemsBy(items, sortTitle, orderAsc)
	return items, nil
}

// attachOneShots sets the volume of every series that is a one-shot (see library.IsOneShot), with the reader's
// progress, so the shelf can show it like a standalone volume. The file name is looked up for all candidates in
// chunks, to stay below SQLite's variable limit.
func (a *libraryAPI) attachOneShots(r *http.Request, items []itemJSON) error {
	var cand []int // indexes of series with a single book
	for i, it := range items {
		if it.Type == "series" && it.Series.BookCount == 1 {
			cand = append(cand, i)
		}
	}
	if len(cand) == 0 {
		return nil
	}
	u := currentUser(r)
	const chunk = 500
	oneShotOf := map[int64]int{} // book id -> item index
	for start := 0; start < len(cand); start += chunk {
		part := cand[start:min(start+chunk, len(cand))]
		args := make([]any, len(part))
		bySeries := map[int64]int{}
		for k, i := range part {
			args[k] = items[i].id
			bySeries[items[i].id] = i
		}
		rows, err := a.db.QueryContext(r.Context(), `SELECT id, series_id, path FROM books WHERE series_id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bid, sid int64
			var path string
			if err := rows.Scan(&bid, &sid, &path); err != nil {
				rows.Close()
				return err
			}
			i, ok := bySeries[sid]
			if !ok {
				continue
			}
			s := items[i].Series
			total := 0
			if s.TotalVolumes != nil {
				total = *s.TotalVolumes
			}
			stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if library.IsOneShot(s.BookCount, derefString(s.Status), total, stem, s.Title) {
				oneShotOf[bid] = i
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if len(oneShotOf) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(oneShotOf))
	for bid := range oneShotOf {
		ids = append(ids, bid)
	}
	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		args := make([]any, len(part))
		for k, id := range part {
			args[k] = id
		}
		bv, bargs := bookVisible(u)
		books, err := a.queryBooks(r, ` WHERE b.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`) AND `+bv,
			append(args, bargs...))
		if err != nil {
			return err
		}
		// An author scope makes standaloneProgress look the given books up by id, which is what is wanted here.
		prog, err := a.standaloneProgress(r, u.ID, itemScope{authorID: 1}, books)
		if err != nil {
			return err
		}
		for k := range books {
			b := &books[k]
			if p, ok := prog[b.ID]; ok {
				b.Progress = &p
			}
			items[oneShotOf[b.ID]].Series.OneShot = b
		}
	}
	return nil
}

// standaloneProgress returns the user's progress in the standalone volumes of a scope, by book id.
func (a *libraryAPI) standaloneProgress(r *http.Request, userID int64, sc itemScope, books []bookJSON) (map[int64]progressJSON, error) {
	prog := map[int64]progressJSON{}
	collect := func(rows *sql.Rows, err error) error {
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var bid int64
			var p progressJSON
			if err := rows.Scan(&bid, &p.Percent, &p.UpdatedAt); err != nil {
				return err
			}
			prog[bid] = p
		}
		return rows.Err()
	}
	if sc.authorID == 0 {
		err := collect(a.db.QueryContext(r.Context(), `
			SELECT rp.book_id, rp.percent, rp.updated_at FROM read_progress rp JOIN books b ON b.id = rp.book_id
			WHERE rp.user_id = ? AND b.library_id = ? AND b.series_id IS NULL`, userID, sc.libraryID))
		return prog, err
	}
	// An author's volumes are few; in chunks all the same, to stay below SQLite's variable limit.
	const chunk = 500
	for start := 0; start < len(books); start += chunk {
		part := books[start:min(start+chunk, len(books))]
		args := []any{userID}
		for _, b := range part {
			args = append(args, b.ID)
		}
		err := collect(a.db.QueryContext(r.Context(), `
			SELECT book_id, percent, updated_at FROM read_progress
			WHERE user_id = ? AND book_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...))
		if err != nil {
			return nil, err
		}
	}
	return prog, nil
}

// listItems returns everything a library shows on its shelves in one list: series (with the covers and colours of
// their first volumes and the picture version) and standalone volumes (with the reader's progress), mixed and sorted
// by title or by the requested ?sort= and ?order= (see parseSort). It replaces two requests and a merge in the browser.
func (a *libraryAPI) listItems(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	sortBy, order := parseSort(r.URL.Query().Get("sort"), r.URL.Query().Get("order"))
	items, err := a.shelfItems(r, itemScope{libraryID: id})
	if err != nil {
		serverError(w, err)
		return
	}
	if sortBy != sortTitle {
		sv, bv, err := a.sortValues(r, id, sortBy)
		if err != nil {
			serverError(w, err)
			return
		}
		for i := range items {
			if items[i].Type == "series" {
				items[i].val = sv[items[i].id]
			} else {
				items[i].val = bv[items[i].id]
			}
		}
	}
	sortItemsBy(items, sortBy, order)
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items), "sort": sortBy, "order": order, "items": items})
}
