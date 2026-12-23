package db

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// The reading log starts from the stored progress; volumes only ticked as read (no locator) are left out.
func TestReadingLogBackfill(t *testing.T) {
	dir := t.TempDir()
	conn, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "tsundoku.db"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(`CREATE TABLE schema_migrations (name TEXT PRIMARY KEY)`)
	for _, f := range files {
		if strings.Compare(f, "migrations/0045") >= 0 {
			break
		}
		body, err := migrations.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(body))
		exec(`INSERT INTO schema_migrations (name) VALUES ('` + f + `')`)
	}
	exec(`INSERT INTO users (id, username, password_hash, role) VALUES (1, 'u', 'x', 'admin')`)
	exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'A', '/a', 'book')`)
	exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES
		(1, 1, '/a/1', 'epub', '1', 1), (2, 1, '/a/2', 'epub', '2', 1), (3, 1, '/a/3', 'epub', '3', 1), (4, 1, '/a/4', 'epub', '4', 1)`)
	exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES
		(1, 1, 'x', 1, 1, '2025-03-01 10:15:00'), (1, 2, 'x', 0.5, 0, '2025-03-01 10:45:00'),
		(1, 3, '', 1, 1, '2025-04-01 09:00:00'), (1, 4, 'x', 0, 0, '2025-05-01 09:00:00')`)
	conn.Close()

	conn, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var got string
	if err := conn.QueryRow(`SELECT group_concat(x, ';') FROM (
		SELECT 'f ' || book_id || ' ' || finished_at AS x FROM reading_finishes
		UNION ALL SELECT 'h ' || hour FROM reading_hours)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "f 1 2025-03-01 10:15:00;h 2025-03-01 10"; got != want {
		t.Errorf("log: %q, want %q", got, want)
	}
	// A finish outlives its book, the log does not outlive its user.
	for _, q := range []string{`DELETE FROM books WHERE id = 1`} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM reading_finishes WHERE book_id IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("finish after book delete: %d %v", n, err)
	}
	if _, err := conn.Exec(`DELETE FROM users WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`SELECT (SELECT COUNT(*) FROM reading_finishes) + (SELECT COUNT(*) FROM reading_hours)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("log after user delete: %d %v", n, err)
	}
}
