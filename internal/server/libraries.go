package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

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
	a.boardRoutes(r) // boards.go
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
	found, err := canSeeLibrary(r.Context(), a.db, currentUser(r), id)
	if err != nil {
		serverError(w, err)
		return false
	}
	if !found {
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
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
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

func (a *libraryAPI) libraryService() *library.LibraryService {
	return &library.LibraryService{DB: a.db, DataDir: a.dataDir, Scans: a.scans}
}

// writeLibraryError answers an error of the library service.
func writeLibraryError(w http.ResponseWriter, err error) {
	var bad *library.SettingError
	switch {
	case errors.As(err, &bad):
		status := http.StatusBadRequest
		if bad.Conflict {
			status = http.StatusConflict
		}
		writeError(w, status, bad.Msg)
	case errors.Is(err, library.ErrLibraryNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, library.ErrScanRunning):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, library.ErrOverlapCheck):
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		serverError(w, err)
	}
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
	if len(in.Paths) == 0 && in.RootPath != "" {
		in.Paths = []string{in.RootPath}
	}
	id, err := a.libraryService().Create(r.Context(), library.NewLibrary{
		Name: in.Name, Paths: in.Paths, Kind: in.Kind, Mode: in.Mode, TargetFormat: in.TargetFormat,
		Writeback: in.Writeback, ConvertPDF: in.ConvertPDF, KeepDays: in.KeepDays,
		Naming: in.Naming, NamingNoSeries: in.NamingNoSer, NamingAuthor: in.NamingAuthor,
	})
	if err != nil {
		writeLibraryError(w, err)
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
	pathsChanged, err := a.libraryService().Update(r.Context(), id, library.LibraryChange{
		Name: in.Name, Kind: in.Kind, Mode: in.Mode, Paths: in.Paths, TargetFormat: in.TargetFormat,
		Writeback: in.Writeback, ConvertPDF: in.ConvertPDF, KeepDays: in.KeepDays,
		Naming: in.Naming, NamingNoSeries: in.NamingNoSer, NamingAuthor: in.NamingAuthor,
	})
	if err != nil {
		writeLibraryError(w, err)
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

func (a *libraryAPI) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := a.libraryService().Delete(r.Context(), id); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
