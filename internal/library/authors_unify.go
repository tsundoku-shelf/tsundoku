package library

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"strings"
)

// Spellings of an author that differ only in the order of the words ("Stephen King", "King, Stephen", "KING Stephen")
// are one author. FindOrCreateAuthor sees to that for new names; UnifyAuthorOrder fixes the authors that exist already
// and fills in the order keys of rows written before the column existed.

// backfillOrderKeys sets order_key where it is NULL.
func backfillOrderKeys(ctx context.Context, db *sql.DB) error {
	for _, t := range []struct{ table, id string }{{"authors", "id"}, {"author_aliases", "name"}} {
		rows, err := db.QueryContext(ctx, `SELECT `+t.id+`, name FROM `+t.table+` WHERE order_key IS NULL`)
		if err != nil {
			return err
		}
		type kv struct {
			id   any
			name string
		}
		var todo []kv
		for rows.Next() {
			var x kv
			if err := rows.Scan(&x.id, &x.name); err != nil {
				rows.Close()
				return err
			}
			todo = append(todo, x)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(todo) == 0 {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, x := range todo {
			// A name without letters keeps NULL (and is looked at again next time, which is cheap).
			k := OrderKey(x.name)
			if k == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE `+t.table+` SET order_key = ? WHERE `+t.id+` = ?`, k, x.id); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// UnifyAuthorOrder merges the authors whose names (or spellings) only differ in word order, case and punctuation.
// The survivor is the author with the most works (ties: the lowest id); it takes the spelling without a comma as its
// name, and, if its sort name was not edited, the spelling with a comma as sort name. Nothing is written to files: the
// old names stay as spellings, so rescans lead to the survivor. It returns the number of authors merged away.
func UnifyAuthorOrder(ctx context.Context, db *sql.DB, dataDir string) (merged int, err error) {
	if err := backfillOrderKeys(ctx, db); err != nil {
		return 0, err
	}
	// Author pairs per order key, only for keys that more than one author has.
	rows, err := db.QueryContext(ctx, `
		WITH k AS (SELECT order_key, id FROM authors WHERE order_key IS NOT NULL
		           UNION SELECT order_key, author_id FROM author_aliases WHERE order_key IS NOT NULL)
		SELECT order_key, id FROM k WHERE order_key IN (SELECT order_key FROM k GROUP BY order_key HAVING COUNT(*) > 1)`)
	if err != nil {
		return 0, err
	}
	parent := map[int64]int64{}
	var find func(int64) int64
	find = func(i int64) int64 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	first := map[string]int64{}
	for rows.Next() {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			rows.Close()
			return 0, err
		}
		if _, ok := parent[id]; !ok {
			parent[id] = id
		}
		if f, ok := first[key]; ok {
			if a, b := find(f), find(id); a != b {
				parent[b] = a
			}
		} else {
			first[key] = id
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	groups := map[int64][]int64{}
	for id := range parent {
		r := find(id)
		groups[r] = append(groups[r], id)
	}
	var roots []int64
	for r := range groups {
		roots = append(roots, r)
	}
	slices.Sort(roots)
	for _, r := range roots {
		ids := groups[r]
		if len(ids) < 2 {
			continue
		}
		n, err := unifyGroup(ctx, db, dataDir, ids)
		if err != nil {
			return merged, err
		}
		merged += n
	}
	return merged, nil
}

// unifyGroup merges one group of authors into the one with the most works.
func unifyGroup(ctx context.Context, db *sql.DB, dataDir string, ids []int64) (int, error) {
	type author struct {
		id    int64
		name  string
		sort  string
		works int
		names []string // name first, then the spellings
	}
	var as []*author
	for _, id := range ids {
		a := &author{id: id}
		var sort sql.NullString
		err := db.QueryRowContext(ctx, `SELECT name, sort_name,
			(SELECT COUNT(*) FROM book_authors WHERE author_id = authors.id)
			+ (SELECT COUNT(*) FROM series WHERE author_id = authors.id)
			+ (SELECT COUNT(*) FROM series_authors WHERE author_id = authors.id) FROM authors WHERE id = ?`, id).
			Scan(&a.name, &sort, &a.works)
		if err == sql.ErrNoRows {
			continue // gone in the meantime
		}
		if err != nil {
			return 0, err
		}
		a.sort = sort.String
		a.names = []string{a.name}
		al, err := AuthorAliases(ctx, db, id)
		if err != nil {
			return 0, err
		}
		a.names = append(a.names, al...)
		as = append(as, a)
	}
	if len(as) < 2 {
		return 0, nil
	}
	slices.SortFunc(as, func(x, y *author) int {
		if x.works != y.works {
			return y.works - x.works
		}
		return int(x.id - y.id)
	})
	keep := as[0]
	var from []int64
	var spellings []string
	for i, a := range as {
		if i > 0 {
			from = append(from, a.id)
		}
		spellings = append(spellings, a.names...)
	}
	// The name: a spelling without a comma, the survivor's own if it has none.
	name := keep.name
	if strings.Contains(name, ",") {
		for _, s := range spellings {
			if !strings.Contains(s, ",") {
				name = s
				break
			}
		}
	}
	// The sort name: if it was not edited, the spelling with exactly one comma ("Furudate, Haruichi").
	sortFrom := ""
	if keep.sort == "" || keep.sort == sortName(keep.name) {
		for _, s := range spellings {
			if strings.Count(s, ",") == 1 {
				sortFrom = s
				break
			}
		}
	}
	rename := ""
	if name != keep.name {
		rename = name
	}
	if err := MergeAuthors(ctx, db, dataDir, keep.id, from, rename); err != nil {
		return 0, err
	}
	if sortFrom != "" && sortFrom != keep.sort {
		if _, err := db.ExecContext(ctx, `UPDATE authors SET sort_name = ? WHERE id = ?`, sortFrom, keep.id); err != nil {
			return 0, err
		}
	}
	slog.Info("authors with the same name in another order merged", "author", name, "id", keep.id, "merged", len(from), "spellings", len(spellings))
	return len(from), nil
}
