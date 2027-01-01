package organise_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// importing is an env whose files come from request imports, with a clock the test moves.
type importing struct {
	*env
	req   *requests.Service
	now   time.Time
	dl    string
	user  int64
	files int
}

func newImporting(t *testing.T, kind library.Kind) *importing {
	e := &importing{env: newEnv(t, kind, "managed", ""), now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC), dl: t.TempDir()}
	clock := func() time.Time { return e.now }
	e.svc.Now = clock
	gate := e.svc.Gate
	e.req = &requests.Service{Store: &requests.Store{DB: e.db}, Now: clock,
		Scans: library.NewManager(context.Background(), e.scan, 0),
		Books: &library.BookService{DB: e.db, Gate: gate}}
	if err := e.db.QueryRow(`INSERT INTO users (username, password_hash, role) VALUES ('u', 'x', 'reader') RETURNING id`).Scan(&e.user); err != nil {
		t.Fatal(err)
	}
	return e
}

// download imports one volume of a request (series 0: none) and returns the request.
func (e *importing) download(title, author string, vol float64, series int64) *requests.Request {
	e.t.Helper()
	e.files++
	name := "release" + itoa(e.files)
	var src string
	var v *float64
	if e.kind == library.KindBook {
		src = mediatest.Write(e.t, e.dl, name+".epub", mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{author}}))
	} else {
		name += " v0" + itoa(int(vol))
		src = mediatest.Write(e.t, e.dl, name+".cbz", mediatest.Zip(mediatest.File{Name: "001.png", Data: []byte(name)}))
	}
	if vol > 0 {
		v = &vol
	}
	ctx := context.Background()
	r, _, err := e.req.Store.Create(ctx, requests.NewRequest{UserID: e.user, MediaType: metadata.MediaType(e.kind), Title: title, Author: author, Volume: v, Status: requests.StatusApproved})
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE requests SET status = 'importing', download_path = ?, release_protocol = 'torrent', series_id = NULLIF(?, 0) WHERE id = ?`, src, series, r.ID)
	e.req.ImportDue(ctx)
	if r, err = e.req.Store.Request(ctx, r.ID); err != nil || r.Status != requests.StatusAvailable || r.BookID == nil {
		e.t.Fatalf("import: %+v %v", r, err)
	}
	return r
}

func (e *env) settle() {
	e.t.Helper()
	if err := e.svc.Settle(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) rel(id int64) string {
	e.t.Helper()
	r, err := filepath.Rel(e.root, e.bookPath(id))
	if err != nil {
		e.t.Fatal(err)
	}
	return filepath.ToSlash(r)
}

func (e *env) int(q string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(q, err)
	}
	return n
}

// tidyLibrary checks what a person would otherwise tidy by hand: nothing to organise, no empty folder,
// the series folder where the books are. With rescan, a forced rescan must keep the ids; it reads the values
// of the files again, so what the fake lookup changed may be lost by it.
func (e *env) tidyLibrary(rescan bool) {
	e.t.Helper()
	books := e.ids(`SELECT id FROM books ORDER BY id`)
	series := e.ids(`SELECT id FROM series ORDER BY id`)
	whens := []string{"after settling"}
	if rescan {
		whens = append(whens, "after a forced rescan")
	}
	for _, when := range whens {
		p, err := (&organise.Service{DB: e.db}).Plan(context.Background(), e.libID)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(p.Items) != 0 && when == "after settling" {
			e.t.Fatalf("%s: organise still has work: %+v", when, p.Items)
		}
		_ = filepath.WalkDir(e.root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				if l, _ := os.ReadDir(path); len(l) == 0 && path != e.root {
					e.t.Errorf("%s: empty folder %s", when, path)
				}
			}
			return nil
		})
		if got := e.ids(`SELECT id FROM books ORDER BY id`); !slices.Equal(got, books) {
			e.t.Fatalf("%s: books %v, want %v", when, got, books)
		}
		if got := e.ids(`SELECT id FROM series ORDER BY id`); !slices.Equal(got, series) {
			e.t.Fatalf("%s: series %v, want %v", when, got, series)
		}
		rows, err := e.db.Query(`SELECT s.folder, b.path FROM books b JOIN series s ON s.id = b.series_id`)
		if err != nil {
			e.t.Fatal(err)
		}
		for rows.Next() {
			var folder, path string
			if err := rows.Scan(&folder, &path); err != nil || folder != filepath.Dir(path) {
				e.t.Errorf("%s: series folder %q of %q (%v)", when, folder, path, err)
			}
		}
		rows.Close()
		if !rescan {
			break
		}
		if _, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{Force: true}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) ids(q string) []int64 {
	e.t.Helper()
	rows, err := e.db.Query(q)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

const yearTemplate = "{series} ({series_year})/{series} - {number:000} - {title}"

// An imported file ends up where Organise would put it, without anybody running Organise.
func TestImportedFilesNeedNoOrganise(t *testing.T) {
	// step is one import, what the lookup then finds, and where the request's book ends up.
	type step struct {
		title, author string
		vol           float64
		placed        string   // where the import itself puts it ("" : not checked)
		lookup        []string // SQL; :book and :series are the imported book's
		want          string
	}
	for _, tc := range []struct {
		name     string
		kind     library.Kind
		setup    []string // SQL on the library before
		series   string   // title of a folderless series the requests are made for
		requests bool     // later steps are requests for the series of the first one
		steps    []step
		also     []string // further paths that exist at the end
	}{
		{name: "new manga series, custom template", kind: library.KindManga,
			setup: []string{`UPDATE libraries SET naming_template = '` + yearTemplate + `'`},
			steps: []step{{title: "One Piece", vol: 9, placed: "One Piece/One Piece - 009.cbz",
				lookup: []string{`UPDATE series SET year = 2001, status = 'ongoing' WHERE id = :series`, `UPDATE books SET title = 'Tränen' WHERE id = :book`},
				want:   "One Piece (2001)/One Piece - 009 - Tränen.cbz"}}},
		{name: "second volume of a series in order", kind: library.KindManga, requests: true,
			setup: []string{`UPDATE libraries SET naming_template = '` + yearTemplate + `'`},
			steps: []step{
				{title: "One Piece", vol: 1, lookup: []string{`UPDATE series SET year = 2001 WHERE id = :series`, `UPDATE books SET title = 'Anbruch' WHERE id = :book`},
					want: "One Piece (2001)/One Piece - 001 - Anbruch.cbz"},
				{title: "One Piece", vol: 2, placed: "One Piece (2001)/One Piece - 002.cbz",
					lookup: []string{`UPDATE books SET title = 'Gegen Buggy' WHERE id = :book`},
					want:   "One Piece (2001)/One Piece - 002 - Gegen Buggy.cbz"},
			}},
		{name: "book of an author and series, sorted author", kind: library.KindBook,
			setup:  []string{`UPDATE libraries SET naming_template = '{author}/{series}/{number:00} - {title}', naming_author = 'sorted'`},
			series: "Dune Saga",
			steps: []step{{title: "Dune", author: "Frank Herbert", vol: 1,
				lookup: []string{`UPDATE books SET title = 'Der Wüstenplanet' WHERE id = :book`},
				want:   "Herbert, Frank/Dune Saga/01 - Der Wüstenplanet.epub"}}},
		{name: "comic with series year, standard template", kind: library.KindComic,
			steps: []step{{title: "Saga", vol: 1,
				lookup: []string{`UPDATE series SET year = 2012 WHERE id = :series`, `UPDATE books SET year = 2013 WHERE id = :book`},
				want:   "Saga (2012)/Saga #001 (2013).cbz"}}},
		{name: "standard book template", kind: library.KindBook,
			steps: []step{{title: "Emma", author: "Jane Austen",
				lookup: []string{`UPDATE books SET year = 1815 WHERE id = :book`},
				want:   "Jane Austen/Emma (1815).epub"}}},
		{name: "volume 2 after a one-shot", kind: library.KindManga, requests: true,
			steps: []step{
				{title: "Look Back", vol: 1, lookup: []string{`UPDATE series SET status = 'ended', total_volumes = 1 WHERE id = :series`},
					want: "Look Back/Look Back.cbz"},
				{title: "Look Back", vol: 2, lookup: []string{`UPDATE series SET total_volumes = 2 WHERE id = :series`},
					want: "Look Back/Look Back v02.cbz"},
			}, also: []string{"Look Back/Look Back v01.cbz"}},
		// No provider on the request, so no lookup ever follows; what the database knows must do.
		{name: "folderless series with a year", kind: library.KindManga, series: "Fabiniku",
			setup: []string{`UPDATE libraries SET naming_template = '` + yearTemplate + `'`},
			steps: []step{
				{title: "Fabiniku", vol: 1, placed: "Fabiniku (2022)/Fabiniku - 001.cbz", want: "Fabiniku (2022)/Fabiniku - 001.cbz"},
				{title: "Fabiniku", vol: 2, placed: "Fabiniku (2022)/Fabiniku - 002.cbz", want: "Fabiniku (2022)/Fabiniku - 002.cbz"},
				{title: "Fabiniku", vol: 3, placed: "Fabiniku (2022)/Fabiniku - 003.cbz", want: "Fabiniku (2022)/Fabiniku - 003.cbz"},
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newImporting(t, tc.kind)
			for _, q := range tc.setup {
				e.exec(q)
			}
			var series int64
			if tc.series != "" {
				series = e.int(`INSERT INTO series (library_id, scan_key, title, sort_title, year) VALUES (?, ?, ?, ?, 2022) RETURNING id`,
					e.libID, "manual:"+strings.ToLower(tc.series), tc.series, tc.series)
			}
			for i, st := range tc.steps {
				r := e.download(st.title, st.author, st.vol, series)
				book := *r.BookID
				if st.placed != "" && e.rel(book) != st.placed {
					t.Fatalf("placed at %q, want %q", e.rel(book), st.placed)
				}
				sid := e.int(`SELECT COALESCE(series_id, 0) FROM books WHERE id = ?`, book)
				for _, q := range st.lookup {
					e.exec(strings.NewReplacer(":book", itoa(int(book)), ":series", itoa(int(sid))).Replace(q))
				}
				e.settle()
				if got := e.rel(book); got != st.want {
					t.Fatalf("settled at %q, want %q", got, st.want)
				}
				if r, _ = e.req.Store.Request(context.Background(), r.ID); r.BookID == nil || *r.BookID != book {
					t.Fatalf("request lost its book: %+v", r)
				}
				e.tidyLibrary(i == len(tc.steps)-1)
				if tc.requests {
					series = sid
				}
				e.now = e.now.Add(time.Hour)
				e.settle()
			}
			for _, p := range tc.also {
				if !e.exists(p) {
					t.Errorf("%s is missing", p)
				}
			}
		})
	}
}

// pending marks a scanned book as one the importer just placed.
func (e *env) pending(id int64) {
	e.exec(`UPDATE books SET named_path = path, naming_since = ? WHERE id = ?`, time.Now().Unix(), id)
}

func TestSettleLeavesOtherFilesAlone(t *testing.T) {
	const old, imp = "Dune Saga/Dune.epub", "misc/Messiah.epub"
	for _, tc := range []struct {
		name  string
		setup func(e *env, old, imp int64)
		want  string // where the imported book is afterwards
	}{
		{name: "moved", want: "Frank Herbert/Messiah.epub"},
		{name: "read-only library", want: imp, setup: func(e *env, _, _ int64) { e.exec(`UPDATE libraries SET mode = 'readonly'`) }},
		{name: "moved by hand", want: imp, setup: func(e *env, _, id int64) {
			e.exec(`UPDATE books SET named_path = '/elsewhere' WHERE id = ?`, id)
		}},
		{name: "first lookup pending", want: imp, setup: func(e *env, _, id int64) {
			e.exec(`INSERT INTO metadata_jobs (kind, target_type, target_id) VALUES ('refresh', 'book', ?)`, id)
		}},
		{name: "lookup retried", want: "Frank Herbert/Messiah.epub", setup: func(e *env, _, id int64) {
			e.exec(`INSERT INTO metadata_jobs (kind, target_type, target_id, attempts) VALUES ('refresh', 'book', ?, 2)`, id)
		}},
		{name: "write-back running", want: imp, setup: func(e *env, _, id int64) {
			e.exec(`INSERT INTO metadata_jobs (kind, target_type, target_id, state) VALUES ('writeback', 'book', ?, 'running')`, id)
		}},
		{name: "conflict", want: imp, setup: func(e *env, _, _ int64) {
			mediatest.Write(e.t, e.root, "Frank Herbert/Messiah.epub", []byte("not a book"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, library.KindBook, "managed", "")
			e.epub(old, "Dune", "Frank Herbert")
			e.epub(imp, "Messiah", "Frank Herbert")
			e.scanAll()
			oldID, id := e.id("Dune.epub"), e.id("Messiah.epub")
			e.exec(`UPDATE books SET series_id = NULL WHERE id = ?`, id)
			e.pending(id)
			if tc.setup != nil {
				tc.setup(e, oldID, id)
			}
			e.settle()
			if got := e.rel(id); got != tc.want || !e.exists(tc.want) {
				t.Errorf("imported book at %q, want %q", got, tc.want)
			}
			if got := e.rel(oldID); got != old || !e.exists(old) {
				t.Errorf("a file Tsundoku did not place moved to %q", got)
			}
		})
	}
}

// A series with a file that was there before is not split over two folders.
func TestSettleDoesNotSplitASeries(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "")
	e.exec(`UPDATE libraries SET naming_template = '` + yearTemplate + `'`)
	for _, n := range []string{"1", "2"} {
		mediatest.Write(t, e.root, "Akira/Akira v0"+n+".cbz", mediatest.Zip(mediatest.File{Name: "001.png", Data: []byte(n)}))
	}
	e.scanAll()
	e.exec(`UPDATE series SET year = 1984`)
	id := e.id("v02.cbz")
	e.pending(id)
	e.settle()
	if got := e.rel(id); got != "Akira/Akira - 002.cbz" {
		t.Errorf("imported book at %q", got)
	}
	if !e.exists("Akira/Akira v01.cbz") {
		t.Error("the old file moved")
	}
}

func TestSettleEndsAfterTheWindow(t *testing.T) {
	e := newImporting(t, library.KindBook)
	id := *e.download("Emma", "Jane Austen", 0, 0).BookID
	e.now = e.now.Add(9 * time.Minute)
	e.settle()
	e.exec(`UPDATE books SET title = 'Emma 2' WHERE id = ?`, id)
	e.settle()
	if got := e.rel(id); got != "Jane Austen/Emma 2.epub" {
		t.Fatalf("inside the window: %q", got)
	}
	e.now = e.now.Add(2 * time.Minute)
	e.settle()
	if n := e.int(`SELECT COUNT(*) FROM books WHERE naming_since IS NOT NULL`); n != 0 {
		t.Fatal("still pending after the window")
	}
	e.exec(`UPDATE books SET title = 'Emma 3' WHERE id = ?`, id)
	e.settle()
	if got := e.rel(id); got != "Jane Austen/Emma 2.epub" {
		t.Errorf("after the window: %q", got)
	}
}

// A conversion holds the naming back; its swap keeps named_path with the file.
func TestSettleWaitsForConversions(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "kepub")
	e.epub("misc/Emma.epub", "Emma", "Jane Austen")
	e.scanAll()
	id := e.id("Emma.epub")
	e.pending(id)
	ctx, cancel := context.WithCancel(context.Background())
	job, err := e.conv.EnqueueBook(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	e.settle()
	if got := e.rel(id); got != "misc/Emma.epub" {
		t.Fatalf("renamed while a conversion was queued: %q", got)
	}
	if err := e.conv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.conv.Wait()
	defer cancel()
	followed := func() {
		t.Helper()
		if e.int(`SELECT COUNT(*) FROM books WHERE id = ? AND named_path = path`, id) != 1 {
			t.Fatalf("named_path did not follow %s", e.bookPath(id))
		}
	}
	for i := 0; e.int(`SELECT COUNT(*) FROM conversions WHERE status = 'done'`) == 0; i++ {
		if i > 400 {
			t.Fatal("no conversion")
		}
		time.Sleep(10 * time.Millisecond)
	}
	followed()
	e.settle()
	if got := e.rel(id); got != "Jane Austen/Emma.kepub.epub" {
		t.Fatalf("after the conversion: %q", got)
	}
	followed()
	// The original comes back next to the new name.
	if _, err := e.conv.Restore(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	followed()
	if got := e.rel(id); got != "Jane Austen/Emma.epub" || !e.exists(got) {
		t.Fatalf("after the restore: %q", got)
	}
}
