package library

import (
	"context"
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

func TestRoots(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'A', '/a', 'book'), (2, 'B', '/b', 'book')`,
		`DELETE FROM library_paths`,
		`INSERT INTO library_paths (library_id, path, position) VALUES (1, '/z', 0), (1, '/a', 1)`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[int64][]string{1: {"/z", "/a"}, 2: nil} {
		got, err := Roots(ctx, conn, id)
		if err != nil || !slices.Equal(got, want) || (got == nil) != (want == nil) {
			t.Errorf("Roots(%d) = %#v, %v, want %#v", id, got, err, want)
		}
	}
}
