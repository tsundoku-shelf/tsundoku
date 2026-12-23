package library

import (
	"context"
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

func TestSeriesTags(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{
		`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'A', '/a', 'book')`,
		`INSERT INTO series (id, library_id, title, sort_title) VALUES (1, 1, 'S', 's')`,
		`INSERT INTO series_tags (series_id, kind, value) VALUES (1, 'genre', 'Z'), (1, 'tag', 'Y'), (1, 'genre', 'A'), (1, 'tag', 'B')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	genres, tags, err := SeriesTags(context.Background(), conn, 1)
	if err != nil || !slices.Equal(genres, []string{"Z", "A"}) || !slices.Equal(tags, []string{"Y", "B"}) {
		t.Errorf("SeriesTags = %q, %q, %v", genres, tags, err)
	}
	if genres, tags, err = SeriesTags(context.Background(), conn, 2); err != nil || genres != nil || tags != nil {
		t.Errorf("no tags = %#v, %#v, %v", genres, tags, err)
	}
}
