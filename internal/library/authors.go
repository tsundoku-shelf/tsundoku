package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Authors are looked up by name from several places (the scanner, metadata edits and refreshes, author.nfo and the
// portrait files). All of them go through ResolveAuthor or FindOrCreateAuthor, so that a name that was merged into
// another author, or renamed, leads to the surviving author (table author_aliases) instead of creating the duplicate again.

// DBTX is what the lookups need from a *sql.DB or a *sql.Tx.
type DBTX interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ResolveAuthor finds the author a name stands for: an author with an alternative spelling of that name, else the
// author with exactly that name. ok is false if there is none.
func ResolveAuthor(ctx context.Context, q DBTX, name string) (id int64, ok bool, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, false, nil
	}
	err = q.QueryRowContext(ctx, `SELECT author_id FROM author_aliases WHERE name = ?`, name).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	err = q.QueryRowContext(ctx, `SELECT id FROM authors WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// FindOrCreateAuthor is ResolveAuthor that creates the author (with the sort name derived from the name) if the name
// is unknown.
func FindOrCreateAuthor(ctx context.Context, q DBTX, name string) (int64, error) {
	if id, ok, err := ResolveAuthor(ctx, q, name); err != nil || ok {
		return id, err
	}
	name = strings.TrimSpace(name)
	key := orNull(OrderKey(name))
	if key != nil {
		// The same words in another order ("King, Stephen" for "Stephen King"): the name becomes a spelling of that author.
		var id int64
		err := q.QueryRowContext(ctx,
			`SELECT id FROM (SELECT id FROM authors WHERE order_key = ? UNION ALL SELECT author_id FROM author_aliases WHERE order_key = ?)
			 ORDER BY id LIMIT 1`, key, key).Scan(&id)
		if err == nil {
			err = q.QueryRowContext(ctx,
				`INSERT INTO author_aliases (name, order_key, author_id) VALUES (?, ?, ?)
				 ON CONFLICT (name) DO UPDATE SET order_key = excluded.order_key
				 RETURNING author_id`, name, key, id).Scan(&id)
			return id, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	var id int64
	err := q.QueryRowContext(ctx,
		`INSERT INTO authors (name, sort_name, order_key) VALUES (?, ?, ?)
		 ON CONFLICT (name) DO UPDATE SET name = excluded.name
		 RETURNING id`, name, sortName(name), key).Scan(&id)
	return id, err
}

// OrphanAuthorsSQL deletes the authors without any work. An author with alternative spellings stays: it was renamed
// or merged by a user, and the spellings must keep leading to it when its files come back.
const OrphanAuthorsSQL = `
	DELETE FROM authors
	WHERE NOT EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)
	  AND NOT EXISTS (SELECT 1 FROM series s WHERE s.author_id = authors.id)
	  AND NOT EXISTS (SELECT 1 FROM series_authors sa WHERE sa.author_id = authors.id)
	  AND NOT EXISTS (SELECT 1 FROM author_aliases al WHERE al.author_id = authors.id)`
