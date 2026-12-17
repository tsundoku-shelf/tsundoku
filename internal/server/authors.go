package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Author views: the authors of a library, and one author with their works. Authors are global, the works are not:
// everything here is cut down to what the signed-in user may see (libraries, age limits), and an author the user sees
// no work of does not exist for them.

// authorCover is the cover of one work of an author: the first volume of a series, or a standalone volume.
type authorCover struct {
	Title      string `json:"title"`
	CoverURL   string `json:"cover_url"`
	CoverColor string `json:"cover_color"`
}

// authorListJSON is one author in the authors view of a library.
type authorListJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	SortName string `json:"sort_name"` // never empty: the stored one, else "Last, First" derived from the name
	// DisplayName is the name as the library writes author names (naming_author). In the view of all libraries it is
	// "Last, First" only if every library the author is in says so.
	DisplayName string        `json:"display_name"`
	Born        *string       `json:"born"`
	Died        *string       `json:"died"`
	Roles       []string      `json:"roles"`
	SeriesCount int           `json:"series_count"`
	BookCount   int           `json:"book_count"` // visible volumes of their series plus their standalone volumes
	Covers      []authorCover `json:"covers"`     // at most maxAuthorCovers
	// PortraitURL is the portrait of the author (null if there is none); the version in it busts the browser cache.
	PortraitURL *string `json:"portrait_url"`
}

const maxAuthorCovers = 3

