package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Editing authors: rename, merge, alternative spellings and the suggestions of likely duplicates. All of it is for
// librarians; the other users only see the result. The database is the source of truth: files are rewritten only in
// managed libraries with write-back (see metadata.Service.QueueAuthorWriteback), and the spellings in author_aliases
// make a rename or merge survive rescans of any library.

// authorBrief is an author in a list of candidates for a merge.
type authorBrief struct {
	ID          int64               `json:"id"`
	Name        string              `json:"name"`
	Aliases     []string            `json:"aliases"`
	PortraitURL *string             `json:"portrait_url"`
	SeriesCount int                 `json:"series_count"`
	BookCount   int                 `json:"book_count"`
	Libraries   []authorLibraryJSON `json:"libraries"`
	// Match is how sure the suggestion is: "same" (same words), "similar" (spelling variant) or "initials"; empty outside of suggestions.
	Match string `json:"match,omitempty"`
}

// visibleAuthors loads the authors the user sees a work of (in one library if libID is not 0), with counts. The map
// key is the author id.
func (a *libraryAPI) visibleAuthors(ctx context.Context, r *http.Request, libID int64) (map[int64]*authorBrief, error) {
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	libS, libB := "", ""
	var largs []any
	if libID != 0 {
		libS, libB, largs = " AND s.library_id = ?", " AND b.library_id = ?", []any{libID}
	}

	counts := map[int64]int{}
	args := append([]any{}, bargs...)
	crows, err := a.db.QueryContext(ctx, `SELECT b.series_id, COUNT(*) FROM books b
		WHERE b.series_id IS NOT NULL AND `+bv+libB+` GROUP BY b.series_id`, append(args, largs...)...)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var sid int64
		var n int
		if err := crows.Scan(&sid, &n); err != nil {
			crows.Close()
			return nil, err
		}
		counts[sid] = n
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}

	out := map[int64]*authorBrief{}
	series := map[int64]map[int64]bool{}
	libs := map[int64]map[int64]bool{}
	seenBook := map[[2]int64]bool{}
	add := func(aid int64, name string, image, lib, sid, bid int64) {
		x := out[aid]
		if x == nil {
			x = &authorBrief{ID: aid, Name: name, Aliases: []string{}, Libraries: []authorLibraryJSON{}, PortraitURL: portraitURL(aid, image)}
			out[aid] = x
			series[aid], libs[aid] = map[int64]bool{}, map[int64]bool{}
		}
		libs[aid][lib] = true
		switch {
		case sid != 0:
			if !series[aid][sid] {
				series[aid][sid] = true
				x.SeriesCount++
				x.BookCount += counts[sid]
			}
		case bid != 0 && !seenBook[[2]int64{aid, bid}]:
			seenBook[[2]int64{aid, bid}] = true
			x.BookCount++
		}
	}
	rows, err := a.db.QueryContext(ctx, `
		SELECT l.author_id, a.name, a.image_version, l.library_id, l.series_id, l.book_id
		FROM (
			SELECT s.author_id AS author_id, s.library_id AS library_id, s.id AS series_id, 0 AS book_id FROM series s WHERE s.author_id IS NOT NULL AND `+sv+libS+`
			UNION SELECT sa.author_id, s.library_id, s.id, 0 FROM series_authors sa JOIN series s ON s.id = sa.series_id WHERE `+sv+libS+`
			UNION SELECT ba.author_id, b.library_id, COALESCE(b.series_id, 0), CASE WHEN b.series_id IS NULL THEN b.id ELSE 0 END
			      FROM book_authors ba JOIN books b ON b.id = ba.book_id WHERE `+bv+libB+`
		) l JOIN authors a ON a.id = l.author_id`,
		slices.Concat(sargs, largs, sargs, largs, bargs, largs)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var aid, image, lib, sid, bid int64
		var name string
		if err := rows.Scan(&aid, &name, &image, &lib, &sid, &bid); err != nil {
			rows.Close()
			return nil, err
		}
		add(aid, name, image, lib, sid, bid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	arows, err := a.db.QueryContext(ctx, `SELECT author_id, name FROM author_aliases ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var id int64
		var n string
		if err := arows.Scan(&id, &n); err != nil {
			arows.Close()
			return nil, err
		}
		if x := out[id]; x != nil {
			x.Aliases = append(x.Aliases, n)
		}
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return nil, err
	}

	names := map[int64]string{}
	kinds := map[int64]string{}
	lrows, err := a.db.QueryContext(ctx, `SELECT id, name, kind FROM libraries ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	var order []int64
	for lrows.Next() {
		var id int64
		var n, k string
		if err := lrows.Scan(&id, &n, &k); err != nil {
			lrows.Close()
			return nil, err
		}
		names[id], kinds[id] = n, k
		order = append(order, id)
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	for aid, x := range out {
		for _, id := range order {
			if libs[aid][id] {
				x.Libraries = append(x.Libraries, authorLibraryJSON{ID: id, Name: names[id], Kind: kinds[id]})
			}
		}
	}
	return out, nil
}

func (b *authorBrief) named() library.NamedAuthor {
	return library.NamedAuthor{ID: b.ID, Names: append([]string{b.Name}, b.Aliases...)}
}

// sortedBriefs lists the authors by sort name.
func sortedBriefs(m map[int64]*authorBrief) []*authorBrief {
	out := make([]*authorBrief, 0, len(m))
	for _, x := range m {
		out = append(out, x)
	}
	slices.SortFunc(out, func(p, q *authorBrief) int {
		if c := strings.Compare(authorFold(library.SortName(p.Name)), authorFold(library.SortName(q.Name))); c != 0 {
			return c
		}
		return int(p.ID - q.ID)
	})
	return out
}

// searchAuthors answers GET /authors/search?q=: the authors whose name or spelling contains every word of q (ignoring case
// and accents), at most 30. Without q it answers nothing.
func (a *libraryAPI) searchAuthors(w http.ResponseWriter, r *http.Request) {
	words := strings.Fields(authorFold(r.URL.Query().Get("q")))
	items := []*authorBrief{}
	if len(words) > 0 {
		m, err := a.visibleAuthors(r.Context(), r, 0)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, x := range sortedBriefs(m) {
			hay := authorFold(strings.Join(append([]string{x.Name}, x.Aliases...), " "))
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
				items = append(items, x)
				if len(items) == 30 {
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// authorDuplicates answers GET /authors/{id}/duplicates: the authors that are likely the same person, the sure ones first.
func (a *libraryAPI) authorDuplicates(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.librarianSeesAuthor(w, r, id) {
		return
	}
	m, err := a.visibleAuthors(r.Context(), r, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	self := m[id]
	items := []*authorBrief{}
	if self != nil {
		all := make([]library.NamedAuthor, 0, len(m))
		for _, x := range sortedBriefs(m) {
			all = append(all, x.named())
		}
		found := library.FindDuplicates(self.named(), all)
		for _, x := range sortedBriefs(m) {
			if mt, ok := found[x.ID]; ok {
				x.Match = "same"
				if mt == library.MatchInitials {
					x.Match = "initials"
				}
				items = append(items, x)
			}
		}
		slices.SortStableFunc(items, func(p, q *authorBrief) int { return strings.Compare(p.Match, q.Match) * -1 })
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// libraryAuthorDuplicates answers GET /libraries/{id}/authors/duplicates: groups of authors of the library that are
// likely one person.
func (a *libraryAPI) libraryAuthorDuplicates(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canSeeLibrary(w, r, id) {
		return
	}
	m, err := a.visibleAuthors(r.Context(), r, id)
	if err != nil {
		serverError(w, err)
		return
	}
	sorted := sortedBriefs(m)
	all := make([]library.NamedAuthor, len(sorted))
	for i, x := range sorted {
		all[i] = x.named()
	}
	type group struct {
		Likely  bool           `json:"likely"`
		Authors []*authorBrief `json:"authors"`
	}
	groups := []group{}
	for _, g := range library.DuplicateGroups(all) {
		gr := group{Likely: g.Likely}
		for _, aid := range g.IDs {
			gr.Authors = append(gr.Authors, m[aid])
		}
		groups = append(groups, gr)
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

// authorEditError answers an error of library.EditAuthor / MergeAuthors; it reports whether it was one.
func authorEditError(w http.ResponseWriter, err error) {
	var inv *library.AuthorInvalidError
	var conflict *library.AuthorConflictError
	switch {
	case errors.Is(err, library.ErrAuthorNotFound):
		writeError(w, http.StatusNotFound, "author not found")
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": inv.Msg, "field": inv.Field})
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]any{"error": conflict.Error(), "code": "author_exists",
			"author_id": conflict.ID, "name": conflict.Name})
	default:
		serverError(w, err)
	}
}

// patchAuthor answers PATCH /authors/{id}: name, sort_name, biography, born, died, website. A new name makes the old one an
// alternative spelling; a name that belongs to another author answers 409 with that author's id.
func (a *libraryAPI) patchAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canEditAuthor(w, r, id) {
		return
	}
	var in library.AuthorPatch
	if !decode(w, r, &in) {
		return
	}
	changed, err := library.EditAuthor(r.Context(), a.db, id, in)
	if err != nil {
		authorEditError(w, err)
		return
	}
	if changed && a.meta != nil {
		a.meta.QueueAuthorWriteback(context.WithoutCancel(r.Context()), id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// mergeAuthors answers POST /authors/{id}/merge {"from": [ids], "name": "optional main name"}.
func (a *libraryAPI) mergeAuthors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canEditAuthor(w, r, id) {
		return
	}
	var in struct {
		From []int64 `json:"from"`
		Name string  `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.From) == 0 || len(in.From) > 50 {
		writeError(w, http.StatusBadRequest, "from needs between 1 and 50 authors")
		return
	}
	for _, f := range in.From {
		if f != id && !a.canEditAuthor(w, r, f) {
			return
		}
	}
	if err := library.MergeAuthors(r.Context(), a.db, a.dataDir, id, in.From, in.Name); err != nil {
		authorEditError(w, err)
		return
	}
	if a.meta != nil {
		a.meta.QueueAuthorWriteback(context.WithoutCancel(r.Context()), id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// deleteAuthorAlias answers DELETE /authors/{id}/aliases/{name}.
func (a *libraryAPI) deleteAuthorAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canEditAuthor(w, r, id) {
		return
	}
	name := chi.URLParam(r, "name")
	if r.URL.RawPath != "" { // chi leaves the parameter escaped if the request path had escapes the standard form lacks
		if n, err := url.PathUnescape(name); err == nil {
			name = n
		}
	}
	found, err := library.RemoveAuthorAlias(r.Context(), a.db, id, name)
	if err != nil {
		serverError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "spelling not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
