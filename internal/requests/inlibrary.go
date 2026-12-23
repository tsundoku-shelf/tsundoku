package requests

import (
	"context"
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Condition is an SQL condition with its arguments.
type Condition struct {
	SQL  string
	Args []any
}

// hasBooksOrPlain leaves out wanted series that have no book yet: they are not a copy of a book.
const hasBooksOrPlain = `(s.wanted = 0 OR EXISTS (SELECT 1 FROM books wb WHERE wb.series_id = s.id))`

// InLibrary tells for each hit whether the library the user may see has it already: by ISBN, by the
// provider's ID, else by normalized title and author. series and books limit the search to what the user
// may see (on a series "s" and a book "b"), so a title of a library the user cannot see is not given away.
func (s *Store) InLibrary(ctx context.Context, hits []metadata.Hit, series, books Condition) ([]bool, error) {
	res := make([]bool, len(hits))
	if len(hits) == 0 {
		return res, nil
	}
	sv, sa := series.SQL, series.Args
	bv, ba := books.SQL, books.Args

	// ISBN and provider IDs.
	isbns := map[string]bool{}
	ids := map[[2]string]bool{}
	for _, h := range hits {
		for _, s := range h.ISBNs {
			if n := metadata.NormalizeISBN(s); n != "" {
				isbns[n] = true
			}
		}
		ids[[2]string{h.Provider, h.ExternalID}] = true
	}
	if len(isbns) > 0 {
		args := append([]any{}, ba...)
		var in []string
		for n := range isbns {
			in = append(in, "?")
			args = append(args, n)
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT REPLACE(b.isbn, '-', '') FROM books b WHERE (`+bv+`) AND REPLACE(b.isbn, '-', '') IN (`+strings.Join(in, ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		found := map[string]bool{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return nil, err
			}
			found[s] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for i, h := range hits {
			for _, s := range h.ISBNs {
				if found[metadata.NormalizeISBN(s)] && metadata.NormalizeISBN(s) != "" {
					res[i] = true
				}
			}
		}
	}
	for _, q := range []struct {
		cond string
		args []any
	}{
		{`SELECT p.provider, p.value FROM series_provider_ids p JOIN series s ON s.id = p.series_id WHERE (` + sv + `) AND ` + hasBooksOrPlain + ` AND (`, sa},
		{`SELECT p.provider, p.value FROM book_provider_ids p JOIN books b ON b.id = p.book_id WHERE (` + bv + `) AND (`, ba},
	} {
		args := append([]any{}, q.args...)
		var or []string
		for k := range ids {
			or = append(or, "(p.provider = ? AND p.value = ?)")
			args = append(args, k[0], k[1])
		}
		rows, err := s.DB.QueryContext(ctx, q.cond+strings.Join(or, " OR ")+")", args...)
		if err != nil {
			return nil, err
		}
		found := map[[2]string]bool{}
		for rows.Next() {
			var p, v string
			if err := rows.Scan(&p, &v); err != nil {
				rows.Close()
				return nil, err
			}
			found[[2]string{p, v}] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for i, h := range hits {
			if found[[2]string{h.Provider, h.ExternalID}] {
				res[i] = true
			}
		}
	}

	// Title and author, within the kind of library.
	type entry struct{ kind, title, authors string }
	var entries []entry
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SELECT l.kind, s.title, COALESCE(group_concat(a.name, '|'), '')
			FROM series s JOIN libraries l ON l.id = s.library_id
			LEFT JOIN series_authors sa ON sa.series_id = s.id LEFT JOIN authors a ON a.id = sa.author_id
			WHERE (` + sv + `) AND ` + hasBooksOrPlain + ` GROUP BY s.id`, sa},
		{`SELECT l.kind, b.title, COALESCE(group_concat(a.name, '|'), '')
			FROM books b JOIN libraries l ON l.id = b.library_id
			LEFT JOIN book_authors ba ON ba.book_id = b.id LEFT JOIN authors a ON a.id = ba.author_id
			WHERE b.series_id IS NULL AND (` + bv + `) GROUP BY b.id`, ba},
	} {
		rows, err := s.DB.QueryContext(ctx, q.sql, q.args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var e entry
			if err := rows.Scan(&e.kind, &e.title, &e.authors); err != nil {
				rows.Close()
				return nil, err
			}
			entries = append(entries, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	byTitle := map[string][]string{} // kind + normalized title -> author lists
	for _, e := range entries {
		if t := metadata.NormalizeTitle(e.title); t != "" {
			k := e.kind + "\x00" + t
			byTitle[k] = append(byTitle[k], e.authors)
		}
	}
	for i, h := range hits {
		if res[i] {
			continue
		}
		cands := byTitle[string(h.MediaType)+"\x00"+metadata.NormalizeTitle(h.Title)]
		for _, authors := range cands {
			if authors == "" || len(h.Authors) == 0 || AuthorsOverlap(strings.Split(authors, "|"), h.Authors) {
				res[i] = true
				break
			}
		}
	}
	return res, nil
}

// AuthorsOverlap reports whether the two lists name a common author, whatever the word order.
func AuthorsOverlap(a, b []string) bool {
	key := func(s string) string {
		f := strings.Fields(metadata.NormalizeTitle(s))
		slices.Sort(f)
		return strings.Join(f, " ")
	}
	for _, x := range a {
		for _, y := range b {
			if kx := key(x); kx != "" && kx == key(y) {
				return true
			}
		}
	}
	return false
}
