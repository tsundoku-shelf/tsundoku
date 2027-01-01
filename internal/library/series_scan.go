package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// scanStart is a folder a scan walks. root is the library folder it belongs to; without recursive only
// the files directly in dir are looked at.
type scanStart struct {
	root, dir string
	recursive bool
}

// seriesScope works out which folders a scan of one series walks:
//
//   - Manga and comics: the series folder, and the folder of the same name in every other library folder,
//     with everything below; plus the files of each folder that holds one of its books.
//   - Books: the author folders of its books and of the series folder, in every library folder, since a
//     series is often spread over one folder per title beside each other.
//
// A library folder itself and a grouping folder ("_oneshots") are never walked with their subfolders.
//
// The exception is a series with no known folder (a wanted series without volumes yet): it may appear
// anywhere, so every library folder is walked with everything below.
func (s *Scanner) seriesScope(ctx context.Context, lib Library, roots []string, seriesID int64) ([]scanStart, error) {
	var folder, key string
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(folder, ''), scan_key FROM series WHERE id = ? AND library_id = ?`,
		seriesID, lib.ID).Scan(&folder, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSeriesNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT path FROM books WHERE series_id = ? AND library_id = ?`, seriesID, lib.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var books []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		books = append(books, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	found := map[string]scanStart{}
	// add takes rel, slash-separated and relative to root.
	add := func(root, rel string, recursive bool) {
		if rel == "." || (isGroupingDir(rel) && !strings.Contains(rel, "/")) {
			recursive = false
		}
		dir := filepath.Join(root, filepath.FromSlash(rel))
		found[dir] = scanStart{root: root, dir: dir, recursive: recursive || found[dir].recursive}
	}
	addSeriesFolder := func(rel string) {
		if lib.Kind == KindBook {
			rel = authorFolder(rel)
		}
		for _, root := range roots {
			add(root, rel, true)
		}
	}

	if folder != "" {
		if _, rel, ok := underRoot(roots, folder); ok {
			addSeriesFolder(rel)
		}
	}
	// The key of a series made from a folder is that folder, relative to the library folder.
	if !strings.HasPrefix(key, "meta:") && !strings.HasPrefix(key, "file:") && !strings.HasPrefix(key, "manual:") && filepath.IsLocal(key) {
		addSeriesFolder(path.Clean(key))
	}
	for _, p := range books {
		root, rel, ok := underRoot(roots, p)
		if !ok {
			continue
		}
		if lib.Kind == KindBook {
			addSeriesFolder(authorFolder(path.Dir(rel)))
		} else {
			add(root, path.Dir(rel), false)
		}
	}

	var out []scanStart
	if len(found) == 0 {
		for _, root := range roots {
			out = append(out, scanStart{root: root, dir: root, recursive: true})
		}
		return out, nil
	}
	for _, st := range found {
		covered := false
		for _, o := range found {
			if o.recursive && strings.HasPrefix(st.dir, o.dir+string(filepath.Separator)) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, st)
		}
	}
	// In the order of the library folders, like a full scan (the first author folder found counts).
	slices.SortFunc(out, func(a, b scanStart) int {
		return cmp.Or(cmp.Compare(slices.Index(roots, a.root), slices.Index(roots, b.root)), cmp.Compare(a.dir, b.dir))
	})
	return out, nil
}

// authorFolder is the author folder of a folder in a book library: its first element, or the first two
// below a grouping folder.
func authorFolder(rel string) string {
	parts := strings.Split(rel, "/")
	n := 1
	if isGroupingDir(parts[0]) {
		n = 2
	}
	return strings.Join(parts[:min(n, len(parts))], "/")
}

// underRoot finds the library folder p is in and returns p relative to it, slash-separated.
func underRoot(roots []string, p string) (root, rel string, ok bool) {
	for _, r := range roots {
		if rel, err := filepath.Rel(r, p); err == nil && filepath.IsLocal(rel) {
			return r, filepath.ToSlash(rel), true
		}
	}
	return "", "", false
}

// inStarts reports whether a folder is one of those a series scan walks.
func inStarts(starts []scanStart, folder string) bool {
	return slices.ContainsFunc(starts, func(st scanStart) bool {
		return folder == st.dir || (st.recursive && strings.HasPrefix(folder, withSeparator(st.dir)))
	})
}

// movedFinder recognizes moves in a series scan: any book of the library with the same content counts,
// wherever it was, but only if its file really is gone (no longer listed, see dirLister). The folders are only
// read on a match.
func movedFinder(existing map[string]*existingBook, seen map[string]bool, files *dirLister) func(hash string) *existingBook {
	byHash := map[string][]*existingBook{}
	for p, e := range existing {
		if !seen[p] && e.hash != "" {
			byHash[e.hash] = append(byHash[e.hash], e)
		}
	}
	return func(hash string) *existingBook {
		list := byHash[hash]
		for i, e := range list {
			if there, _ := files.stillThere(e.path); !there {
				byHash[hash] = slices.Delete(list, i, i+1)
				return e
			}
		}
		return nil
	}
}
