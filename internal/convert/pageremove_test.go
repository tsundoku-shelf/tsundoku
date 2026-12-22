package convert_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func (e *env) addUser(name string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES (?, 'x', 'reader') RETURNING id`, name).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) position(table string, user, book int64) string {
	e.t.Helper()
	var loc, at string
	var p float64
	if err := e.db.QueryRow(`SELECT locator, percent, updated_at FROM `+table+` WHERE user_id = ? AND book_id = ?`, user, book).Scan(&loc, &p, &at); err != nil {
		e.t.Fatal(err)
	}
	return fmt.Sprintf("%s %.3f %s", loc, math.Round(p*1000)/1000, at)
}

func (e *env) setPosition(user, book int64, loc string, percent float64, completed bool) {
	e.t.Helper()
	for _, q := range []string{
		`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES (?, ?, ?, ?, ?, '2020-01-01 00:00:00')`,
		`INSERT INTO book_marks (user_id, book_id, id, kind, locator, percent, updated_at) SELECT ?1, ?2, 'm', 'bookmark', ?3, ?4, '2020-01-01 00:00:00' WHERE ?5 IS NOT NULL`,
	} {
		if _, err := e.db.Exec(q, user, book, loc, percent, completed); err != nil {
			e.t.Fatal(err)
		}
	}
}

func fivePages() []byte {
	return mediatest.Zip(
		mediatest.File{Name: "p1.jpg", Data: pic(1, 90)}, mediatest.File{Name: "p2.jpg", Data: pic(2, 90)},
		mediatest.File{Name: "p3.jpg", Data: pic(3, 90)}, mediatest.File{Name: "p4.jpg", Data: pic(4, 90)},
		mediatest.File{Name: "p5.jpg", Data: pic(5, 90)},
	)
}

func TestRemoveCoverPageShiftsPositionsAndRestores(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := e.write("S/S v01.cbz", fivePages())
	e.doScan()
	id := e.bookID(p)
	orig, _ := os.ReadFile(p)
	a, b := e.addUser("a"), e.addUser("b")
	e.setPosition(a, id, "4", 0.8, false)
	e.setPosition(b, id, "5", 1, true)

	if _, err := e.svc.RemoveCoverPage(ctx, id, convert.CoverPage{Page: 2, Pages: 6}); !errors.Is(err, convert.ErrDupChanged) {
		t.Fatalf("stale count: %v", err)
	}
	if _, err := e.svc.RemoveCoverPage(ctx, id, convert.CoverPage{Doc: "x.xhtml"}); !errors.Is(err, convert.ErrNotRewritten) {
		t.Fatalf("document of a comic: %v", err)
	}
	if now, _ := os.ReadFile(p); !bytes.Equal(now, orig) || e.count(`SELECT COUNT(*) FROM conversions`) != 0 {
		t.Fatal("a refused removal changed something")
	}

	j, err := e.svc.RemoveCoverPage(ctx, id, convert.CoverPage{Page: 2, Pages: 5})
	if err != nil {
		t.Fatal(err)
	}
	if j.Kind != "cover" || !j.CanRestore || e.book(id).Pages.Int64 != 4 {
		t.Fatalf("job %+v, book %+v", j, e.book(id))
	}
	if e.count(`SELECT COUNT(*) FROM books WHERE duplicate_cover = ''`) != 1 ||
		e.count(`SELECT COUNT(*) FROM conversions WHERE removed_pages = '[2]'`) != 1 {
		t.Error("finding or removed pages not stored")
	}
	const at = " 2020-01-01 00:00:00"
	check := func(step, wantA, wantB string) {
		t.Helper()
		for _, table := range []string{"read_progress", "book_marks"} {
			if got := e.position(table, a, id); got != wantA+at {
				t.Errorf("%s: %s a = %q, want %q", step, table, got, wantA)
			}
			if got := e.position(table, b, id); got != wantB+at {
				t.Errorf("%s: %s b = %q, want %q", step, table, got, wantB)
			}
		}
	}
	check("removed", "3 0.750", "4 1.000")

	if _, err := e.svc.Restore(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	check("restored", "4 0.800", "5 1.000")
}

func TestRemoveCoverPageAfterFindingRemoval(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := e.write("S/S v01.cbz", mediatest.Zip(
		mediatest.File{Name: "p1.jpg", Data: pic(1, 90)}, mediatest.File{Name: "p2.jpg", Data: pic(1, 50)},
		mediatest.File{Name: "p3.jpg", Data: pic(3, 90)}, mediatest.File{Name: "p4.jpg", Data: pic(4, 90)},
		mediatest.File{Name: "p5.jpg", Data: pic(5, 90)},
	))
	e.doScan()
	checkLib(t, e)
	id := e.bookID(p)
	orig, _ := os.ReadFile(p)
	a := e.addUser("a")
	e.setPosition(a, id, "5", 1, false)

	// The existing removal shifts too.
	first, err := e.svc.RemoveDuplicateCover(ctx, id, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.position("book_marks", a, id); !strings.HasPrefix(got, "4 1.000") {
		t.Errorf("after the first removal: %s", got)
	}
	second, err := e.svc.RemoveCoverPage(ctx, id, convert.CoverPage{Page: 2, Pages: 4})
	if err != nil {
		t.Fatal(err)
	}
	// Restoring the older one brings back both pages, so both shifts are taken back.
	if _, err := e.svc.Restore(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.position("read_progress", a, id); !strings.HasPrefix(got, "5 1.000") {
		t.Errorf("after restore: %s", got)
	}
	if now, _ := os.ReadFile(p); !bytes.Equal(now, orig) {
		t.Error("not the original")
	}
	if _, err := e.svc.Restore(ctx, second.ID); !errors.Is(err, convert.ErrNoBackup) {
		t.Errorf("the later cleanup is undone already: %v", err)
	}
}

func TestRemoveCoverPageEPUB(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, library.KindBook, "managed", "epub")
	doc := func(body string) []byte { return []byte("<html><body>" + body + "</body></html>") }
	p := e.write("A/B.epub", mediatest.Zip(
		mediatest.File{Name: "mimetype", Data: []byte("application/epub+zip")},
		mediatest.File{Name: "META-INF/container.xml", Data: []byte(`<container><rootfiles><rootfile full-path="c.opf"/></rootfiles></container>`)},
		mediatest.File{Name: "c.opf", Data: []byte(`<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>B</dc:title></metadata>` +
			`<manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/>` +
			`<item id="t" href="t.xhtml" media-type="application/xhtml+xml"/><item id="i" href="i.jpg" media-type="image/jpeg"/></manifest>` +
			`<spine><itemref idref="a"/><itemref idref="b"/><itemref idref="t"/></spine></package>`)},
		mediatest.File{Name: "a.xhtml", Data: doc(`<img src="i.jpg"/>`)},
		mediatest.File{Name: "b.xhtml", Data: doc(`<img src="i.jpg"/>`)},
		mediatest.File{Name: "t.xhtml", Data: doc(`<p>` + strings.Repeat("word ", 50) + `</p>`)},
		mediatest.File{Name: "i.jpg", Data: pic(1, 90)},
	))
	e.doScan()
	id := e.bookID(p)
	a := e.addUser("a")
	e.setPosition(a, id, "epubcfi(/6/6!/4/2/1:7)", 0.5, false)
	j, err := e.svc.RemoveCoverPage(ctx, id, convert.CoverPage{Doc: "b.xhtml"})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.position("read_progress", a, id); !strings.HasPrefix(got, "epubcfi(/6/4!/4/2/1:7) 0.500") {
		t.Errorf("removed: %s", got)
	}
	if _, err := e.svc.Restore(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.position("book_marks", a, id); !strings.HasPrefix(got, "epubcfi(/6/6!/4/2/1:7) 0.500") {
		t.Errorf("restored: %s", got)
	}
}

func TestRemoveCoverPageReadOnly(t *testing.T) {
	e := newEnv(t, library.KindManga, "readonly", "")
	p := e.write("S/S v01.cbz", fivePages())
	e.doScan()
	if _, err := e.svc.RemoveCoverPage(context.Background(), e.bookID(p), convert.CoverPage{Page: 2, Pages: 5}); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("err %v", err)
	}
}
