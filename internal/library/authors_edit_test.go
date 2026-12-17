package library_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func (e *env) authorID(name string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM authors WHERE name = ?`, name).Scan(&id); err != nil {
		e.t.Fatalf("author %q: %v", name, err)
	}
	return id
}

// A merged author stays merged: a rescan of files that still carry the old spelling maps to the survivor, in the same
// library and in another one, and does not bring the duplicate back.
func TestMergedAuthorSurvivesRescan(t *testing.T) {
	e := newEnv(t, library.KindBook)
	// (Spellings that only differ in word order are unified by themselves; an accent is no such difference.)
	e.write("Hans Mueller/Attack (2020).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Hans Mueller"}}))
	e.write("Hans Müller/Other (2021).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Hans Müller"}}))
	e.scan(false)
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 2 {
		t.Fatalf("%d authors", n)
	}
	keep, gone := e.authorID("Hans Müller"), e.authorID("Hans Mueller")
	if err := library.MergeAuthors(context.Background(), e.db, e.data, keep, []int64{gone}, ""); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Fatalf("%d authors after merge", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM book_authors WHERE author_id = ?`, keep); n != 2 {
		t.Fatalf("%d credits on the survivor", n)
	}
	if got := e.str(`SELECT author_id FROM author_aliases WHERE name = 'hans mueller'`); got == "" { // NOCASE
		t.Fatal("old name is no alias")
	}

	// A new file with the old spelling, a forced rescan and a touched file.
	e.write("Hans Mueller/Third (2022).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Hans Mueller"}}))
	e.scan(true)
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Fatalf("%d authors after rescan", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM book_authors WHERE author_id = ?`, keep); n != 3 {
		t.Fatalf("%d credits on the survivor after rescan", n)
	}
}

// A renamed author keeps its old name as a spelling, and an author with spellings is not removed when its files are gone.
func TestRenamedAuthorKeepsOldNameAndSurvivesCleanup(t *testing.T) {
	e := newEnv(t, library.KindBook)
	p := e.write("Terry Pratchett/Good Omens (1990).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Terry Pratchett"}}))
	e.scan(false)
	id := e.authorID("Terry Pratchett")
	new := "Pratchett, Terry"
	if _, err := library.EditAuthor(context.Background(), e.db, id, library.AuthorPatch{Name: &new}); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT name FROM authors WHERE id = ?`, id); got != new {
		t.Fatalf("name = %q", got)
	}
	e.scan(true)
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Fatalf("%d authors after rescan", n)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	e.write("Other/Other (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Someone Else"}}))
	e.scan(false)
	if n := e.count(`SELECT COUNT(*) FROM authors WHERE id = ?`, id); n != 1 {
		t.Error("the renamed author was deleted with its last book")
	}
	if n := e.count(`SELECT COUNT(*) FROM authors WHERE name = 'Someone Else'`); n != 1 {
		t.Error("an author without spellings is not created")
	}
}

