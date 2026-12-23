package library_test

import (
	"context"
	"os"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func TestScanPageCount(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("A/One.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "One", Authors: []string{"A"}}))
	e.scan(false)
	if got := e.str(`SELECT page_count || ' ' || page_count_source FROM books`); got != "1 estimate" {
		t.Errorf("scanned: %q", got)
	}
}

func TestBackfillPageCounts(t *testing.T) {
	e := newEnv(t, library.KindBook)
	png := mediatest.PNG(20, 30, blue)
	e.write("A/One.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "One", Authors: []string{"A"}}))
	e.write("A/Two.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: png}, mediatest.File{Name: "2.png", Data: png}))
	gone := e.write("A/Gone.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Gone", Authors: []string{"A"}}))
	changed := e.write("A/Changed.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Changed", Authors: []string{"A"}}))
	e.write("A/Broken.epub", []byte("broken"))
	e.write("A/Empty.cbz", mediatest.Zip(mediatest.File{Name: "readme.txt", Data: []byte("x")}))
	e.scan(false)
	// As an earlier version left them: no source, maybe a provider's count.
	if _, err := e.db.Exec(`UPDATE books SET page_count = 999, page_count_source = NULL, updated_at = '2001-02-03 04:05:06', writeback_spec = 's', writeback_fp = 'f'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	touch(t, changed)

	done, skipped, err := library.BackfillPageCounts(context.Background(), e.db, nil)
	if err != nil || done != 3 || skipped != 3 {
		t.Fatalf("done %d, skipped %d, err %v", done, skipped, err)
	}
	for title, want := range map[string]string{
		"One": "1 estimate", "Two": "2 file", "Gone": "999 null", "Changed": "999 null", "Broken": "999 null", "Empty": "null ''",
	} {
		got := e.str(`SELECT COALESCE(page_count, 'null') || ' ' || CASE page_count_source WHEN '' THEN '''''' ELSE COALESCE(page_count_source, 'null') END
			FROM books WHERE title = ?`, title)
		if got != want {
			t.Errorf("%s: %q, want %q", title, got, want)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE updated_at = '2001-02-03 04:05:06' AND writeback_spec = 's' AND writeback_fp = 'f'`); n != 6 {
		t.Errorf("%d books kept updated_at and the write-back state", n)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := library.BackfillPageCounts(ctx, e.db, nil); err == nil {
		t.Error("a cancelled run reports no error")
	}
}
