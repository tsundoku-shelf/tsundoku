package library_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func (e *env) wanted(in library.WantedSeries) (int64, bool) {
	e.t.Helper()
	ctx := context.Background()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	in.LibraryID = e.lib.ID
	id, created, err := library.CreateWantedSeries(ctx, tx, in)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		e.t.Fatal(err)
	}
	return id, created
}

func TestWantedSeries(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Somebody/Other.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Other", Authors: []string{"Somebody"}}))
	e.scan(false)

	saga, created := e.wanted(library.WantedSeries{Title: "The Saga", Author: "Ann Writer", Wanted: library.WantedByStaff,
		ProviderIDs: map[string]string{"p": "1"}})
	if !created {
		t.Fatal("not created")
	}
	// The same series again, by name and author; another author's gets a key of its own.
	if id, created := e.wanted(library.WantedSeries{Title: "the saga", Author: "Writer, Ann", Wanted: library.WantedByStaff}); created || id != saga {
		t.Errorf("same series: %d %v", id, created)
	}
	other, created := e.wanted(library.WantedSeries{Title: "The Saga", Author: "Bob Penman", Wanted: library.WantedByStaff})
	if !created || other == saga {
		t.Errorf("other author: %d %v", other, created)
	}
	wish, _ := e.wanted(library.WantedSeries{Title: "Wish", Wanted: library.WantedByReader})
	if _, err := e.db.Exec(`INSERT INTO users (id, username, password_hash, role) VALUES (1, 'r', 'x', 'reader')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO requests (user_id, media_type, title, series_id, volume, status) VALUES (1, 'book', 'Wish', ?, 1, 'pending')`, wish); err != nil {
		t.Fatal(err)
	}

	has := func(id int64) bool { return e.count(`SELECT COUNT(*) FROM series WHERE id = ?`, id) == 1 }
	e.scan(true)
	if _, err := library.RemoveEmptySeries(context.Background(), e.db, e.data, e.lib.ID); err != nil {
		t.Fatal(err)
	}
	if !has(saga) || !has(other) || !has(wish) {
		t.Fatal("a wanted series is gone")
	}

	// A folder of the name and author adopts the series, which is a normal one from then on.
	e.write("Bob Penman/The Saga/01 - One.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "One", Authors: []string{"Bob Penman"}}))
	e.scan(false)
	if n := e.count(`SELECT COUNT(*) FROM books b JOIN series s ON s.id = b.series_id WHERE s.id = ? AND s.wanted = 0 AND s.folder <> ''`, other); n != 1 {
		t.Errorf("not adopted: %d", n)
	}
	if e.count(`SELECT wanted FROM series WHERE id = ?`, saga) != 1 {
		t.Error("the other series of that name changed")
	}

	// A reader's series goes once its request is denied.
	if _, err := e.db.Exec(`UPDATE requests SET status = 'denied'`); err != nil {
		t.Fatal(err)
	}
	e.scan(false)
	if has(wish) || !has(saga) {
		t.Error("after the denial")
	}
}
