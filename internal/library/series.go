package library

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
)

// A series is identified by its scan key: the series folder, "meta:<author>/<title>" (named by embedded
// metadata), "file:<title>" (loose manga and comic files) or "manual:<title>" (made by hand). This file
// keeps one series from getting a second one of the same name under another kind of key.

// SameName reports whether two series titles are the same name, ignoring case, punctuation and spacing.
func SameName(a, b string) bool {
	k := nameKey(a)
	return k != "" && k == nameKey(b)
}

// seriesRef is a series as the name index holds it.
type seriesRef struct {
	id       int64
	key      string
	folder   string // "" if the series has none
	title    string
	authorID int64  // 0 if unknown
	author   string // "" if unknown
	year     int    // 0 if unknown
}

// seriesIndex finds the series of a library by name: the title and the name of the series folder.
type seriesIndex struct {
	byName map[string][]*seriesRef
	byID   map[int64]*seriesRef
}

func (x *seriesIndex) add(r *seriesRef) {
	x.byID[r.id] = r
	x.addName(nameKey(r.title), r)
	if r.folder != "" {
		name, year := splitYear(filepath.Base(r.folder))
		if r.year == 0 {
			r.year = year
		}
		x.addName(nameKey(name), r)
	}
}

func (x *seriesIndex) addName(k string, r *seriesRef) {
	if k != "" && !slices.Contains(x.byName[k], r) {
		x.byName[k] = append(x.byName[k], r)
	}
}

// seriesNames returns the name index of the library, loading it once per transaction.
func (w *writer) seriesNames(ctx context.Context) (*seriesIndex, error) {
	if w.names != nil {
		return w.names, nil
	}
	rows, err := w.tx.QueryContext(ctx, `
		SELECT s.id, s.scan_key, COALESCE(s.folder, ''), s.title, COALESCE(s.author_id, 0), COALESCE(a.name, ''), COALESCE(s.year, 0)
		FROM series s LEFT JOIN authors a ON a.id = s.author_id
		WHERE s.library_id = ? ORDER BY s.id`, w.lib.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	x := &seriesIndex{byName: map[string][]*seriesRef{}, byID: map[int64]*seriesRef{}}
	for rows.Next() {
		r := &seriesRef{}
		if err := rows.Scan(&r.id, &r.key, &r.folder, &r.title, &r.authorID, &r.author, &r.year); err != nil {
			return nil, err
		}
		x.add(r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	w.names = x
	return x, nil
}

// conflicts reports whether the series cannot be the one of the item: both name an author or a start
// year, and they differ. An unknown value on either side is no conflict. Another spelling of the
// series' author (author_aliases, left by renaming and merging) is the same author.
func (w *writer) conflicts(ctx context.Context, r *seriesRef, it *item, title string) (bool, error) {
	year := it.pi.SeriesYear
	if year == 0 {
		_, year = splitYear(title)
	}
	if year != 0 && r.year != 0 && year != r.year {
		return true, nil
	}
	if r.author == "" {
		return false, nil
	}
	var names []string
	if it.pi.Author != "" {
		names = append(names, it.pi.Author)
	}
	for _, p := range it.meta.Authors {
		if p.Name != "" {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 || slices.ContainsFunc(names, func(n string) bool { return IsAuthorName(r.author, n) }) {
		return false, nil
	}
	for _, n := range names {
		id, ok, err := ResolveAuthor(ctx, w.tx, n)
		if err != nil {
			return false, err
		}
		if ok && id == r.authorID {
			return false, nil
		}
	}
	return true, nil
}

// onlyMatch returns the ID of the one candidate that accept and the item allow; 0 if there is none or
// several (ambiguous).
func (w *writer) onlyMatch(ctx context.Context, refs []*seriesRef, it *item, title string, accept func(*seriesRef) bool) (int64, error) {
	var found int64
	for _, r := range refs {
		if !accept(r) {
			continue
		}
		if no, err := w.conflicts(ctx, r, it, title); err != nil {
			return 0, err
		} else if no {
			continue
		}
		if found != 0 {
			return 0, nil
		}
		found = r.id
	}
	return found, nil
}

// joinSeries returns the series a file without a series folder belongs to although its scan key is
// new: the one series of the library with that name. 0 if there is none. The series is not changed.
func (w *writer) joinSeries(ctx context.Context, it *item, title string) (int64, error) {
	x, err := w.seriesNames(ctx)
	if err != nil {
		return 0, err
	}
	return w.onlyMatch(ctx, x.byName[nameKey(title)], it, title, func(*seriesRef) bool { return true })
}

// adoptSeries gives a new folder key to a series of the library that has no folder, so that it does
// not get a second series: the one the books in the folder already belong to (organising moved them
// there), else a hand-made one of the same name, else the one other series of that name. It returns 0
// if none was adopted.
func (w *writer) adoptSeries(ctx context.Context, it *item, key, title, folder string) (int64, error) {
	x, err := w.seriesNames(ctx)
	if err != nil {
		return 0, err
	}
	found, err := w.seriesOfFolder(ctx, folder)
	if err != nil {
		return 0, err
	}
	if r := x.byID[found]; r == nil || r.folder != "" {
		found = 0
		named := x.byName[nameKey(title)]
		manual := func(r *seriesRef) bool { return r.folder == "" && strings.HasPrefix(r.key, "manual:") }
		if i := slices.IndexFunc(named, manual); i >= 0 {
			found = named[i].id // a person named it: no author or year check
			// Several of that name (wanted series of different authors): the one that fits.
			id, err := w.onlyMatch(ctx, named, it, title, manual)
			if err != nil {
				return 0, err
			}
			if id != 0 {
				found = id
			}
		} else {
			found, err = w.onlyMatch(ctx, named, it, title, func(r *seriesRef) bool { return r.folder == "" })
			if err != nil {
				return 0, err
			}
		}
	}
	if found == 0 {
		return 0, nil
	}
	if _, err := w.tx.ExecContext(ctx, `UPDATE series SET scan_key = ?, folder = ? WHERE id = ?`, key, nullStr(folder), found); err != nil {
		return 0, err
	}
	r := x.byID[found]
	r.key, r.folder = key, folder
	x.add(r)
	return found, nil
}

// seriesOfFolder returns the series that all books lying directly in the folder belong to, leaving
// out those a person assigned; 0 if there are none or they differ.
func (w *writer) seriesOfFolder(ctx context.Context, folder string) (int64, error) {
	sep := string(filepath.Separator)
	prefix := folder + sep
	// A range rather than LIKE: it uses the index on path (the + keeps SQLite off the one on
	// library_id) and nothing in a folder name is a wildcard.
	rows, err := w.tx.QueryContext(ctx, `
		SELECT DISTINCT COALESCE(series_id, 0) FROM books
		WHERE path >= ? AND path < ? AND +library_id = ? AND series_manual = 0
		  AND instr(substr(path, length(?) + 1), ?) = 0
		LIMIT 2`, prefix, folder+string(filepath.Separator+1), w.lib.ID, prefix, sep)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id sql.NullInt64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id.Int64)
	}
	if err := rows.Err(); err != nil || len(ids) != 1 {
		return 0, err
	}
	return ids[0], nil
}
