package server

import (
	"net/http"
	"os"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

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