func TestEditAuthorConflictAndValidation(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("A One/x (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"A One"}}))
	e.write("B Two/y (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"B Two"}}))
	e.scan(false)
	a, b := e.authorID("A One"), e.authorID("B Two")
	ctx := context.Background()

	name := "b two" // another author, ignoring case
	_, err := library.EditAuthor(ctx, e.db, a, library.AuthorPatch{Name: &name})
	var c *library.AuthorConflictError
	if !errors.As(err, &c) || c.ID != b {
		t.Fatalf("err = %v", err)
	}
	if got := e.str(`SELECT name FROM authors WHERE id = ?`, a); got != "A One" {
		t.Errorf("changed on conflict: %q", got)
	}
	// An alias of another author conflicts as well.
	e.db.Exec(`INSERT INTO author_aliases (name, author_id) VALUES ('Bee', ?)`, b)
	bee := "Bee"
	if _, err := library.EditAuthor(ctx, e.db, a, library.AuthorPatch{Name: &bee}); !errors.As(err, &c) || c.ID != b {
		t.Fatalf("alias conflict: %v", err)
	}
	// Validation.
	empty, site := " ", "javascript:alert(1)"
	for _, p := range []library.AuthorPatch{{Name: &empty}, {Website: &site}} {
		var inv *library.AuthorInvalidError
		if _, err := library.EditAuthor(ctx, e.db, a, p); !errors.As(err, &inv) {
			t.Errorf("%+v: err = %v", p, err)
		}
	}
	// Fields; the sort name follows a rename while it is the derived one.
	bio, born, nm := "Writes.", "1950", "Anne One"
	if _, err := library.EditAuthor(ctx, e.db, a, library.AuthorPatch{Name: &nm, Biography: &bio, Born: &born}); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT sort_name || '|' || biography || '|' || born FROM authors WHERE id = ?`, a); got != "One, Anne|Writes.|1950" {
		t.Errorf("got %q", got)
	}
	if _, err := library.EditAuthor(ctx, e.db, 9999, library.AuthorPatch{Born: &born}); !errors.Is(err, library.ErrAuthorNotFound) {
		t.Errorf("err = %v", err)
	}
}

// Merging moves credits, roles and series, drops duplicates of credits the target has, fills empty fields, takes over the
// portrait and the spellings, and keeps the search index right.
func TestMergeAuthorsMovesEverything(t *testing.T) {
	e := newEnv(t, library.KindBook)
	ctx := context.Background()
	lib := fmt.Sprint(e.lib.ID)
	for _, q := range []string{
		`INSERT INTO authors (id, name, biography) VALUES (1, 'Haruichi Furudate', NULL), (2, 'FURUDATE Haruichi', 'A mangaka.'), (3, 'Furudate, H.', 'other')`,
		`INSERT INTO series (id, library_id, title, author_id) VALUES (1, ` + lib + `, 'Haikyu', 2), (2, ` + lib + `, 'Other', 1)`,
		`INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, ` + lib + `, 1, '/a', 'epub', 'V1', 1), (2, ` + lib + `, 1, '/b', 'epub', 'V2', 1)`,
		`INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'author'), (1, 2, 'author'), (1, 2, 'artist'), (2, 2, 'author')`,
		`INSERT INTO series_authors (series_id, author_id, role) VALUES (1, 1, 'writer'), (1, 2, 'writer'), (1, 2, 'artist')`,
		`INSERT INTO author_aliases (name, author_id) VALUES ('Furu', 2)`,
		`UPDATE authors SET image_source = 'upload', image_version = 5, image_hash = 'h' WHERE id = 2`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(e.data+"/covers/authors", 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(library.AuthorPortraitPath(e.data, 2), []byte("jpeg"), 0o644)

	if err := library.MergeAuthors(ctx, e.db, e.data, 1, []int64{2, 3, 2}, "FURUDATE Haruichi"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Fatalf("%d authors", n)
	}
	if got := e.str(`SELECT name FROM authors WHERE id = 1`); got != "FURUDATE Haruichi" {
		t.Errorf("main name = %q", got)
	}
	for _, c := range []struct {
		q    string
		want int
	}{
		{`SELECT COUNT(*) FROM book_authors WHERE author_id = 1`, 3}, // (1,author) (1,artist) (2,author), nothing twice
		{`SELECT COUNT(*) FROM series_authors WHERE author_id = 1`, 2},
		{`SELECT COUNT(*) FROM series WHERE author_id = 1`, 2},
	} {
		if got := e.count(c.q); got != c.want {
			t.Errorf("%s = %d", c.q, got)
		}
	}
	for _, n := range []string{"Haruichi Furudate", "Furudate, H.", "Furu"} {
		if got := e.str(`SELECT author_id FROM author_aliases WHERE name = ?`, n); got != "1" {
			t.Errorf("alias %q -> %q", n, got)
		}
	}
	if got := e.str(`SELECT biography || '|' || image_source || '|' || image_version FROM authors WHERE id = 1`); got != "A mangaka.|upload|5" {
		t.Errorf("fields = %q", got)
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, 1)); err != nil {
		t.Errorf("portrait not taken over: %v", err)
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, 2)); err == nil {
		t.Errorf("portrait of the merged author left")
	}
	// Search index: both spellings of the old names are gone from the people column, the new one finds the book.
	if n := e.count(`SELECT COUNT(*) FROM search_fts WHERE search_fts MATCH 'people:furudate' AND rowid = 3`); n != 1 {
		t.Errorf("book 1 not found by the author")
	}
	if got := e.str(`SELECT people FROM search_book_doc WHERE id = 2`); got != "FURUDATE Haruichi" {
		t.Errorf("people = %q", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM search_fts WHERE search_fts MATCH 'people:"Furudate, H"'`); n != 0 {
		t.Errorf("stale entries")
	}

	// Errors: unknown authors, a name that is no spelling of the merged authors, nothing to merge.
	var inv *library.AuthorInvalidError
	if err := library.MergeAuthors(ctx, e.db, e.data, 1, []int64{1}, ""); !errors.As(err, &inv) {
		t.Errorf("self merge: %v", err)
	}
	if err := library.MergeAuthors(ctx, e.db, e.data, 1, []int64{77}, ""); !errors.Is(err, library.ErrAuthorNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

// A name that only differs in word order from an existing author becomes a spelling of it; nothing new is created.
func TestFindOrCreateAuthorUnifiesOrder(t *testing.T) {
	e := newEnv(t, library.KindBook)
	ctx := context.Background()
	id, err := library.FindOrCreateAuthor(ctx, e.db, "Stephen King")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"King, Stephen", "KING Stephen", "King, Stephen"} {
		got, err := library.FindOrCreateAuthor(ctx, e.db, n)
		if err != nil || got != id {
			t.Fatalf("%q: id %d, err %v (want %d)", n, got, err, id)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Fatalf("%d authors", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM author_aliases WHERE author_id = ? AND order_key = 'king stephen'`, id); n != 2 {
		t.Fatalf("%d aliases", n)
	}
	// Another person with an accent is a new author.
	other, err := library.FindOrCreateAuthor(ctx, e.db, "Stéphen King")
	if err != nil || other == id {
		t.Fatalf("accent: %d, %v", other, err)
	}
}

// Authors that exist in two spellings are merged: the one with more works survives, with the spelling without a comma as
// name and the comma spelling as sort name; the old names stay as spellings, so a rescan does not bring them back.
func TestUnifyAuthorOrder(t *testing.T) {
	e := newEnv(t, library.KindBook)
	ctx := context.Background()
	lib := fmt.Sprint(e.lib.ID)
	for _, q := range []string{
		// Written by an older version: no order keys. 1 has one work, 2 has two.
		`INSERT INTO authors (id, name, sort_name) VALUES (1, 'Furudate, Haruichi', 'Furudate, Haruichi'), (2, 'Furudate Haruichi', 'Haruichi, Furudate'), (3, 'Someone Else', NULL)`,
		`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (1, ` + lib + `, '/a', 'epub', 'A', 1), (2, ` + lib + `, '/b', 'epub', 'B', 1), (3, ` + lib + `, '/c', 'epub', 'C', 1)`,
		`INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'author'), (2, 2, 'author'), (3, 2, 'author')`,
		`INSERT INTO author_aliases (name, author_id) VALUES ('FURUDATE Haruichi', 3)`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	n, err := library.UnifyAuthorOrder(ctx, e.db, e.data)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 { // 1 and 3 (through its spelling) go into 2
		t.Fatalf("merged %d", n)
	}
	if got := e.count(`SELECT COUNT(*) FROM authors`); got != 1 {
		t.Fatalf("%d authors", got)
	}
	if got := e.str(`SELECT name FROM authors WHERE id = 2`); got != "Furudate Haruichi" {
		t.Errorf("name = %q", got)
	}
	if got := e.str(`SELECT sort_name FROM authors WHERE id = 2`); got != "Furudate, Haruichi" {
		t.Errorf("sort name = %q", got)
	}
	if got := e.count(`SELECT COUNT(*) FROM book_authors WHERE author_id = 2`); got != 3 {
		t.Errorf("%d credits", got)
	}
	if again, err := library.UnifyAuthorOrder(ctx, e.db, e.data); err != nil || again != 0 {
		t.Fatalf("second run: %d, %v", again, err)
	}

	// Files that still carry the old spellings lead to the survivor.
	e.write("Furudate, Haruichi/Attack (2020).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Furudate, Haruichi"}}))
	e.write("FURUDATE Haruichi/Other (2021).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"FURUDATE Haruichi"}}))
	e.scan(true)
	if got := e.count(`SELECT COUNT(*) FROM authors`); got != 1 {
		t.Fatalf("%d authors after rescan", got)
	}
}

// A user-edited sort name is kept, and the more used author wins ties by id.
func TestUnifyAuthorOrderKeepsEditedSortName(t *testing.T) {
	e := newEnv(t, library.KindBook)
	for _, q := range []string{
		`INSERT INTO authors (id, name, sort_name) VALUES (5, 'Stephen King', 'King (Stephen)'), (7, 'King, Stephen', NULL)`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := library.UnifyAuthorOrder(context.Background(), e.db, e.data); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if got := e.str(`SELECT name || '|' || sort_name FROM authors`); got != "Stephen King|King (Stephen)" {
		t.Errorf("got %q", got)
	}
}
