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
