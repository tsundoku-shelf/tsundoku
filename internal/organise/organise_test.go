package organise_test

import (
	"context"
	"database/sql"
	"errors"
	"image/color"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
)

type env struct {
	t     *testing.T
	db    *sql.DB
	root  string
	libID int64
	svc   *organise.Service
	conv  *convert.Service
	scan  *library.Scanner
	kind  library.Kind
}

func newEnv(t *testing.T, kind library.Kind, mode, target string) *env {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	root := t.TempDir()
	var tg any
	if target != "" {
		tg = target
	}
	var id int64
	if err := conn.QueryRow(`INSERT INTO libraries (name, root_path, kind, mode, target_format) VALUES ('L', ?, ?, ?, ?) RETURNING id`,
		root, string(kind), mode, tg).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT OR IGNORE INTO library_paths (library_id, path, position) VALUES (?, ?, 0)`, id, root); err != nil {
		t.Fatal(err)
	}
	gate := &library.Gate{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conv := &convert.Service{DB: conn, DataDir: data, Gate: gate, Log: log}
	return &env{t: t, db: conn, root: root, libID: id, kind: kind, conv: conv,
		scan: &library.Scanner{DB: conn, DataDir: data, Workers: 2, Gate: gate},
		svc:  &organise.Service{DB: conn, Gate: gate, Convert: conv, Log: log}}
}

func (e *env) epub(rel, title, author string) string {
	return mediatest.Write(e.t, e.root, rel, mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{author}}))
}

func (e *env) scanAll() {
	e.t.Helper()
	if _, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) bookPath(id int64) string {
	e.t.Helper()
	var p string
	if err := e.db.QueryRow(`SELECT path FROM books WHERE id = ?`, id).Scan(&p); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) id(name string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM books WHERE path LIKE ?`, "%"+name).Scan(&id); err != nil {
		e.t.Fatal(name, err)
	}
	return id
}

func (e *env) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(e.root, filepath.FromSlash(rel)))
	return err == nil
}

