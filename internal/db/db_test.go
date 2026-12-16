package db

import (
	"testing"
	"time"
)

func TestLibraryPathsMigration(t *testing.T) {
	dir := t.TempDir()
	conn, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Go back to the state before 0015: a library with only a root_path.
	for _, q := range []string{
		`DROP TABLE library_paths`,
		`DELETE FROM schema_migrations WHERE name = 'migrations/0015_library_paths.sql'`,
		`INSERT INTO libraries (name, root_path, kind) VALUES ('A', '/lib/a', 'book'), ('B', '/lib/b', 'manga')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	conn.Close()

	conn, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rows, err := conn.Query(`SELECT l.root_path, p.path, p.position FROM library_paths p JOIN libraries l ON l.id = p.library_id ORDER BY l.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var root, path string
		var pos int
		if err := rows.Scan(&root, &path, &pos); err != nil {
			t.Fatal(err)
		}
		if root != path || pos != 0 {
			t.Errorf("row %d: root %q, path %q, position %d", n, root, path, pos)
		}
		n++
	}
	if n != 2 {
		t.Errorf("migrated %d libraries, want 2", n)
	}
}

// Transactions that start with a read and then write must not fail with SQLITE_BUSY when another
// writer is active: a deferred transaction cannot upgrade its lock while others write (busy_timeout
// does not help there), so Open makes every transaction take the write lock up front.
func TestConcurrentWriteTransactions(t *testing.T) {
	conn, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v INTEGER)`); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			for range 50 {
				tx, err := conn.Begin()
				if err != nil {
					errs <- err
					return
				}
				var n int
				err = tx.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n)
				if err == nil {
					time.Sleep(time.Millisecond)
					_, err = tx.Exec(`INSERT INTO t (v) VALUES (?)`, n)
				}
				if err != nil {
					tx.Rollback()
					errs <- err
					return
				}
				if err := tx.Commit(); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

// The id high-water mark is seeded from existing rows and from kobo_synced_books (no foreign key), and
// follows inserts and deletes, so SQLite cannot hand out the id of a deleted book or series again.
func TestIDHighWaterMigration(t *testing.T) {
	dir := t.TempDir()
	conn, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP TRIGGER books_id_hw_ins`, `DROP TRIGGER books_id_hw_del`,
		`DROP TRIGGER series_id_hw_ins`, `DROP TRIGGER series_id_hw_del`,
		`DROP TABLE id_high_water`,
		`DELETE FROM schema_migrations WHERE name = 'migrations/0038_id_high_water.sql'`,
		`INSERT INTO libraries (name, root_path, kind) VALUES ('A', '/lib/a', 'book')`,
		`INSERT INTO series (id, library_id, title) VALUES (7, 1, 'S')`,
		`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (5, 1, '/lib/a/b', 'epub', 'B', 1)`,
		`INSERT INTO users (id, username, password_hash, role) VALUES (1, 'u', 'x', 'admin')`,
		`INSERT INTO app_passwords (id, user_id, kind, name, token_hash) VALUES (1, 1, 'kobo', 'k', x'01')`,
		`INSERT INTO kobo_synced_books (app_password_id, book_id, last_modified) VALUES (1, 9, '')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	conn.Close()

	conn, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	hw := func(tbl string) int64 {
		var n int64
		if err := conn.QueryRow(`SELECT last_id FROM id_high_water WHERE tbl = ?`, tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := hw("books"); got != 9 {
		t.Errorf("books high water = %d, want 9 (kobo_synced_books)", got)
	}
	if got := hw("series"); got != 7 {
		t.Errorf("series high water = %d, want 7", got)
	}

	next := func(expr string) int64 {
		var n int64
		if err := conn.QueryRow(`SELECT ` + expr).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := next(NextBookID); got != 10 {
		t.Errorf("NextBookID = %d, want 10", got)
	}
	if _, err := conn.Exec(`DELETE FROM books; DELETE FROM series`); err != nil {
		t.Fatal(err)
	}
	if got := next(NextSeriesID); got != 8 {
		t.Errorf("NextSeriesID after delete = %d, want 8", got)
	}
	if _, err := conn.Exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (20, 1, '/x', 'epub', 'X', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`DELETE FROM books`); err != nil {
		t.Fatal(err)
	}
	if got := hw("books"); got != 20 {
		t.Errorf("books high water after insert/delete = %d, want 20", got)
	}
}