// authorFold is the key authors are sorted by: lower case, without accents ("Éco" sorts with E, "Ärzte" with A).
func authorFold(s string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(strings.TrimSpace(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		sb.WriteRune(unicode.ToLower(r))
	}
	return sb.String()
}

// effectiveSortName is the stored sort name, or the one derived from the name.
func effectiveSortName(name string, stored *string) string {
	if stored != nil && strings.TrimSpace(*stored) != "" {
		return strings.TrimSpace(*stored)
	}
	return library.SortName(name)
}

// sortRoles puts the usual roles first; everything else follows alphabetically.
func sortRoles(roles []string) {
	rank := func(r string) int {
		switch r {
		case "author":
			return 0
		case "writer":
			return 1
		case "artist":
			return 2
		}
		return 3
	}
	slices.SortFunc(roles, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
}

// work is one series or standalone volume of an author while the list is assembled.
type authorWork struct {
	key   string // sort key of the title
	cover authorCover
}

type authorAcc struct {
	authorListJSON
	roles  map[string]bool
	series map[int64]bool // series seen (their volumes are counted once each)
	books  int
	works  []authorWork
	// bareAuthor: filed under the author without a role of its own on that series (see below)
	filed map[int64]bool
	typed map[int64]bool
	// natural: the author is in a library that writes names "First Last"
	natural bool
	// sortedName is the sort name as stored, for the sorted form
	storedSort *string
}

// listAuthors answers GET /libraries/{id}/authors: the authors with at least one visible series or volume in the library, sorted
// by sort name. Four queries however many authors there are.
func (a *libraryAPI) listAuthors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	list, err := a.authorList(r, []int64{id})
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": len(list), "items": list})
}

// listAllAuthors answers GET /authors?kind=: the authors of every library the user may see (of one kind, if given),
// each author once with the counts, roles and covers summed over those libraries.
func (a *libraryAPI) listAllAuthors(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "book" && kind != "manga" && kind != "comic" {
		writeError(w, http.StatusBadRequest, "invalid kind")
		return
	}
	lv, largs := libraryVisible(currentUser(r), "id")
	q, args := `SELECT id FROM libraries WHERE `+lv, largs
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	rows, err := a.db.QueryContext(r.Context(), q+` ORDER BY id`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	list, err := a.authorList(r, ids)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": len(list), "items": list})
}

// authorList aggregates the authors of the given libraries (the caller has checked that the user sees them), sorted by
// sort name, each author once. Four queries per library, however many authors there are.
func (a *libraryAPI) authorList(r *http.Request, libIDs []int64) ([]authorListJSON, error) {
	ctx := r.Context()
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	accs := map[int64]*authorAcc{}
	acc := func(aid int64, name string, sortName, born, died *string, image int64) *authorAcc {
		x := accs[aid]
		if x == nil {
			x = &authorAcc{roles: map[string]bool{}, series: map[int64]bool{}, filed: map[int64]bool{}, typed: map[int64]bool{}}
			x.ID, x.Name, x.Born, x.Died = aid, name, born, died
			x.SortName = effectiveSortName(name, sortName)
			x.storedSort = sortName
			x.PortraitURL = portraitURL(aid, image)
			accs[aid] = x
		}
		return x
	}

	seenBook := map[[2]int64]bool{}
	for _, id := range libIDs {
		a.lookPortraits(id)
		var order string
		if err := a.db.QueryRowContext(ctx, `SELECT naming_author FROM libraries WHERE id = ?`, id).Scan(&order); err != nil {
			return nil, err
		}

		// Visible volumes per series, and the first volume's cover of each.
		counts := map[int64]int{}
		crows, err := a.db.QueryContext(ctx, `SELECT b.series_id, COUNT(*) FROM books b
			WHERE b.library_id = ? AND b.series_id IS NOT NULL AND `+bv+` GROUP BY b.series_id`, append([]any{id}, bargs...)...)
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
		covers, err := a.libraryVolumeCovers(r, id)
		if err != nil {
			return nil, err
		}

		// Series: filed under the author (role ''), credited on the series, or holding a volume they are credited on.
		rows, err := a.db.QueryContext(ctx, `
			SELECT l.author_id, a.name, a.sort_name, a.born, a.died, a.image_version, l.series_id, l.role, s.title, s.sort_title
			FROM (
				SELECT id AS series_id, author_id, '' AS role FROM series WHERE library_id = ? AND author_id IS NOT NULL
				UNION SELECT sa.series_id, sa.author_id, sa.role FROM series_authors sa JOIN series s2 ON s2.id = sa.series_id WHERE s2.library_id = ?
				UNION SELECT b.series_id, ba.author_id, ba.role FROM book_authors ba JOIN books b ON b.id = ba.book_id
				      WHERE b.library_id = ? AND b.series_id IS NOT NULL
			) l
			JOIN series s ON s.id = l.series_id
			JOIN authors a ON a.id = l.author_id
			WHERE `+sv, append([]any{id, id, id}, sargs...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var aid, sid, image int64
			var name, role, title string
			var sortName, born, died, sortTitle *string
			if err := rows.Scan(&aid, &name, &sortName, &born, &died, &image, &sid, &role, &title, &sortTitle); err != nil {
				rows.Close()
				return nil, err
			}
			x := acc(aid, name, sortName, born, died, image)
			x.natural = x.natural || order != library.AuthorSorted
			if role == "" {
				x.filed[sid] = true
			} else {
				x.roles[role] = true
				x.typed[sid] = true
			}
			if x.series[sid] {
				continue
			}
			x.series[sid] = true
			x.books += counts[sid]
			c := authorCover{Title: title, CoverURL: fmt.Sprintf("/api/v1/series/%d/cover", sid)}
			if vc := covers[sid]; len(vc) > 0 {
				c.CoverURL, c.CoverColor = vc[0].url, vc[0].color
				if c.CoverURL == "" {
					c.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", sid)
				}
			}
			x.works = append(x.works, authorWork{key: itemKey(title, sortTitle), cover: c})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}

		// Standalone volumes.
		rows, err = a.db.QueryContext(ctx, `
			SELECT ba.author_id, a.name, a.sort_name, a.born, a.died, a.image_version, b.id, b.title, b.has_cover, COALESCE(b.cover_color, ''), ba.role, `+unixUpdated+`
			FROM books b
			JOIN book_authors ba ON ba.book_id = b.id
			JOIN authors a ON a.id = ba.author_id
			WHERE b.library_id = ? AND b.series_id IS NULL AND `+bv, append([]any{id}, bargs...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var aid, bid, image, version int64
			var name, title, color, role string
			var sortName, born, died *string
			var has bool
			if err := rows.Scan(&aid, &name, &sortName, &born, &died, &image, &bid, &title, &has, &color, &role, &version); err != nil {
				rows.Close()
				return nil, err
			}
			x := acc(aid, name, sortName, born, died, image)
			x.natural = x.natural || order != library.AuthorSorted
			x.roles[role] = true
			if seenBook[[2]int64{aid, bid}] {
				continue
			}
			seenBook[[2]int64{aid, bid}] = true
			x.books++
			c := authorCover{Title: title, CoverColor: color}
			if has {
				c.CoverURL = bookCoverURL(bid, version)
			}
			x.works = append(x.works, authorWork{key: itemKey(title, nil), cover: c})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}

	}

	out := make([]*authorAcc, 0, len(accs))
	for _, x := range accs {
		// A series filed under the author without a role anywhere is the author's own work.
		for sid := range x.filed {
			if !x.typed[sid] {
				x.roles["author"] = true
			}
		}
		x.Roles = make([]string, 0, len(x.roles))
		for r := range x.roles {
			x.Roles = append(x.Roles, r)
		}
		sortRoles(x.Roles)
		x.DisplayName = library.AuthorName(x.Name, derefString(x.storedSort), orderOf(x.natural))
		x.SeriesCount = len(x.series)
		x.BookCount = x.books
		slices.SortFunc(x.works, func(p, q authorWork) int { return strings.Compare(p.key, q.key) })
		x.Covers = []authorCover{}
		for _, wk := range x.works {
			if len(x.Covers) == maxAuthorCovers {
				break
			}
			x.Covers = append(x.Covers, wk.cover)
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(p, q *authorAcc) int {
		if c := strings.Compare(authorFold(p.SortName), authorFold(q.SortName)); c != 0 {
			return c
		}
		return int(p.ID - q.ID)
	})
	list := make([]authorListJSON, len(out))
	for i, x := range out {
		list[i] = x.authorListJSON
	}
	return list, nil
}

// orderOf is the author order of a view over libraries: sorted only if none of them wants natural names.
func orderOf(natural bool) string {
	if natural {
		return library.AuthorNatural
	}
	return library.AuthorSorted
}

// authorDetailJSON is the author on the author page.
type authorDetailJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	SortName string `json:"sort_name"`
	// DisplayName is the name as the libraries of the author write author names; "Last, First" only if all of them say so.
	DisplayName string   `json:"display_name"`
	Biography   *string  `json:"biography"`
	Born        *string  `json:"born"`
	Died        *string  `json:"died"`
	Website     *string  `json:"website"`
	Roles       []string `json:"roles"`
	// Aliases are the other spellings of the name (renamed or merged authors); files carrying them lead here.
	Aliases []string `json:"aliases"`
	// PortraitURL is the portrait (null if none); PortraitSource says where it comes from: local, upload or a provider id.
	PortraitURL    *string `json:"portrait_url"`
	PortraitSource string  `json:"portrait_source"`
	// CanEdit is false for a reader and for a librarian who lacks access to a library the author is also in.
	CanEdit bool `json:"can_edit"`
}

type authorLibraryJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// getAuthor answers GET /authors/{id}: the author and their works as shelf entries (exactly the items of a library
// list) from every library the user may see, plus those libraries so the page can head a section per library. 404 if
// the user sees no work of the author.
func (a *libraryAPI) getAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	u := currentUser(r)
	var au authorDetailJSON
	var sortName *string
	var image int64
	var checked sql.NullString
	var locked bool
	err := a.db.QueryRowContext(ctx, `SELECT id, name, sort_name, biography, born, died, website, image_version, image_source, image_checked_at, image_locked FROM authors WHERE id = ?`, id).
		Scan(&au.ID, &au.Name, &sortName, &au.Biography, &au.Born, &au.Died, &au.Website, &image, &au.PortraitSource, &checked, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "author not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	au.SortName = effectiveSortName(au.Name, sortName)
	if au.Aliases, err = library.AuthorAliases(ctx, a.db, id); err != nil {
		serverError(w, err)
		return
	}
	au.PortraitURL = portraitURL(au.ID, image)
	items, err := a.shelfItems(r, itemScope{authorID: id})
	if err != nil {
		serverError(w, err)
		return
	}
	if len(items) == 0 {
		writeError(w, http.StatusNotFound, "author not found")
		return
	}

	if u.Role.AtLeast(auth.RoleLibrarian) {
		hidden, err := a.authorInHiddenLibrary(ctx, u, id)
		if err != nil {
			serverError(w, err)
			return
		}
		au.CanEdit = !hidden
	}

	if a.meta != nil && !checked.Valid && au.PortraitSource == "" && !locked {
		a.meta.QueuePortrait(au.ID, false) // looked up in the background, never on this request
	}

	// Roles on what the user sees; an author filed on a series without any role is simply "author".
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(ctx, `
		SELECT sa.role FROM series_authors sa JOIN series s ON s.id = sa.series_id WHERE sa.author_id = ? AND `+sv+`
		UNION SELECT ba.role FROM book_authors ba JOIN books b ON b.id = ba.book_id WHERE ba.author_id = ? AND `+bv,
		append(append([]any{id}, sargs...), append([]any{id}, bargs...)...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	au.Roles = []string{}
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		au.Roles = append(au.Roles, role)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	if len(au.Roles) == 0 {
		au.Roles = []string{"author"}
	}
	sortRoles(au.Roles)

	// The libraries of the works, in the order of their names.
	var ids []int64
	for _, it := range items {
		lib := int64(0)
		if it.Series != nil {
			lib = it.Series.LibraryID
		} else {
			lib = it.Book.LibraryID
		}
		if !slices.Contains(ids, lib) {
			ids = append(ids, lib)
		}
	}
	libs := []authorLibraryJSON{}
	args := make([]any, len(ids))
	for i, l := range ids {
		args[i] = l
	}
	lrows, err := a.db.QueryContext(ctx, `SELECT id, name, kind, naming_author FROM libraries WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`) ORDER BY name COLLATE NOCASE, id`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	natural := false
	for lrows.Next() {
		var l authorLibraryJSON
		var order string
		if err := lrows.Scan(&l.ID, &l.Name, &l.Kind, &order); err != nil {
			lrows.Close()
			serverError(w, err)
			return
		}
		natural = natural || order != library.AuthorSorted
		libs = append(libs, l)
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		serverError(w, err)
		return
	}
	au.DisplayName = library.AuthorName(au.Name, derefString(sortName), orderOf(natural))
	writeJSON(w, http.StatusOK, map[string]any{"author": au, "libraries": libs, "total": len(items), "items": items})
}