func (e *env) wait() organise.Status {
	e.t.Helper()
	for range 400 {
		if st := e.svc.Status(e.libID); !st.Running {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("organise did not finish")
	return organise.Status{}
}

func (e *env) plan() *organise.Plan {
	e.t.Helper()
	p, err := e.svc.Plan(context.Background(), e.libID)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func byFrom(p *organise.Plan) map[string]organise.Item {
	m := map[string]organise.Item{}
	for _, it := range p.Items {
		m[it.From] = it
	}
	return m
}

// A small book library: one book in a messy place, one already right, one that needs a conversion.
func (e *env) books() {
	e.epub("misc/dune.epub", "Dune", "Frank Herbert")
	e.epub("Frank Herbert/Dune Messiah.epub", "Dune Messiah", "Frank Herbert")
	mediatest.Write(e.t, e.root, "Old/Hobbit.mobi", mediatest.MOBI("The Hobbit", "J. R. R. Tolkien", nil))
	e.scanAll()
}

func TestPlanClassifiesBooks(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	p := e.plan()
	by := byFrom(p)
	for i := 1; i < len(p.Items); i++ {
		if strings.ToLower(p.Items[i].From) < strings.ToLower(p.Items[i-1].From) {
			t.Errorf("plan is not sorted by path: %q before %q", p.Items[i-1].From, p.Items[i].From)
		}
	}
	if p.Counts.Unchanged != 1 || p.Counts.Rename != 1 || p.Counts.Convert != 1 || p.Counts.Conflict != 0 {
		t.Fatalf("counts %+v, items %+v", p.Counts, p.Items)
	}
	if it := by["misc/dune.epub"]; it.Kind != "rename" || it.To != "Frank Herbert/Dune.epub" || it.FromFormat != "epub" || it.ToFormat != "epub" {
		t.Errorf("rename: %+v", it)
	}
	if it := by["Old/Hobbit.mobi"]; it.Kind != "convert" || it.To != "J. R. R. Tolkien/The Hobbit.epub" || it.FromFormat != "mobi" || it.ToFormat != "epub" {
		t.Errorf("convert: %+v", it)
	}
	if _, ok := by["Frank Herbert/Dune Messiah.epub"]; ok {
		t.Error("an unchanged book is not listed")
	}
	// A different format target changes the plan, not the disk.
	e.exec(`UPDATE libraries SET target_format = 'kepub' WHERE id = ?`, e.libID)
	if c := e.plan().Counts; c.Convert != 3 {
		t.Errorf("kepub: %+v", c)
	}
	if !e.exists("misc/dune.epub") || !e.exists("Old/Hobbit.mobi") {
		t.Error("planning changed the disk")
	}
}

func TestPlanUsesTemplatesAndCaches(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	p1 := e.plan()
	if e.plan() != p1 {
		t.Error("a plan is cached")
	}
	e.exec(`UPDATE libraries SET naming_template_noseries = '{author_sort}/{title}' WHERE id = ?`, e.libID)
	p2 := e.plan()
	if p2 == p1 {
		t.Fatal("a changed template must give a new plan")
	}
	if it := byFrom(p2)["misc/dune.epub"]; it.To != "Herbert, Frank/Dune.epub" {
		t.Errorf("template: %+v", it)
	}
	if got := p2.Filter("convert"); len(got) != 1 {
		t.Errorf("filter: %+v", got)
	}
}

func TestPlanFollowsTheAuthorOrder(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	e.epub("misc/hobbit.epub", "The Hobbit 2", "Tolkien, J. R. R.")
	e.scanAll()
	p1 := e.plan()
	if it := byFrom(p1)["misc/hobbit.epub"]; it.To != "J. R. R. Tolkien/The Hobbit 2.epub" {
		t.Errorf("natural flips a stored sort form: %+v", it)
	}
	e.exec(`UPDATE libraries SET naming_author = 'sorted' WHERE id = ?`, e.libID)
	p2 := e.plan()
	if p2 == p1 {
		t.Fatal("a changed author order must give a new plan")
	}
	by := byFrom(p2)
	if it := by["misc/dune.epub"]; it.To != "Herbert, Frank/Dune.epub" {
		t.Errorf("sorted: %+v", it)
	}
	if it := by["misc/hobbit.epub"]; it.To != "Tolkien, J. R. R/The Hobbit 2.epub" {
		t.Errorf("sorted does not flip twice: %+v", it)
	}
}

func TestPlanConflicts(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	// Two books for the same target, one that is already there, and one blocked by a stray file.
	e.epub("a/Dune.epub", "Dune", "Frank Herbert")
	e.epub("b/Dune.epub", "Dune", "Frank Herbert")
	e.epub("Frank Herbert/Heretics.epub", "Heretics", "Frank Herbert")
	e.epub("x/Heretics.epub", "Heretics", "Frank Herbert")
	e.epub("c/Emma.epub", "Emma", "Jane Austen")
	e.scanAll()
	if err := os.MkdirAll(filepath.Join(e.root, "Jane Austen"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "Jane Austen", "Emma.epub"), []byte("not a book"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := e.plan()
	by := byFrom(p)
	for from, reason := range map[string]string{
		"a/Dune.epub":     "duplicate_target",
		"b/Dune.epub":     "duplicate_target",
		"x/Heretics.epub": "duplicate_target", // a book that stays there
		"c/Emma.epub":     "target_exists",
	} {
		it := by[from]
		if it.Kind != "conflict" || it.ConflictReason != reason {
			t.Errorf("%s: %+v, want %s", from, it, reason)
		}
	}
	if p.Counts.Conflict != 4 || p.Counts.Rename != 0 || p.Counts.Unchanged != 1 {
		t.Errorf("counts %+v", p.Counts)
	}
}

func TestPlanBusyBookAndPaging(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	mediatest.Write(t, e.root, "x/Hobbit.mobi", mediatest.MOBI("The Hobbit", "J. R. R. Tolkien", nil))
	e.scanAll()
	if _, err := e.conv.EnqueueBook(context.Background(), e.id("Hobbit.mobi")); err != nil {
		t.Fatal(err)
	}
	p := e.plan()
	if p.Counts.Conflict != 1 || p.Items[0].ConflictReason != "busy" {
		t.Errorf("a book with a queued conversion is left alone: %+v", p.Items)
	}
}

func TestApplyRenamesAndConverts(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	// A series.nfo and a cover next to the messy book follow it; the old folders go.
	mediatest.Write(t, e.root, "misc/cover.jpg", []byte("jpg"))
	e.scanAll()
	duneID, hobbitID := e.id("misc/dune.epub"), e.id("Old/Hobbit.mobi")
	e.exec(`INSERT INTO users (id, username, password_hash) VALUES (1, 'u', 'x')`)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, ?, 'loc', 50)`, duneID)

	st, err := e.svc.Start(context.Background(), e.libID)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Running {
		t.Errorf("status: %+v", st)
	}
	st = e.wait()
	if st.Error != "" || st.Renamed != 2 || st.Queued != 1 || st.Skipped != 0 || st.Total != 3 || st.Done != 3 {
		t.Fatalf("status %+v", st)
	}
	// Files moved, ids and progress stay.
	if got := e.bookPath(duneID); got != filepath.Join(e.root, "Frank Herbert", "Dune.epub") || !e.exists("Frank Herbert/Dune.epub") {
		t.Errorf("dune is at %s", got)
	}
	if got := e.bookPath(hobbitID); got != filepath.Join(e.root, "J. R. R. Tolkien", "The Hobbit.mobi") || !e.exists("J. R. R. Tolkien/The Hobbit.mobi") {
		t.Errorf("hobbit is at %s", got)
	}
	var pct float64
	if err := e.db.QueryRow(`SELECT percent FROM read_progress WHERE book_id = ?`, duneID).Scan(&pct); err != nil || pct != 50 {
		t.Errorf("progress: %v %v", pct, err)
	}
	// The sidecar followed, the empty folders are gone, the library folder is still there.
	if !e.exists("Frank Herbert/cover.jpg") || e.exists("misc") || e.exists("Old") {
		t.Error("sidecar or empty folders")
	}
	if _, err := os.Stat(e.root); err != nil {
		t.Fatal(err)
	}
	// The conversion was queued for the moved file and names the new place.
	var src string
	var bid int64
	if err := e.db.QueryRow(`SELECT source_path, book_id FROM conversions WHERE status = 'queued'`).Scan(&src, &bid); err != nil {
		t.Fatal(err)
	}
	if src != e.bookPath(hobbitID) || bid != hobbitID {
		t.Errorf("job: %s %d", src, bid)
	}
	// Now the library is organised, except for the pending conversion.
	if c := e.plan().Counts; c.Rename != 0 || c.Conflict != 1 {
		t.Errorf("after: %+v", c)
	}
	// A rescan agrees with the database: nothing is added or removed.
	res, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{})
	if err != nil || res.Added != 0 || res.Removed != 0 || res.Moved != 0 {
		t.Errorf("rescan %+v %v", res, err)
	}
	pr, err := e.svc.Progress(context.Background(), e.libID)
	if err != nil || pr.Queued != 1 {
		t.Errorf("progress %+v %v", pr, err)
	}
}

func TestApplyKeepsSeriesAndSidecarsOfWholeFolders(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("Herbert/Dune Saga/1 - Dune.epub", "Dune", "Frank Herbert")
	e.epub("Herbert/Dune Saga/2 - Dune Messiah.epub", "Dune Messiah", "Frank Herbert")
	mediatest.Write(t, e.root, "Herbert/author.nfo", []byte("<author><name>Frank Herbert</name></author>"))
	mediatest.Write(t, e.root, "Herbert/Dune Saga/series.nfo", []byte("<series><title>Dune Saga</title></series>"))
	e.scanAll()
	var sid int64
	if err := e.db.QueryRow(`SELECT id FROM series`).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	// Different author folder name through the template.
	e.exec(`UPDATE libraries SET naming_template = '{author_sort}/{series}/{number:00} - {title}' WHERE id = ?`, e.libID)
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	if st := e.wait(); st.Error != "" || st.Renamed != 2 {
		t.Fatalf("%+v", st)
	}
	for _, rel := range []string{"Herbert, Frank/Dune Saga/01 - Dune.epub", "Herbert, Frank/Dune Saga/02 - Dune Messiah.epub",
		"Herbert, Frank/author.nfo", "Herbert, Frank/Dune Saga/series.nfo"} {
		if !e.exists(rel) {
			t.Errorf("%s is missing", rel)
		}
	}
	if e.exists("Herbert") {
		t.Error("the old author folder is left")
	}
	var key, folder string
	if err := e.db.QueryRow(`SELECT scan_key, folder FROM series WHERE id = ?`, sid).Scan(&key, &folder); err != nil {
		t.Fatal(err)
	}
	if key != "Herbert, Frank/Dune Saga" || folder != filepath.Join(e.root, "Herbert, Frank", "Dune Saga") {
		t.Errorf("series: %s %s", key, folder)
	}
	// A forced rescan keeps the series (same id) and finds the sidecars where they are now.
	if _, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM series WHERE id = ?`, sid).Scan(&n)
	if n != 1 {
		t.Error("the series was lost by a rescan")
	}
}

func TestApplyLeavesSidecarsOfSharedFolders(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("Mixed/Dune.epub", "Dune", "Frank Herbert")
	e.epub("Mixed/Emma.epub", "Emma", "Jane Austen")
	mediatest.Write(t, e.root, "Mixed/notes.txt", []byte("keep"))
	e.scanAll()
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	if st := e.wait(); st.Renamed != 2 {
		t.Fatalf("%+v", st)
	}
	// The books went to two folders: the loose file stays, and so does its folder.
	if !e.exists("Mixed/notes.txt") {
		t.Error("notes.txt must stay")
	}
}

func TestApplySkipsConflictsAndChangedFiles(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("a/Dune.epub", "Dune", "Frank Herbert")
	e.epub("b/Dune.epub", "Dune", "Frank Herbert")
	e.epub("c/Emma.epub", "Emma", "Jane Austen")
	e.scanAll()
	if err := os.Remove(filepath.Join(e.root, "c", "Emma.epub")); err != nil { // vanished since the scan
		t.Fatal(err)
	}
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	st := e.wait()
	if st.Renamed != 0 || st.Skipped != 3 {
		t.Errorf("%+v", st)
	}
	if !e.exists("a/Dune.epub") || !e.exists("b/Dune.epub") {
		t.Error("conflicting books must not move")
	}
}

func TestApplyNeverLeavesTheLibrary(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("a/x.epub", "Dune", "../../escape")
	e.scanAll()
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	e.wait()
	outside := filepath.Join(filepath.Dir(e.root), "escape")
	if _, err := os.Stat(outside); err == nil {
		t.Error("a file left the library")
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM books WHERE path LIKE ?`, e.root+"/%").Scan(&n)
	if n != 1 {
		t.Errorf("the book is inside the library: %d", n)
	}
}

func TestReadOnlyLibraryIsGuarded(t *testing.T) {
	e := newEnv(t, library.KindBook, "readonly", "epub")
	e.books()
	ctx := context.Background()
	if _, err := e.svc.Start(ctx, e.libID); !errors.Is(err, organise.ErrReadOnly) {
		t.Errorf("start: %v", err)
	}
	if _, err := e.svc.Plan(ctx, e.libID); !errors.Is(err, organise.ErrReadOnly) {
		t.Errorf("plan: %v", err)
	}
	// Even if the mode flips after the plan was made, the files stay.
	if !e.exists("misc/dune.epub") {
		t.Error("files moved")
	}
	if _, err := e.svc.Start(ctx, 999); !errors.Is(err, organise.ErrNotFound) {
		t.Errorf("unknown library: %v", err)
	}
}

func TestOnlyOneApplyAndCancel(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	for i := range 60 {
		e.epub("in/"+strings.Repeat("x", i%7+1)+string(rune('a'+i%26))+string(rune('a'+i/26))+".epub", "Book "+string(rune('A'+i%26))+string(rune('a'+i/26)), "Author "+string(rune('A'+i%5)))
	}
	e.scanAll()
	// Hold the library lock so the apply cannot start moving: the second start is refused, a cancel
	// stops before the first file.
	mu := e.svc.Gate.For(e.libID)
	mu.Lock()
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := e.svc.Start(context.Background(), e.libID); !errors.Is(err, organise.ErrRunning) {
		t.Errorf("second start: %v", err)
	}
	if !e.svc.Cancel(e.libID) {
		t.Error("cancel found nothing running")
	}
	mu.Unlock()
	st := e.wait()
	if !st.Cancelled || st.Renamed != 0 {
		t.Errorf("%+v", st)
	}
	if e.svc.Cancel(e.libID) {
		t.Error("nothing runs any more")
	}
	// A new apply runs through.
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	if st := e.wait(); st.Cancelled || st.Renamed < 50 {
		t.Errorf("%+v", st)
	}
}

func TestMangaAndComicLibraries(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	cbz := mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(20, 30, color.RGBA{R: 200, A: 255})})
	mediatest.Write(t, e.root, "Berserk 3.cbz", cbz)
	mediatest.Write(t, e.root, "Berserk/Berserk v01.cbz", cbz)
	mediatest.Write(t, e.root, "Berserk/Berserk v02.cbr", mediatest.RAR(mediatest.File{Name: "001.png", Data: mediatest.PNG(20, 30, color.RGBA{R: 200, A: 255})}))
	e.scanAll()
	p := e.plan()
	by := byFrom(p)
	if it := by["Berserk 3.cbz"]; it.To != "Berserk/Berserk v03.cbz" || it.Kind != "rename" {
		t.Errorf("%+v", it)
	}
	if it := by["Berserk/Berserk v02.cbr"]; it.Kind != "convert" || it.To != "Berserk/Berserk v02.cbz" || it.ToFormat != "cbz" {
		t.Errorf("%+v", it)
	}
	if p.Counts.Unchanged != 1 {
		t.Errorf("%+v", p.Counts)
	}
}

func TestPreview(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx := context.Background()
	// Empty library: samples.
	res, err := e.svc.Preview(ctx, e.libID, "{author}/{series}/{number:00} {title}", "", "")
	if err != nil || len(res.Examples) != 4 || !res.Examples[0].Sample || res.Examples[0].Path != "Frank Herbert/Dune/02 Dune Messiah.epub" {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Examples[1].Path != "J. R. R. Tolkien/The Hobbit (1937).epub" || res.Examples[1].WithSeries {
		t.Errorf("standard: %+v", res.Examples[1])
	}
	if c := []string{res.Examples[0].Case, res.Examples[1].Case, res.Examples[2].Case, res.Examples[3].Case}; strings.Join(c, ",") != "series,noseries,author,fraction" ||
		res.Examples[2].Path != "Douglas Adams/The Salmon of Doubt (2002).epub" || res.Examples[3].Number == nil || *res.Examples[3].Number != 10.5 {
		t.Errorf("sample cases: %+v", res.Examples)
	}
	// The unsaved author order applies; "" means the saved one (natural).
	res, err = e.svc.Preview(ctx, e.libID, "", "", "sorted")
	if err != nil || res.Examples[0].Path != "Herbert, Frank/Dune/02 - Dune Messiah.epub" || res.Examples[1].Path != "Tolkien, J. R. R/The Hobbit (1937).epub" {
		t.Fatalf("sorted: %+v %v", res, err)
	}
	e.exec(`UPDATE libraries SET naming_author = 'sorted' WHERE id = ?`, e.libID)
	if res, _ = e.svc.Preview(ctx, e.libID, "", "", ""); res.Examples[1].Path != "Tolkien, J. R. R/The Hobbit (1937).epub" {
		t.Errorf("saved order: %+v", res.Examples[1])
	}
	if res, _ = e.svc.Preview(ctx, e.libID, "", "", "natural"); res.Examples[1].Path != "J. R. R. Tolkien/The Hobbit (1937).epub" {
		t.Errorf("natural: %+v", res.Examples[1])
	}
	e.exec(`UPDATE libraries SET naming_author = 'natural' WHERE id = ?`, e.libID)
	// Real books: one with series, one without; unsaved templates with German tokens work.
	e.epub("Frank Herbert/Dune/01 - Dune.epub", "Dune", "Frank Herbert")
	e.epub("Loose Ends.epub", "Loose Ends", "Some One")
	e.scanAll()
	res, err = e.svc.Preview(ctx, e.libID, "{Autor}/{Serie} {Nummer} {Titel}", "{Titel} by {Autor}", "")
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if ex := res.Examples[0]; ex.Sample || !ex.WithSeries || ex.Path != "Frank Herbert/Dune 1 Dune.epub" || ex.Current != "Frank Herbert/Dune/01 - Dune.epub" {
		t.Errorf("series example: %+v", ex)
	}
	if ex := res.Examples[1]; ex.Sample || ex.WithSeries || ex.Path != "Loose Ends by Some One.epub" {
		t.Errorf("no-series example: %+v", ex)
	}
	// Errors per field; the standard is used meanwhile.
	res, err = e.svc.Preview(ctx, e.libID, "{nope}/{title}", "{author}", "")
	if err != nil || res.Errors["naming_template"] == nil || res.Errors["naming_template"].Code != "unknown_token" ||
		res.Errors["naming_template_noseries"] == nil || res.Errors["naming_template_noseries"].Code != "missing_title" {
		t.Errorf("%+v %v", res.Errors, err)
	}
	if len(res.Examples) != 2 {
		t.Errorf("examples: %+v", res.Examples)
	}
}

// A crash between the file move and the database update leaves the file under its new name; a rescan
// recognises it by its hash, the book keeps its id.
func TestRescanReconcilesAnInterruptedMove(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("misc/dune.epub", "Dune", "Frank Herbert")
	e.scanAll()
	id := e.id("dune.epub")
	if err := os.MkdirAll(filepath.Join(e.root, "Frank Herbert"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.root, "misc/dune.epub"), filepath.Join(e.root, "Frank Herbert/Dune.epub")); err != nil {
		t.Fatal(err)
	}
	res, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{})
	if err != nil || res.Moved != 1 || res.Added != 0 || res.Removed != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := e.bookPath(id); got != filepath.Join(e.root, "Frank Herbert", "Dune.epub") {
		t.Errorf("path %s", got)
	}
}

// One pass over the library, and only the targets of books that change are looked at on disk.
func TestPlanScales(t *testing.T) {
	if testing.Short() {
		t.Skip("large library")
	}
	e := newEnv(t, library.KindBook, "managed", "epub")
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const n = 10000
	for i := range n {
		author := "Author " + string(rune('A'+i%26)) + string(rune('A'+i/26%26))
		p := filepath.Join(e.root, "Unsorted", author+" - Book "+itoa(i)+".epub")
		if i%2 == 0 { // already where the standard puts it
			p = filepath.Join(e.root, "Book "+itoa(i)+".epub") // no author: the standard puts it in the root
		}
		if _, err := tx.Exec(`INSERT INTO books (library_id, path, format, title, size_bytes) VALUES (?, ?, 'epub', ?, 1)`, e.libID, p, "Book "+itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	p := e.plan()
	took := time.Since(start)
	if p.Counts.Unchanged != n/2 || p.Counts.Rename != n/2 || p.Counts.Conflict != 0 {
		t.Errorf("%+v", p.Counts)
	}
	t.Logf("%d books: %+v in %v", n, p.Counts, took)
	if took > 20*time.Second {
		t.Errorf("planning took %v", took)
	}
	// Paging a cached plan is free.
	start = time.Now()
	if e.plan() != p || time.Since(start) > time.Second {
		t.Error("the plan must be cached")
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// Volume numbers are REAL; a fractional one (10.5) must not break the plan's change token, and
// changing it must invalidate the cached plan.
func TestPlanWithFractionalVolumeNumbers(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	e.exec(`UPDATE books SET number = 10.5 WHERE library_id = ?`, e.libID)
	p1 := e.plan()
	if e.plan() != p1 {
		t.Error("a plan is cached")
	}
	e.exec(`UPDATE books SET number = 10.25 WHERE library_id = ?`, e.libID)
	if e.plan() == p1 {
		t.Error("a changed fractional number must give a new plan")
	}
}

func TestPreviewPicksDifferentCases(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx := context.Background()
	// One author, one series: the second volume, the fractional one and the other one of the same
	// series are the same case. What the library has no case for is left out or comes from a sample.
	e.epub("Andy Weir/Reihe 0/01 - Eins.epub", "Eins", "Andy Weir")
	e.epub("Andy Weir/Reihe 0/02 - Zwei.epub", "Zwei", "Andy Weir")
	e.epub("Andy Weir/Reihe 0/10.5 - Halb.epub", "Halb", "Andy Weir")
	e.scanAll()
	res, err := e.svc.Preview(ctx, e.libID, "", "", "")
	if err != nil || len(res.Examples) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if ex := res.Examples[0]; ex.Case != "series" || ex.Sample || ex.Series != "Reihe 0" {
		t.Errorf("series: %+v", ex)
	}
	if ex := res.Examples[1]; ex.Case != "noseries" || !ex.Sample {
		t.Errorf("a core case without data is a sample: %+v", ex)
	}

	// More data: one example per case, none twice from a series or an author.
	e.epub("Andy Weir/Solo (2011).epub", "Solo", "Andy Weir")
	e.epub("Tolkien, J. R. R./Hobbit.epub", "Hobbit", "Tolkien, J. R. R.")
	e.epub("Second One/Saga/10.5 - Fract.epub", "Fract", "Second One")
	e.epub("Second One/Saga/11 - Elf.epub", "Elf", "Second One")
	e.scanAll()
	res, err = e.svc.Preview(ctx, e.libID, "", "", "sorted")
	if err != nil || len(res.Examples) != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	var cases, paths []string
	series := map[string]bool{}
	for _, ex := range res.Examples {
		cases, paths = append(cases, ex.Case), append(paths, ex.Path)
		if ex.Sample {
			t.Errorf("real data is used: %+v", ex)
		}
		if ex.Series != "" && series[ex.Series] {
			t.Errorf("series %q twice: %+v", ex.Series, res.Examples)
		}
		series[ex.Series] = true
	}
	if got := strings.Join(cases, ","); got != "series,noseries,author,fraction" {
		t.Errorf("cases: %s", got)
	}
	if res.Examples[0].Series != "Reihe 0" || res.Examples[1].Title != "Solo" || res.Examples[2].Title != "Hobbit" || res.Examples[3].Series != "Saga" {
		t.Errorf("%+v", res.Examples)
	}
	if res.Examples[2].Path != "Tolkien, J. R. R/Hobbit.epub" {
		t.Errorf("the stored sort form is shown: %q", paths)
	}
	if n := res.Examples[3].Number; n == nil || *n != 10.5 {
		t.Errorf("fraction: %+v", res.Examples[3])
	}
}

func TestPlanNamesBooksWithoutSeriesWithoutNumber(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("misc/loose.epub", "Loose Ends", "Some One")
	e.scanAll()
	e.exec(`UPDATE books SET number = 3, year = 2001 WHERE series_id IS NULL`)
	if it := byFrom(e.plan())["misc/loose.epub"]; it.To != "Some One/Loose Ends (2001).epub" {
		t.Errorf("standard: %+v", it)
	}
	// An old stored template with {number} collapses it away.
	e.exec(`UPDATE libraries SET naming_template_noseries = '{number:00} - {author}/{title}' WHERE id = ?`, e.libID)
	if it := byFrom(e.plan())["misc/loose.epub"]; it.To != "Some One/Loose Ends.epub" {
		t.Errorf("stored template: %+v", it)
	}
	// The preview reports a template with {number} for books without a series.
	res, err := e.svc.Preview(context.Background(), e.libID, "", "{title} {number}", "")
	if err != nil || res.Errors["naming_template_noseries"] == nil || res.Errors["naming_template_noseries"].Code != "number_without_series" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestPlanFillsTheSeriesYearForBooks(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("Frank Herbert/Dune/01 - Dune.epub", "Dune", "Frank Herbert")
	e.scanAll()
	e.exec(`UPDATE series SET year = NULL`)
	e.exec(`UPDATE books SET year = 1999`)
	e.exec(`UPDATE libraries SET naming_template = '{author}/{series} ({series_year})/{number:00} - {title}' WHERE id = ?`, e.libID)
	if it, ok := byFrom(e.plan())["Frank Herbert/Dune/01 - Dune.epub"]; ok {
		t.Errorf("an unknown series year collapses, the book stays: %+v", it)
	}
	e.exec(`UPDATE series SET year = 1965`)
	it := byFrom(e.plan())["Frank Herbert/Dune/01 - Dune.epub"]
	if it.To != "Frank Herbert/Dune (1965)/01 - Dune.epub" {
		t.Errorf("series year: %+v", it)
	}
	res, err := e.svc.Preview(context.Background(), e.libID, "", "{title} ({series_year})", "")
	if err != nil || res.Errors["naming_template_noseries"] == nil || res.Errors["naming_template_noseries"].Code != "series_year_without_series" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestPlanKeepsNumbersOfSeriesWithDigits(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	cbz := mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(20, 30, color.RGBA{R: 200, A: 255})})
	mediatest.Write(t, e.root, "Kaiju No. 8 (2021)/Kaiju No. 8 - 001 - Band 1.cbz", cbz)
	mediatest.Write(t, e.root, "Kaiju No. 8 (2021)/Kaiju No. 8 - 010 - Band 10.cbz", cbz)
	mediatest.Write(t, e.root, "Dr. STONE Reboot - Byakuya/Dr. STONE Reboot - Byakuya.cbz", cbz)
	e.scanAll()
	// A number stored by the buggy parser is repaired by the next scan, before the plan is made.
	e.exec(`UPDATE books SET number = 8 WHERE path LIKE '%Kaiju%'`)
	e.scanAll()
	by := byFrom(e.plan())
	if it := by["Kaiju No. 8 (2021)/Kaiju No. 8 - 001 - Band 1.cbz"]; it.To != "Kaiju No. 8/Kaiju No. 8 v01.cbz" {
		t.Errorf("001: %+v", it)
	}
	if it := by["Kaiju No. 8 (2021)/Kaiju No. 8 - 010 - Band 10.cbz"]; it.To != "Kaiju No. 8/Kaiju No. 8 v10.cbz" {
		t.Errorf("010: %+v", it)
	}
	t.Logf("single volume: %+v", by["Dr. STONE Reboot - Byakuya/Dr. STONE Reboot - Byakuya.cbz"])
}

// Names reported from a real manga library: long series names, dashes and series names inside titles,
// and a one-shot.
func TestPlanReportedMangaNames(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	e.exec(`UPDATE libraries SET naming_template = '{series} ({series_year})/{series} - {number:000} - {title}' WHERE id = ?`, e.libID)
	cbz := mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(20, 30, color.RGBA{R: 200, A: 255})})
	const fgo = "Fate Grand Order -Epic of Remnant- Pseudo-Singularity III - The Stage of Carnage, Shimousa - Seven Duels of Swordmasters"
	for i := 1; i <= 4; i++ {
		mediatest.Write(t, e.root, fgo+" (2020)/"+fgo+" - 00"+itoa(i)+" - Volume "+itoa(i)+".cbz", cbz)
	}
	mediatest.Write(t, e.root, "My Hero Academia (2014)/My Hero Academia - 025 - Tomura Shigaraki - Origin.cbz", cbz)
	mediatest.Write(t, e.root, "One Piece (2001)/One Piece - 108 - Piraten, Abenteuer und der größte Schatz der Welt!.cbz", cbz)
	mediatest.Write(t, e.root, "Dr. STONE reboot - Byakuya (2021)/Dr. STONE Reboot - Byakuya.cbz", cbz)
	mediatest.Write(t, e.root, "Solo (2020)/Solo - 1.cbz", cbz)
	e.scanAll()

	// What older scans stored.
	e.exec(`UPDATE books SET title = 'Tomura Shigaraki Origin' WHERE path LIKE '%Tomura%'`)
	e.exec(`UPDATE books SET title = 'One Piece 108 Piraten, Abenteuer und der größte Schatz der Welt!' WHERE path LIKE '%One Piece - 108%'`)
	e.exec(`UPDATE books SET number = 1, title = 'Dr. Stone Reboot Byakuya' WHERE path LIKE '%Byakuya%'`)
	e.exec(`UPDATE books SET number = NULL WHERE path LIKE '%Volume 3%'`)

	// Before a rescan the stale titles show up in the plan, but the four volumes stay apart.
	if p := e.plan(); p.Counts.Conflict != 0 {
		t.Errorf("conflicts before the rescan: %+v", p.Items)
	}
	e.scanAll() // unchanged files: numbers and titles are repaired from the file names
	p := e.plan()
	by := byFrom(p)
	for _, c := range []struct{ from, to string }{
		{"My Hero Academia (2014)/My Hero Academia - 025 - Tomura Shigaraki - Origin.cbz", ""},
		{"One Piece (2001)/One Piece - 108 - Piraten, Abenteuer und der größte Schatz der Welt!.cbz", ""},
		{"Dr. STONE reboot - Byakuya (2021)/Dr. STONE Reboot - Byakuya.cbz", "Dr. STONE reboot - Byakuya (2021)/Dr. STONE reboot - Byakuya.cbz"},
		{"Solo (2020)/Solo - 1.cbz", "Solo (2020)/Solo - 001.cbz"},
	} {
		it, ok := by[c.from]
		if c.to == "" && ok {
			t.Errorf("%s must stay: %+v", c.from, it)
		}
		if c.to != "" && it.To != c.to {
			t.Errorf("%s: to = %q, want %q", c.from, it.To, c.to)
		}
	}
	if p.Counts.Conflict != 0 {
		t.Errorf("conflicts: %+v", p.Items)
	}
	for i := 1; i <= 4; i++ {
		from := fgo + " (2020)/" + fgo + " - 00" + itoa(i) + " - Volume " + itoa(i) + ".cbz"
		if it, ok := by[from]; ok {
			t.Errorf("volume %d: %+v", i, it)
		}
	}
	// Volume 3 had lost its number: the rescan gave it back.
	for _, it := range p.Items {
		if it.Kind == organise.KindConflict {
			t.Errorf("%+v", it)
		}
	}
}

func TestPlanDefendsAgainstAuthorSeries(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("Angie Thomas/On the Come Up.epub", "On the Come Up", "Angie Thomas")
	e.epub("Angie Thomas/Angie Thomas/01 - Wrong.epub", "Wrong", "Angie Thomas")
	e.epub("Tolkien, J.R.R./Tolkien, J.R.R./02 - Sorted.epub", "Sorted", "J. R. R. Tolkien")
	e.scanAll()
	// Rows an earlier scan made: the author's name as series, with a number.
	e.exec(`INSERT INTO series (library_id, scan_key, title, sort_title) VALUES (?, 'x', 'Angie Thomas', 'Angie Thomas')`, e.libID)
	e.exec(`UPDATE books SET series_id = (SELECT id FROM series WHERE scan_key = 'x'), number = 1 WHERE path LIKE '%On the Come Up.epub'`)
	e.exec(`INSERT INTO series (library_id, scan_key, title, sort_title) VALUES (?, 'y', 'Tolkien, J.R.R.', 'Tolkien, J.R.R.')`, e.libID)
	e.exec(`UPDATE books SET series_id = (SELECT id FROM series WHERE scan_key = 'y'), number = 2 WHERE path LIKE '%Sorted.epub'`)
	p := e.plan()
	m := byFrom(p)
	if it, ok := m["Angie Thomas/On the Come Up.epub"]; ok {
		t.Errorf("one-shot should be unchanged: %+v", it)
	}
	if it := m["Angie Thomas/Angie Thomas/01 - Wrong.epub"]; it.To != "Angie Thomas/Wrong (2000).epub" && it.To != "Angie Thomas/Wrong.epub" {
		t.Errorf("author folder twice: %+v", it)
	}
	if it := m["Tolkien, J.R.R./Tolkien, J.R.R./02 - Sorted.epub"]; it.To != "J. R. R. Tolkien/Sorted.epub" {
		t.Errorf("sorted form: %+v", it)
	}
}

func TestPlanPrefersTheAuthorOverTheIllustrator(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	// The illustrator is stored before the author (lower author id, first in the file).
	mediatest.Write(t, e.root, "Misc/Gods.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "Greek Gods", Authors: []string{"John Rocco", "Rick Riordan"}, Roles: []string{"ill", "aut"}}))
	e.scanAll()
	if it := byFrom(e.plan())["Misc/Gods.epub"]; it.To != "Rick Riordan/Greek Gods.epub" {
		t.Errorf("%+v", it)
	}
	var role string
	e.db.QueryRow(`SELECT ba.role FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE a.name = 'John Rocco'`).Scan(&role)
	if role != "illustrator" {
		t.Errorf("role %q", role)
	}
}

func TestPlanKeepsFileOrderWhenRolesAreEqual(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("a/Other.epub", "Other", "Zed Zoe") // gets the lower author id
	mediatest.Write(t, e.root, "b/Joint.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "Joint", Authors: []string{"Zed Zoe", "Amy Ames"}}))
	mediatest.Write(t, e.root, "c/Joint2.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "Joint2", Authors: []string{"Zed Zoe", "Amy Ames"}}))
	e.scanAll()
	e.exec(`DELETE FROM book_authors WHERE book_id IN (SELECT id FROM books WHERE title = 'Joint')`)
	// Re-insert in file order, the later author having the lower id.
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) SELECT b.id, a.id, 'author' FROM books b, authors a WHERE b.title = 'Joint' AND a.name = 'Amy Ames'`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) SELECT b.id, a.id, 'author' FROM books b, authors a WHERE b.title = 'Joint' AND a.name = 'Zed Zoe'`)
	if it := byFrom(e.plan())["b/Joint.epub"]; it.To != "Amy Ames/Joint.epub" {
		t.Errorf("first inserted wins: %+v", it)
	}
}

func TestScanOneShotFoldersHaveNoSeries(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	mediatest.Write(t, e.root, "_oneshots/Rick Riordan/Gods.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "Greek Gods", Authors: []string{"John Rocco", "Rick Riordan"}, Roles: []string{"ill", "aut"},
		Series: "Rick Riordan", SeriesIndex: "1"}))
	e.epub("_oneshots/Angie Thomas/On the Come Up.epub", "On the Come Up", "Angie Thomas")
	e.scanAll()
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM series`).Scan(&n)
	if n != 0 {
		t.Errorf("%d series", n)
	}
	m := byFrom(e.plan())
	if it := m["_oneshots/Rick Riordan/Gods.epub"]; it.To != "Rick Riordan/Greek Gods.epub" {
		t.Errorf("%+v", it)
	}
	if it := m["_oneshots/Angie Thomas/On the Come Up.epub"]; it.To != "Angie Thomas/On the Come Up.epub" {
		t.Errorf("%+v", it)
	}
}

func TestPlanTrimsLongTitles(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("x/Beikost.epub", "Breifrei oder Löffel: Das Grundlagenbuch für den Beikoststart, mit vielen Rezepten und Tipps für Eltern", "Anna Autor")
	e.epub("x/Garen.epub", "Garen: First Shield", "Anna Autor")
	e.scanAll()
	m := byFrom(e.plan())
	if it := m["x/Beikost.epub"]; it.To != "Anna Autor/Breifrei oder Löffel.epub" {
		t.Errorf("%+v", it)
	}
	if it := m["x/Garen.epub"]; it.To != "Anna Autor/Garen꞉ First Shield.epub" {
		t.Errorf("%+v", it)
	}
}

func TestApplyDetachesAuthorNamedSeries(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.epub("_oneshots/Angie Thomas/On the Come Up.epub", "On the Come Up", "Angie Thomas")
	e.epub("misc/Dune.epub", "Dune", "Frank Herbert")
	e.scanAll()
	// What an old scan left behind: a series named after the author, with the book in it.
	e.exec(`INSERT INTO series (library_id, scan_key, title, sort_title) VALUES (?, 'old', 'Angie Thomas', 'Angie Thomas')`, e.libID)
	e.exec(`UPDATE books SET series_id = (SELECT id FROM series WHERE scan_key = 'old'), number = 1 WHERE path LIKE '%Come Up.epub'`)
	if _, err := e.svc.Start(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	if st := e.wait(); st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if !e.exists("Angie Thomas/On the Come Up.epub") {
		t.Fatal("not moved")
	}
	var sid sql.NullInt64
	var num sql.NullFloat64
	if err := e.db.QueryRow(`SELECT series_id, number FROM books WHERE path LIKE '%Come Up.epub'`).Scan(&sid, &num); err != nil {
		t.Fatal(err)
	}
	if sid.Valid || num.Valid {
		t.Errorf("book still has series %v number %v", sid, num)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM series`).Scan(&n)
	if n != 0 {
		t.Errorf("%d series left", n)
	}
}

// A library without rows in library_paths has its root_path as its only folder.
func TestPlanFallsBackToTheRootPath(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.books()
	e.exec(`DELETE FROM library_paths WHERE library_id = ?`, e.libID)
	p := e.plan()
	if p.Counts.Unchanged != 1 || p.Counts.Rename != 1 || p.Counts.Convert != 1 || p.Counts.Conflict != 0 {
		t.Fatalf("counts %+v, items %+v", p.Counts, p.Items)
	}
	if it := byFrom(p)["misc/dune.epub"]; it.To != "Frank Herbert/Dune.epub" {
		t.Errorf("rename: %+v", it)
	}
}
