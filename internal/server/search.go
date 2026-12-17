package server

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// Library search over the search_fts index (migration 0025). One request answers both lists, series and books
// (volumes of a series are books too), each with its own total so the client can page them.

const (
	searchDefaultLimit = 30
	searchMaxLimit     = 100
	searchMaxRunes     = 200
	searchMaxWords     = 8
	// bm25 column weights: title, alt (other titles, series title), people, extra (tags, publisher, ISBN).
	searchRank = `bm25(search_fts, 10.0, 4.0, 3.0, 1.0)`
)

// searchMatch turns user text into an FTS5 MATCH expression: every word is a quoted prefix term, all must match
// (no operators, so nothing the user types can break the syntax). Text that looks like an ISBN (at least 10 digits,
// only digits, hyphens, spaces and a trailing X) matches the normalized ISBN in the extra column instead.
// It returns "" if q holds nothing searchable.
func searchMatch(q string) string {
	q = strings.TrimSpace(q)
	if rs := []rune(q); len(rs) > searchMaxRunes {
		q = string(rs[:searchMaxRunes])
	}
	if isbn := isbnDigits(q); isbn != "" {
		return `extra : "` + isbn + `"`
	}
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > searchMaxWords {
		words = words[:searchMaxWords]
	}
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// isbnDigits returns q without hyphens and spaces if it looks like an ISBN, else "".
func isbnDigits(q string) string {
	var sb strings.Builder
	digits := 0
	for i, r := range q {
		switch {
		case r >= '0' && r <= '9':
			sb.WriteRune(r)
			digits++
		case r == '-' || r == ' ':
		case (r == 'x' || r == 'X') && i == len(q)-1:
			sb.WriteRune(r)
			digits++
		default:
			return ""
		}
	}
	if digits < 10 {
		return ""
	}
	return sb.String()
}

// search handles GET /search?q=&library=&kind=&limit=&offset=.
func (a *libraryAPI) search(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	qs := r.URL.Query()
	match := searchMatch(qs.Get("q"))
	if match == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}
	limit, _ := strconv.Atoi(qs.Get("limit"))
	if limit <= 0 {
		limit = searchDefaultLimit
	}
	limit = min(limit, searchMaxLimit)
	offset, _ := strconv.Atoi(qs.Get("offset"))
	offset = max(offset, 0)

	// Filters shared by both lists; alias is "s" or "b".
	var libID int64
	if v := qs.Get("library"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid library")
			return
		}
		if !a.canSeeLibrary(w, r, id) {
			return
		}
		libID = id
	}
	kind := qs.Get("kind")
	if kind != "" && kind != "book" && kind != "manga" && kind != "comic" {
		writeError(w, http.StatusBadRequest, "invalid kind")
		return
	}
	filter := func(alias string) (string, []any) {
		cond, args := "", []any{}
		if libID != 0 {
			cond += " AND " + alias + ".library_id = ?"
			args = append(args, libID)
		}
		if kind != "" {
			cond += " AND lb.kind = ?"
			args = append(args, kind)
		}
		return cond, args
	}

	// Series. FROM search_fts first: the MATCH drives the query, the rest are primary-key lookups.
	sv, sargs := seriesVisible(u)
	sf, sfargs := filter("s")
	seriesFrom := ` FROM search_fts
		JOIN series s ON s.id = search_fts.rowid / 2
		LEFT JOIN authors a ON a.id = s.author_id
		JOIN libraries lb ON lb.id = s.library_id
		WHERE search_fts MATCH ? AND search_fts.rowid % 2 = 0 AND ` + sv + sf
	seriesArgs := append(append([]any{match}, sargs...), sfargs...)
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT s.id, s.library_id, s.title, s.sort_title, a.name, s.year, s.publisher, s.status, s.language,
		       s.reading_direction, s.age_rating, s.total_volumes, s.summary,
		       (SELECT COUNT(*) FROM books b WHERE b.series_id = s.id), s.banner_version, s.banner_source, s.banner_focus_x, s.banner_focus_y, s.banner_aspect, lb.kind, s.author_id, a.sort_name, lb.naming_author`+seriesFrom+`
		ORDER BY `+searchRank+`, COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id
		LIMIT ? OFFSET ?`, append(append([]any{}, seriesArgs...), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	series := []seriesJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		s.Summary = nil
		series = append(series, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	ids := make([]int64, len(series))
	for i, s := range series {
		ids[i] = s.ID
	}
	covers, err := a.volumeCovers(r, ids)
	if err != nil {
		serverError(w, err)
		return
	}
	for i := range series {
		series[i].setVolumeCovers(covers[series[i].ID])
	}
	var seriesTotal int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*)`+seriesFrom, seriesArgs...).Scan(&seriesTotal); err != nil {
		serverError(w, err)
		return
	}

	// Books, volumes of a series included.
	bv, bargs := bookVisible(u)
	bf, bfargs := filter("b")
	// The matches come as a subquery joined on b.id = rowid / 2, so SQLite starts at the index and looks books up
	// by primary key (joining on rowid = b.id * 2 + 1 would scan every book of the library instead).
	bookJoin := ` JOIN (SELECT rowid AS rid, ` + searchRank + ` AS rank FROM search_fts
		WHERE search_fts MATCH ? AND rowid % 2 = 1) m ON b.id = m.rid / 2`
	bookCond := ` WHERE ` + bv + bf
	bookArgs := append(append([]any{match}, bargs...), bfargs...)
	books, err := a.queryBooks(r, bookJoin+bookCond+`
		ORDER BY m.rank, b.title COLLATE NOCASE, b.id LIMIT ? OFFSET ?`,
		append(append([]any{}, bookArgs...), limit, offset))
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	var bookTotal int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b
		JOIN libraries lb ON lb.id = b.library_id
		`+bookJoin+bookCond, bookArgs...).Scan(&bookTotal); err != nil {
		serverError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"series": map[string]any{"total": seriesTotal, "items": series},
		"books":  map[string]any{"total": bookTotal, "items": books},
	})
}
