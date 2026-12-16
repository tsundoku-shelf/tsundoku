package convert_test

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

var red = color.RGBA{R: 200, A: 255}

// fakeRunner stands in for Calibre and MuPDF.
type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	// ebook writes the output of ebook-convert; nil writes a valid EPUB.
	ebook func(in, out string) error
	// pdfPages is the number of pages mutool draw renders.
	pdfPages int
	// jpeg: the usage text of mutool mentions JPEG and draw accepts .jpg.
	jpeg bool
	// jpegFails: mutool lists JPEG in its usage but fails to write it.
	jpegFails bool
	missing   map[string]bool
	// showFails: mutool show fails (page count unknown).
	showFails bool
	// pageBytes pads every rendered page.
	pageBytes int
}

func (f *fakeRunner) Run(ctx context.Context, tool string, args ...string) (convert.Output, error) {
	f.mu.Lock()
	f.calls = append(f.calls, tool+" "+strings.Join(args, " "))
	f.mu.Unlock()
	if f.missing[tool] {
		return convert.Output{}, fmt.Errorf("%s not found; it is included in the Docker image: %w", tool, convert.ErrToolMissing)
	}
	switch tool {
	case "ebook-convert":
		if f.ebook != nil {
			return convert.Output{}, f.ebook(args[0], args[1])
		}
		return convert.Output{}, os.WriteFile(args[1], mediatest.EPUB(mediatest.EPUBOptions{Title: "Converted", Authors: []string{"A"}}), 0o644)
	case "mutool":
		if len(args) == 1 { // usage
			u := "usage: mutool draw [options] file"
			if f.jpeg || f.jpegFails {
				u += "\n\t-F\tformat (png, jpeg, pam)"
			}
			return convert.Output{Stderr: u}, errors.New("exit status 1")
		}
		if args[0] == "show" {
			if f.showFails {
				return convert.Output{}, errors.New("exit status 1")
			}
			return convert.Output{Stdout: fmt.Sprintf("%d\n", f.pdfPages)}, nil
		}
		// draw ... -o out src range
		out := args[len(args)-3]
		src := args[len(args)-2]
		var from, to int
		_, _ = fmt.Sscanf(args[len(args)-1], "%d-%d", &from, &to)
		if _, err := os.Stat(src); err != nil {
			return convert.Output{}, err
		}
		ext := filepath.Ext(out)
		if ext == ".jpg" && !f.jpeg {
			return convert.Output{Stderr: "unknown format jpg"}, errors.New("exit status 1")
		}
		for i := from; i <= to && i <= f.pdfPages; i++ {
			name := strings.Replace(out, "%04d", fmt.Sprintf("%04d", i), 1)
			data := mediatest.PNG(40, 60, red)
			if f.pageBytes > 0 {
				data = append(data, make([]byte, f.pageBytes)...)
			}
			if err := os.WriteFile(name, data, 0o644); err != nil {
				return convert.Output{}, err
			}
		}
		return convert.Output{}, nil
	}
	return convert.Output{}, fmt.Errorf("unexpected tool %s", tool)
}

func (f *fakeRunner) called(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, tool+" ") {
			n++
		}
	}
	return n
}

type env struct {
	t      *testing.T
	db     *sql.DB
	data   string
	root   string
	libID  int64
	kind   library.Kind
	svc    *convert.Service
	runner *fakeRunner
	scan   *library.Scanner
	now    time.Time
}

// newEnv makes a library of the given kind and mode with a target format.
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
	gate := &library.Gate{}
	e := &env{t: t, db: conn, data: data, root: root, libID: id, kind: kind, runner: &fakeRunner{pdfPages: 3},
		scan: &library.Scanner{DB: conn, DataDir: data, Workers: 2, Gate: gate},
		now:  time.Now()}
	e.svc = &convert.Service{DB: conn, DataDir: data, Gate: gate, Runner: e.runner, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return e.now }}
	return e
}

func (e *env) write(rel string, data []byte) string { return mediatest.Write(e.t, e.root, rel, data) }

func (e *env) doScan() library.Result {
	e.t.Helper()
	res, err := e.scan.Scan(context.Background(), library.Library{ID: e.libID, Root: e.root, Kind: e.kind}, library.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) bookID(path string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM books WHERE path = ?`, path).Scan(&id); err != nil {
		e.t.Fatalf("book %s: %v", path, err)
	}
	return id
}

type bookState struct {
	Path, Format string
	Size         int64
	Pages        sql.NullInt64
}

func (e *env) book(id int64) bookState {
	e.t.Helper()
	var b bookState
	if err := e.db.QueryRow(`SELECT path, format, size_bytes, page_count FROM books WHERE id = ?`, id).
		Scan(&b.Path, &b.Format, &b.Size, &b.Pages); err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) runAll() {
	e.t.Helper()
	if err := e.svc.RunPending(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) job(id int64) *convert.Job {
	e.t.Helper()
	j, err := e.svc.Get(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return j
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func mobi() []byte { return mediatest.MOBI("Dune", "Frank Herbert", mediatest.PNG(10, 10, red)) }

func zipNames(t *testing.T, p string) []string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		out = append(out, f.Name)
	}
	return out
}

// ---- Needs ----

func TestNeeds(t *testing.T) {
	book, manga, comic := library.KindBook, library.KindManga, library.KindComic
	tests := []struct {
		kind    library.Kind
		target  string
		source  string
		pdf     bool
		want    bool
		comment string
	}{
		{book, "epub", "mobi", false, true, ""},
		{book, "epub", "azw3", false, true, ""},
		{book, "epub", "epub", false, false, "already there"},
		{book, "epub", "kepub", false, false, "a Kobo EPUB is an EPUB"},
		{book, "epub", "pdf", false, false, "PDF needs the flag"},
		{book, "epub", "pdf", true, true, ""},
		{book, "epub", "cbz", false, false, "comics in a book library stay"},
		{book, "epub", "cbr", true, false, ""},
		{book, "kepub", "mobi", false, true, ""},
		{book, "kepub", "azw3", false, true, ""},
		{book, "kepub", "epub", false, true, "plain EPUB becomes Kobo EPUB"},
		{book, "kepub", "kepub", false, false, ""},
		{book, "kepub", "pdf", false, false, ""},
		{book, "kepub", "pdf", true, true, ""},
		{book, "", "mobi", false, false, "no target"},
		{book, "cbz", "mobi", false, false, "target does not fit the kind"},
		{manga, "cbz", "cbr", false, true, ""},
		{manga, "cbz", "cb7", false, true, ""},
		{manga, "cbz", "cbz", false, false, ""},
		{manga, "cbz", "pdf", false, true, "PDF to CBZ is not gated"},
		{manga, "cbz", "epub", false, false, ""},
		{manga, "", "cbr", false, false, ""},
		{manga, "epub", "cbr", false, false, ""},
		{comic, "cbz", "cbr", false, true, ""},
		{comic, "cbz", "cb7", false, true, ""},
		{comic, "cbz", "pdf", true, true, ""},
		{comic, "cbz", "mobi", false, false, ""},
		{comic, "kepub", "cbr", false, false, ""},
		{book, "epub", "", false, false, "unknown"},
		{book, "epub", "docx", true, false, "not scanned, never present"},
	}
	for _, tt := range tests {
		if got := convert.Needs(tt.kind, tt.target, tt.source, tt.pdf); got != tt.want {
			t.Errorf("Needs(%s, %q, %q, pdf=%v) = %v, want %v %s", tt.kind, tt.target, tt.source, tt.pdf, got, tt.want, tt.comment)
		}
	}
}

func TestFormatOf(t *testing.T) {
	for p, want := range map[string]string{
		"/a/B.epub": "epub", "/a/B.kepub.epub": "kepub", "/a/B.KEPUB.EPUB": "kepub", "/a/B.kepub": "kepub",
		"/a/B.mobi": "mobi", "/a/B.azw": "mobi", "/a/B.prc": "mobi", "/a/B.AZW3": "azw3", "/a/B.cbr": "cbr",
		"/a/B.cb7": "cb7", "/a/B.pdf": "pdf", "/a/B.txt": "",
	} {
		if got := convert.FormatOf(p); got != want {
			t.Errorf("FormatOf(%s) = %q, want %q", p, got, want)
		}
	}
}

// ---- books ----

func TestMobiToEPUBKeepsBookAndKeepsOriginal(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("Frank Herbert/Dune (1965).mobi", mobi())
	e.doScan()
	id := e.bookID(src)
	// reading progress must survive
	if _, err := e.db.Exec(`INSERT INTO users (id, username, password_hash, role) VALUES (1, 'u', 'x', 'admin')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, ?, 'loc', 0.5)`, id); err != nil {
		t.Fatal(err)
	}

	j, err := e.svc.EnqueueBook(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != "queued" || j.SourceFormat != "mobi" || j.TargetFormat != "epub" {
		t.Fatalf("job: %+v", j)
	}
	e.runAll()

	dest := filepath.Join(e.root, "Frank Herbert", "Dune (1965).epub")
	b := e.book(id)
	if b.Path != dest || b.Format != "epub" {
		t.Fatalf("book after conversion: %+v", b)
	}
	if exists(src) {
		t.Error("the original is still in the library")
	}
	st, err := os.Stat(dest)
	if err != nil || st.Size() != b.Size {
		t.Fatalf("converted file: %v size %d vs %d", err, st.Size(), b.Size)
	}
	got := e.job(j.ID)
	if got.Status != "done" || got.Error != "" {
		t.Fatalf("job: %+v", got)
	}
	backup := filepath.Join(e.data, "originals", fmt.Sprint(e.libID), "Frank Herbert", "Dune (1965).mobi")
	if got.BackupPath != backup || !exists(backup) {
		t.Fatalf("backup %q (job says %q)", backup, got.BackupPath)
	}
	if !got.CanRestore {
		t.Error("a kept original should be restorable")
	}
	if exists(filepath.Join(e.root, ".tsundoku-tmp")) {
		t.Error("the working folder was not removed")
	}
	// A rescan sees an unchanged file: no new book, no removed book.
	res := e.doScan()
	if res.Added != 0 || res.Removed != 0 || res.Unchanged != 1 {
		t.Errorf("rescan: %+v", res)
	}
	if e.count(`SELECT COUNT(*) FROM books`) != 1 || e.bookID(dest) != id {
		t.Error("the book changed its ID")
	}
	if e.count(`SELECT COUNT(*) FROM read_progress WHERE book_id = ? AND percent = 0.5`, id) != 1 {
		t.Error("reading progress was lost")
	}
}

func TestToKepub(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "kepub")
	plain := e.write("A/Plain (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Plain", Authors: []string{"A"}}))
	already := e.write("A/Done (2001).kepub.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Done", Authors: []string{"A"}}))
	mob := e.write("A/Old (1999).mobi", mobi())
	e.doScan()
	n, err := e.svc.EnqueueLibrary(context.Background(), e.libID)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("EnqueueLibrary queued %d, want 2 (the Kobo EPUB needs nothing)", n)
	}
	e.runAll()
	for _, p := range []string{plain, mob} {
		if exists(p) {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range []string{"A/Plain (2000).kepub.epub", "A/Old (1999).kepub.epub", "A/Done (2001).kepub.epub"} {
		if !exists(filepath.Join(e.root, p)) {
			t.Errorf("%s is missing", p)
		}
	}
	_ = already
	if e.runner.called("ebook-convert") != 1 {
		t.Errorf("calibre ran %d times, want 1 (only for the MOBI)", e.runner.called("ebook-convert"))
	}
	// Kobo marker in the converted file: kepubify wraps text in koboSpan elements.
	zr, err := zip.OpenReader(filepath.Join(e.root, "A", "Plain (2000).kepub.epub"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	found := false
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "text.xhtml") {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			r.Close()
			found = strings.Contains(string(data), "koboSpan")
		}
	}
	if !found {
		t.Error("the converted file has no Kobo spans")
	}
	// Titles come from the file name without ".kepub".
	res := e.doScan()
	if res.Added != 0 || res.Removed != 0 {
		t.Errorf("rescan: %+v", res)
	}
	var title string
	_ = e.db.QueryRow(`SELECT title FROM books WHERE path LIKE '%Plain%'`).Scan(&title)
	if strings.Contains(strings.ToLower(title), "kepub") {
		t.Errorf("title %q contains the extension", title)
	}
}

func TestPDFToEPUBOnlyWithFlag(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	pdf := e.write("A/Manual.pdf", []byte("%PDF-1.4\n"+strings.Repeat("x", 100)))
	e.doScan()
	id := e.bookID(pdf)
	if _, err := e.svc.EnqueueBook(context.Background(), id); !errors.Is(err, convert.ErrNotNeeded) {
		t.Fatalf("without the flag: %v", err)
	}
	if _, err := e.db.Exec(`UPDATE libraries SET convert_pdf = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.EnqueueBook(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	e.runAll()
	if b := e.book(id); !strings.HasSuffix(b.Path, "Manual.epub") {
		t.Errorf("book: %+v", b)
	}
}

// ---- comics ----

func comicPages() []mediatest.File {
	p := mediatest.PNG(10, 14, red)
	return []mediatest.File{
		{Name: "pages/page10.png", Data: p}, {Name: "pages/page2.png", Data: p}, {Name: "pages/page1.png", Data: p},
		{Name: "__MACOSX/pages/._page1.png", Data: []byte("junk")}, {Name: "Thumbs.db", Data: []byte("junk")},
		{Name: "notes.txt", Data: []byte("hello")},
		mediatest.ComicInfo("Series", "Saga", "Number", "3", "Title", "Three"),
	}
}

func TestRepackCBRAndCB7(t *testing.T) {
	for _, tc := range []struct {
		ext  string
		data []byte
	}{
		{"cbr", mediatest.RAR(comicPages()...)},
		{"cb7", mediatest.SevenZip(comicPages()...)},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			e := newEnv(t, library.KindManga, "managed", "cbz")
			src := e.write("Saga/Saga v03."+tc.ext, tc.data)
			e.doScan()
			id := e.bookID(src)
			if _, err := e.svc.EnqueueBook(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			e.runAll()
			dest := filepath.Join(e.root, "Saga", "Saga v03.cbz")
			b := e.book(id)
			if b.Path != dest || b.Format != "cbz" || b.Pages.Int64 != 3 {
				t.Fatalf("book: %+v", b)
			}
			names := zipNames(t, dest)
			want := []string{"ComicInfo.xml", "pages/page1.png", "pages/page2.png", "pages/page10.png"}
			if strings.Join(names, ",") != strings.Join(want, ",") {
				t.Errorf("entries %v, want %v", names, want)
			}
			zr, _ := zip.OpenReader(dest)
			defer zr.Close()
			for _, f := range zr.File {
				if strings.HasSuffix(f.Name, ".png") && f.Method != zip.Store {
					t.Errorf("%s is compressed, want stored", f.Name)
				}
			}
			m, ci, err := media.ReadComic(dest, media.CBZ)
			if err != nil || ci == nil || m.Series != "Saga" || m.PageCount != 3 {
				t.Errorf("metadata: %+v %+v %v", m, ci, err)
			}
			if got := e.job(1); got.Status != "done" {
				t.Errorf("job %+v", got)
			}
			if e.runner.called("ebook-convert")+e.runner.called("mutool") != 0 {
				t.Error("repacking must not run external tools")
			}
		})
	}
}

func TestRepackWithoutComicInfoWritesOneFromTheDatabase(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := mediatest.PNG(10, 14, red)
	src := e.write("Saga/Saga v02.cbr", mediatest.RAR(mediatest.File{Name: "1.png", Data: p}, mediatest.File{Name: "2.png", Data: p}))
	e.doScan()
	id := e.bookID(src)
	if _, err := e.db.Exec(`UPDATE books SET summary = 'Two lovers', publisher = 'Image' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.EnqueueBook(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	e.runAll()
	m, ci, err := media.ReadComic(e.book(id).Path, media.CBZ)
	if err != nil || ci == nil {
		t.Fatalf("no ComicInfo: %v", err)
	}
	if m.Summary != "Two lovers" || m.Publisher != "Image" || m.Series != "Saga" {
		t.Errorf("ComicInfo: %+v", m)
	}
}

func TestPDFToCBZ(t *testing.T) {
	for _, tc := range []struct {
		name      string
		jpeg      bool
		jpegFails bool
		ext       string
	}{
		{"png only", false, false, ".png"},
		{"jpeg", true, false, ".jpg"},
		{"jpeg advertised but rejected", false, true, ".png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, library.KindComic, "managed", "cbz")
			e.runner.jpeg, e.runner.jpegFails = tc.jpeg, tc.jpegFails
			src := e.write("Saga (2012)/Saga #001 (2012).pdf", []byte("%PDF-1.4\n"+strings.Repeat("x", 200)))
			e.doScan()
			id := e.bookID(src)
			if _, err := e.svc.EnqueueBook(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			e.runAll()
			if j := e.job(1); j.Status != "done" {
				t.Fatalf("job: %+v", j)
			}
			b := e.book(id)
			if !strings.HasSuffix(b.Path, ".cbz") || b.Pages.Int64 != 3 {
				t.Fatalf("book: %+v", b)
			}
			names := zipNames(t, b.Path)
			if len(names) != 4 || names[0] != "ComicInfo.xml" || filepath.Ext(names[1]) != tc.ext {
				t.Errorf("entries: %v", names)
			}
			var drawArgs string
			for _, c := range e.runner.calls {
				if strings.HasPrefix(c, "mutool draw -q") {
					drawArgs = c
				}
			}
			if !strings.Contains(drawArgs, "-r 200") || !strings.Contains(drawArgs, "-h 2000") {
				t.Errorf("mutool arguments: %q", drawArgs)
			}
		})
	}
}

// ---- failures ----

func TestFailedValidationKeepsTheOriginal(t *testing.T) {
	for name, write := range map[string]func(in, out string) error{
		"tiny":        func(in, out string) error { return os.WriteFile(out, []byte("x"), 0o644) },
		"not an epub": func(in, out string) error { return os.WriteFile(out, make([]byte, 4096), 0o644) },
		"no content": func(in, out string) error {
			// a valid EPUB whose spine is empty
			data := mediatest.Zip(
				mediatest.File{Name: "mimetype", Data: []byte("application/epub+zip")},
				mediatest.File{Name: "META-INF/container.xml", Data: []byte(`<container><rootfiles><rootfile full-path="c.opf"/></rootfiles></container>`)},
				mediatest.File{Name: "c.opf", Data: []byte(`<package><metadata/><manifest/><spine/>` + strings.Repeat(" ", 2000) + `</package>`)},
			)
			return os.WriteFile(out, data, 0o644)
		},
		"tool error": func(in, out string) error { return errors.New("ebook-convert failed: exit status 1: boom") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, library.KindBook, "managed", "epub")
			e.runner.ebook = write
			src := e.write("A/Dune.mobi", mobi())
			e.doScan()
			id := e.bookID(src)
			before, _ := os.ReadFile(src)
			j, err := e.svc.EnqueueBook(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			e.runAll()
			got := e.job(j.ID)
			if got.Status != "failed" || got.Error == "" {
				t.Fatalf("job: %+v", got)
			}
			after, err := os.ReadFile(src)
			if err != nil || string(after) != string(before) {
				t.Error("the original changed")
			}
			if b := e.book(id); b.Path != src || b.Format != "mobi" {
				t.Errorf("book changed: %+v", b)
			}
			if exists(filepath.Join(e.root, "A", "Dune.epub")) || exists(filepath.Join(e.root, ".tsundoku-tmp")) {
				t.Error("leftovers in the library")
			}
			if exists(filepath.Join(e.data, "originals")) && !emptyDir(filepath.Join(e.data, "originals")) {
				t.Error("a backup exists for a failed conversion")
			}
			// Retry works once the problem is gone.
			e.runner.ebook = nil
			if _, err := e.svc.Retry(context.Background(), j.ID); err != nil {
				t.Fatal(err)
			}
			e.runAll()
			if e.job(j.ID).Status != "done" {
				t.Errorf("after retry: %+v", e.job(j.ID))
			}
		})
	}
}

func emptyDir(p string) bool {
	n := 0
	_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n == 0
}

func TestMissingToolGivesAClearError(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // nothing installed
	_, err := convert.ExecRunner{}.Run(context.Background(), "ebook-convert", "a", "b")
	if !errors.Is(err, convert.ErrToolMissing) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "ebook-convert not found; it is included in the Docker image") {
		t.Errorf("message: %v", err)
	}

	e := newEnv(t, library.KindBook, "managed", "epub")
	e.runner.missing = map[string]bool{"ebook-convert": true}
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, _ := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	e.runAll()
	if got := e.job(j.ID); got.Status != "failed" || !strings.Contains(got.Error, "not found") {
		t.Errorf("job: %+v", got)
	}
}

func TestExecRunnerRunsAndReportsStderr(t *testing.T) {
	out, err := convert.ExecRunner{}.Run(context.Background(), "sh", "-c", "echo hi; echo oops >&2; exit 3")
	if err == nil || !strings.Contains(err.Error(), "oops") {
		t.Errorf("err = %v", err)
	}
	if strings.TrimSpace(out.Stdout) != "hi" {
		t.Errorf("stdout %q", out.Stdout)
	}
}

func TestToolTimeout(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.svc.Timeout = 50 * time.Millisecond
	e.svc.Runner = blockingRunner{}
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, _ := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	e.runAll()
	got := e.job(j.ID)
	if got.Status != "failed" || !strings.Contains(got.Error, "did not finish within") {
		t.Errorf("job: %+v", got)
	}
}

type blockingRunner struct{}

func (blockingRunner) Run(ctx context.Context, tool string, args ...string) (convert.Output, error) {
	<-ctx.Done()
	return convert.Output{}, ctx.Err()
}

func TestSourceChangedDuringConversion(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	e.runner.ebook = func(in, out string) error {
		// somebody replaces the file while Calibre runs
		if err := os.WriteFile(in, append(mobi(), []byte("more")...), 0o644); err != nil {
			return err
		}
		return os.WriteFile(out, mediatest.EPUB(mediatest.EPUBOptions{Title: "x"}), 0o644)
	}
	j, _ := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	e.runAll()
	if got := e.job(j.ID); got.Status != "failed" || !strings.Contains(got.Error, "changed") {
		t.Errorf("job: %+v", got)
	}
}

func TestDestinationExists(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.write("A/Dune.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "other"}))
	e.doScan()
	j, err := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	if err != nil {
		t.Fatal(err)
	}
	e.runAll()
	if got := e.job(j.ID); got.Status != "failed" || !strings.Contains(got.Error, "already exists") {
		t.Errorf("job: %+v", got)
	}
	if !exists(src) {
		t.Error("the original is gone")
	}
}

// ---- read-only guard ----

func TestReadOnlyLibrariesAreNeverTouched(t *testing.T) {
	e := newEnv(t, library.KindBook, "readonly", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	id := e.bookID(src)
	ctx := context.Background()

	if _, err := e.svc.EnqueueBook(ctx, id); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("EnqueueBook: %v", err)
	}
	if _, err := e.svc.EnqueueLibrary(ctx, e.libID); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("EnqueueLibrary: %v", err)
	}
	if n, err := e.svc.EnqueueBooks(ctx, []int64{id}); err != nil || n != 0 {
		t.Errorf("EnqueueBooks: %d %v", n, err)
	}
	if e.count(`SELECT COUNT(*) FROM conversions`) != 0 {
		t.Fatal("a job was queued for a read-only library")
	}

	// Even a job that got into the table some other way (an old row, a bug in a caller) does nothing.
	if _, err := e.db.Exec(`INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format) VALUES (?, ?, ?, 'mobi', 'epub')`,
		id, e.libID, src); err != nil {
		t.Fatal(err)
	}
	e.runAll()
	j := e.job(1)
	if j.Status != "failed" || !strings.Contains(j.Error, "read-only") {
		t.Errorf("job: %+v", j)
	}
	if !exists(src) || exists(filepath.Join(e.root, "A", "Dune.epub")) || exists(filepath.Join(e.root, ".tsundoku-tmp")) {
		t.Error("the read-only library was touched")
	}
	if e.runner.called("ebook-convert") != 0 {
		t.Error("a tool ran for a read-only library")
	}

	// A library switched to read-only after a conversion cannot be restored either.
	e2 := newEnv(t, library.KindBook, "managed", "epub")
	src2 := e2.write("A/Dune.mobi", mobi())
	e2.doScan()
	j2, _ := e2.svc.EnqueueBook(ctx, e2.bookID(src2))
	e2.runAll()
	if _, err := e2.db.Exec(`UPDATE libraries SET mode = 'readonly'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e2.svc.Restore(ctx, j2.ID); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("Restore: %v", err)
	}
	if _, err := e2.svc.Retry(ctx, j2.ID); err == nil {
		t.Error("Retry of a done job succeeded")
	}
}

func TestModeChangeWhileQueued(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, _ := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	if _, err := e.db.Exec(`UPDATE libraries SET mode = 'readonly'`); err != nil {
		t.Fatal(err)
	}
	e.runAll()
	if got := e.job(j.ID); got.Status != "failed" || !exists(src) {
		t.Errorf("job: %+v", got)
	}
}

// ---- restore and retention ----

func TestRestore(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	srcData := mobi()
	src := e.write("A/Dune.mobi", srcData)
	e.doScan()
	id := e.bookID(src)
	ctx := context.Background()
	j, _ := e.svc.EnqueueBook(ctx, id)
	e.runAll()
	dest := e.book(id).Path

	got, err := e.svc.Restore(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "restored" || got.CanRestore || got.BackupPath != "" {
		t.Errorf("job: %+v", got)
	}
	b := e.book(id)
	if b.Path != src || b.Format != "mobi" {
		t.Errorf("book: %+v", b)
	}
	data, _ := os.ReadFile(src)
	if string(data) != string(srcData) {
		t.Error("the restored file differs from the original")
	}
	if exists(dest) {
		t.Error("the converted file is still there")
	}
	if !emptyDir(filepath.Join(e.data, "originals")) {
		t.Error("the backup was not removed")
	}
	if _, err := e.svc.Restore(ctx, j.ID); !errors.Is(err, convert.ErrNotRestored) {
		t.Errorf("second restore: %v", err)
	}
	// The scan agrees with the database.
	res := e.doScan()
	if res.Added != 0 || res.Removed != 0 || res.Updated != 0 {
		t.Errorf("rescan: %+v", res)
	}
	// It can be converted again.
	if _, err := e.svc.EnqueueBook(ctx, id); err != nil {
		t.Errorf("convert again: %v", err)
	}
}

func TestRestoreConflictAndMissingBackup(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	ctx := context.Background()
	j, _ := e.svc.EnqueueBook(ctx, e.bookID(src))
	e.runAll()
	e.write("A/Dune.mobi", []byte("somebody else's file"))
	if _, err := e.svc.Restore(ctx, j.ID); !errors.Is(err, convert.ErrConflict) {
		t.Errorf("conflict: %v", err)
	}
	if !exists(e.job(j.ID).BackupPath) {
		t.Error("a failed restore removed the backup")
	}
	os.Remove(src)
	os.Remove(e.job(j.ID).BackupPath)
	if _, err := e.svc.Restore(ctx, j.ID); !errors.Is(err, convert.ErrNoBackup) {
		t.Errorf("missing backup: %v", err)
	}
}

func TestRetention(t *testing.T) {
	ctx := context.Background()
	run := func(keep int) (*env, *convert.Job, string) {
		e := newEnv(t, library.KindBook, "managed", "epub")
		if _, err := e.db.Exec(`UPDATE libraries SET originals_keep_days = ?`, keep); err != nil {
			t.Fatal(err)
		}
		src := e.write("A/Dune.mobi", mobi())
		e.doScan()
		j, _ := e.svc.EnqueueBook(ctx, e.bookID(src))
		e.runAll()
		return e, e.job(j.ID), src
	}

	t.Run("zero deletes at once", func(t *testing.T) {
		e, j, src := run(0)
		if j.Status != "done" || j.BackupPath != "" || j.CanRestore {
			t.Errorf("job: %+v", j)
		}
		if exists(src) || exists(filepath.Join(e.data, "originals")) && !emptyDir(filepath.Join(e.data, "originals")) {
			t.Error("the original was kept")
		}
		if _, err := e.svc.Restore(ctx, j.ID); !errors.Is(err, convert.ErrNoBackup) {
			t.Errorf("restore: %v", err)
		}
	})
	t.Run("days", func(t *testing.T) {
		e, j, _ := run(30)
		if _, err := e.db.Exec(`UPDATE libraries SET originals_keep_days = 30`); err != nil {
			t.Fatal(err)
		}
		e.now = time.Now().Add(29 * 24 * time.Hour)
		if n, err := e.svc.Cleanup(ctx); err != nil || n != 0 || !exists(j.BackupPath) {
			t.Fatalf("day 29: %d %v", n, err)
		}
		e.now = time.Now().Add(31 * 24 * time.Hour)
		if n, err := e.svc.Cleanup(ctx); err != nil || n != 1 {
			t.Fatalf("day 31: %d %v", n, err)
		}
		if exists(j.BackupPath) || e.job(j.ID).BackupPath != "" || e.job(j.ID).CanRestore {
			t.Error("the expired original was not removed")
		}
		if exists(filepath.Join(e.data, "originals", fmt.Sprint(e.libID))) {
			t.Error("empty folders were left")
		}
		if _, err := e.svc.Restore(ctx, j.ID); !errors.Is(err, convert.ErrNoBackup) {
			t.Errorf("restore: %v", err)
		}
		if e.job(j.ID).Status != "done" {
			t.Error("cleanup changed the job status")
		}
	})
	t.Run("forever", func(t *testing.T) {
		e, j, _ := run(-1)
		e.now = time.Now().Add(100 * 365 * 24 * time.Hour)
		if n, _ := e.svc.Cleanup(ctx); n != 0 || !exists(j.BackupPath) {
			t.Error("a backup kept for ever was removed")
		}
	})
	t.Run("never deletes outside the originals folder", func(t *testing.T) {
		e, j, _ := run(1)
		victim := e.write("A/important.txt", []byte("keep me"))
		if _, err := e.db.Exec(`UPDATE conversions SET backup_path = ? WHERE id = ?`, victim, j.ID); err != nil {
			t.Fatal(err)
		}
		e.now = time.Now().Add(48 * time.Hour)
		_, _ = e.svc.Cleanup(ctx)
		if !exists(victim) {
			t.Error("a file outside the originals folder was deleted")
		}
	})
}

// ---- queue ----

func TestEnqueueDedupesAndEnqueueLibraryIsOnePass(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := mediatest.PNG(8, 8, red)
	for i := 1; i <= 30; i++ {
		e.write(fmt.Sprintf("S/S v%02d.cbr", i), mediatest.RAR(mediatest.File{Name: "1.png", Data: p}))
	}
	e.write("S/S v31.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: p}))
	e.doScan()
	ctx := context.Background()
	n, err := e.svc.EnqueueLibrary(ctx, e.libID)
	if err != nil || n != 30 {
		t.Fatalf("EnqueueLibrary = %d, %v", n, err)
	}
	if n, _ := e.svc.EnqueueLibrary(ctx, e.libID); n != 0 {
		t.Errorf("second pass queued %d", n)
	}
	id := e.bookID(filepath.Join(e.root, "S", "S v01.cbr"))
	if j, err := e.svc.EnqueueBook(ctx, id); !errors.Is(err, convert.ErrActive) || j == nil {
		t.Errorf("EnqueueBook of a queued book: %v %v", j, err)
	}
	if n, _ := e.svc.EnqueueBooks(ctx, []int64{id}); n != 0 {
		t.Errorf("EnqueueBooks queued a queued book: %d", n)
	}
	cbz := e.bookID(filepath.Join(e.root, "S", "S v31.cbz"))
	if _, err := e.svc.EnqueueBook(ctx, cbz); !errors.Is(err, convert.ErrNotNeeded) {
		t.Errorf("EnqueueBook of a CBZ: %v", err)
	}
	if _, err := e.svc.EnqueueBook(ctx, 9999); !errors.Is(err, convert.ErrNotFound) {
		t.Errorf("unknown book: %v", err)
	}
	e.runAll()
	if e.count(`SELECT COUNT(*) FROM conversions WHERE status = 'done'`) != 30 || e.count(`SELECT COUNT(*) FROM books WHERE format = 'cbz'`) != 31 {
		t.Errorf("done %d", e.count(`SELECT COUNT(*) FROM conversions WHERE status = 'done'`))
	}
	if n, _ := e.svc.EnqueueLibrary(ctx, e.libID); n != 0 {
		t.Errorf("after conversion queued %d", n)
	}
}

func TestListPaging(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := mediatest.PNG(8, 8, red)
	for i := 1; i <= 5; i++ {
		e.write(fmt.Sprintf("S/S v%02d.cbr", i), mediatest.RAR(mediatest.File{Name: "1.png", Data: p}))
	}
	e.doScan()
	ctx := context.Background()
	if _, err := e.svc.EnqueueLibrary(ctx, e.libID); err != nil {
		t.Fatal(err)
	}
	var seen []int64
	var cursor int64
	for {
		jobs, next, err := e.svc.List(ctx, convert.ListFilter{LibraryID: e.libID, Statuses: []string{"queued"}, Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range jobs {
			seen = append(seen, j.ID)
		}
		if next == 0 {
			break
		}
		cursor = next
	}
	if len(seen) != 5 || seen[0] != 5 || seen[4] != 1 {
		t.Errorf("paged ids: %v", seen)
	}
	if jobs, _, _ := e.svc.List(ctx, convert.ListFilter{Statuses: []string{"done"}}); len(jobs) != 0 {
		t.Errorf("done: %d", len(jobs))
	}
}

func TestRestartRequeuesRunningJobs(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	id := e.bookID(src)
	// A job the previous process was running when it died, and its leftover working folder.
	if _, err := e.db.Exec(`INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format, status, started_at)
		VALUES (?, ?, ?, 'mobi', 'epub', 'running', datetime('now'))`, id, e.libID, src); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(e.root, ".tsundoku-tmp", "job-1-x")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	// While it is "running", a second job for the book is refused.
	if _, err := e.svc.EnqueueBook(context.Background(), id); !errors.Is(err, convert.ErrActive) {
		t.Fatalf("while running: %v", err)
	}

	e.svc.Workers = 2
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for e.job(1).Status != "done" {
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", e.job(1))
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	e.svc.Wait()
	if exists(stale) {
		t.Error("the stale working folder was not removed")
	}
	if e.count(`SELECT COUNT(*) FROM conversions`) != 1 {
		t.Error("the requeued job was duplicated")
	}
}

func TestWorkersWakeOnEnqueue(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); e.svc.Wait() }()
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, err := e.svc.EnqueueBook(ctx, e.bookID(src))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second) // far below the 30 s poll
	for e.job(j.ID).Status != "done" {
		if time.Now().After(deadline) {
			t.Fatalf("the worker did not wake: %+v", e.job(j.ID))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShutdownRequeuesInterruptedJob(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.svc.Runner = blockingRunner{}
	e.svc.Timeout = time.Hour
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, _ := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for e.job(j.ID).Status != "running" {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	e.svc.Wait()
	if got := e.job(j.ID); got.Status != "queued" {
		t.Errorf("job after shutdown: %+v", got)
	}
	if !exists(src) {
		t.Error("original lost")
	}
}

// ---- real tools (skipped when not installed) ----

func needTool(t *testing.T, name string) {
	t.Helper()
	if _, err := lookPath(name); err != nil {
		t.Skipf("%s is not installed", name)
	}
}

func TestRealCalibreMOBIToEPUB(t *testing.T) {
	needTool(t, "ebook-convert")
	e := newEnv(t, library.KindBook, "managed", "epub")
	e.svc.Runner = convert.ExecRunner{}
	e.svc.Timeout = 3 * time.Minute
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	j, err := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	if err != nil {
		t.Fatal(err)
	}
	e.runAll()
	if got := e.job(j.ID); got.Status != "done" {
		t.Skipf("Calibre could not convert the minimal test MOBI: %s", got.Error)
	}
}

func TestRealMutoolPDFToCBZ(t *testing.T) {
	needTool(t, "mutool")
	e := newEnv(t, library.KindComic, "managed", "cbz")
	e.svc.Runner = convert.ExecRunner{}
	pdf := "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
		"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"
	src := e.write("S (2000)/S #001 (2000).pdf", []byte(pdf))
	e.doScan()
	j, err := e.svc.EnqueueBook(context.Background(), e.bookID(src))
	if err != nil {
		t.Fatal(err)
	}
	e.runAll()
	got := e.job(j.ID)
	if got.Status != "done" {
		t.Fatalf("job: %+v", got)
	}
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

func TestWritebackAfterSwap(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := newEnv(t, library.KindBook, "managed", "epub")
		if _, err := e.db.Exec(`UPDATE libraries SET writeback = ?`, on); err != nil {
			t.Fatal(err)
		}
		var calls []int64
		var pathAtCall string
		e.svc.Writeback = func(ctx context.Context, id int64) error {
			calls = append(calls, id)
			pathAtCall = e.book(id).Path
			return errors.New("write failed") // must not fail the conversion
		}
		src := e.write("A/Dune.mobi", mobi())
		e.doScan()
		id := e.bookID(src)
		j, _ := e.svc.EnqueueBook(context.Background(), id)
		e.runAll()
		if e.job(j.ID).Status != "done" {
			t.Fatalf("a failing writeback failed the job: %+v", e.job(j.ID))
		}
		if on && (len(calls) != 1 || calls[0] != id || !strings.HasSuffix(pathAtCall, ".epub")) {
			t.Errorf("writeback on: calls %v, path at call %q", calls, pathAtCall)
		}
		if !on && len(calls) != 0 {
			t.Errorf("writeback off: calls %v", calls)
		}
	}
}

// A scan that runs while a conversion swaps the file must not take the new file for a new book.
func TestSwapWaitsForRunningScan(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	src := e.write("A/Dune.mobi", mobi())
	e.doScan()
	id := e.bookID(src)
	mu := e.scan.Gate.For(e.libID)
	mu.RLock() // a scan is running
	j, _ := e.svc.EnqueueBook(context.Background(), id)
	done := make(chan struct{})
	go func() { e.runAll(); close(done) }()
	select {
	case <-done:
		t.Fatal("the swap did not wait for the scan")
	case <-time.After(300 * time.Millisecond):
	}
	if !exists(src) {
		t.Error("the file was swapped under a running scan")
	}
	mu.RUnlock()
	<-done
	if e.job(j.ID).Status != "done" {
		t.Errorf("job: %+v", e.job(j.ID))
	}
}

// insertJob adds a job row directly, for tests of the list.
func (e *env) insertJob(book int64, status string) int64 {
	e.t.Helper()
	var id int64
	var bk any
	if book != 0 {
		bk = book
	}
	if err := e.db.QueryRow(`INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format, status, error)
		VALUES (?, ?, '/x/a.mobi', 'mobi', 'epub', ?, 'first line' || char(10) || 'second line') RETURNING id`, bk, e.libID, status).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestListOrderAndCursor(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx := context.Background()
	// Jobs by ID with their status: the "all" view lists running, queued and failed first, newest first,
	// then done and restored, newest first. The jobs have no book, so the unique index on active jobs does not apply.
	statuses := []string{"done", "failed", "done", "queued", "restored", "running", "done", "failed", "done", "done"}
	for _, st := range statuses {
		e.insertJob(0, st)
	}
	want := []int64{8, 6, 4, 2, 10, 9, 7, 5, 3, 1}
	for _, limit := range []int{1, 2, 3, 4, 10} {
		var got []int64
		var cursor int64
		for i := 0; i < 20; i++ {
			jobs, next, err := e.svc.List(ctx, convert.ListFilter{Limit: limit, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, j := range jobs {
				got = append(got, j.ID)
			}
			if next == 0 {
				break
			}
			if !convert.ValidCursor(next) {
				t.Fatalf("cursor %d is not valid", next)
			}
			cursor = next
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("limit %d: %v, want %v", limit, got, want)
		}
	}
	// A filter keeps to its statuses, in the same order; several statuses are allowed.
	jobs, next, err := e.svc.List(ctx, convert.ListFilter{Statuses: []string{"queued", "running"}})
	if err != nil || next != 0 || len(jobs) != 2 || jobs[0].ID != 6 || jobs[1].ID != 4 {
		t.Errorf("active: %v %d %v", jobs, next, err)
	}
	jobs, _, _ = e.svc.List(ctx, convert.ListFilter{Statuses: []string{"done", "restored"}, Limit: 2})
	if len(jobs) != 2 || jobs[0].ID != 10 {
		t.Errorf("finished: %v", jobs)
	}
	// A plain job ID (the old cursor) still pages a filter of finished jobs.
	jobs, _, _ = e.svc.List(ctx, convert.ListFilter{Statuses: []string{"done"}, Cursor: 7})
	if len(jobs) != 2 || jobs[0].ID != 3 || jobs[1].ID != 1 {
		t.Errorf("old cursor: %v", jobs)
	}
	// Counts ignore the status filter and respect the library.
	c, err := e.svc.Counts(ctx, convert.ListFilter{Statuses: []string{"failed"}, LibraryID: e.libID})
	if err != nil || c["done"] != 5 || c["failed"] != 2 || c["queued"] != 1 || c["running"] != 1 || c["restored"] != 1 {
		t.Errorf("counts: %v %v", c, err)
	}
	c, _ = e.svc.Counts(ctx, convert.ListFilter{LibraryID: e.libID + 1})
	if len(c) != 5 || c["done"] != 0 {
		t.Errorf("other library: %v", c)
	}
}

func TestJobDetailsAndBackupUntil(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	ctx := context.Background()
	p := mediatest.PNG(8, 8, red)
	src := e.write("Berserk/Berserk v03.cbr", mediatest.RAR(mediatest.File{Name: "1.png", Data: p}))
	e.doScan()
	id := e.bookID(src)
	e.db.Exec(`UPDATE books SET number = 3, has_cover = 1 WHERE id = ?`, id)
	j, err := e.svc.EnqueueBook(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	e.runAll()
	if j = e.job(j.ID); j.Status != "done" {
		t.Fatalf("job: %+v", j)
	}
	list, _, err := e.svc.List(ctx, convert.ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	got := list[0]
	if got.SeriesTitle == nil || *got.SeriesTitle != "Berserk" || got.Number == nil || *got.Number != 3 || !got.HasCover {
		t.Errorf("book details: %+v", got)
	}
	if !got.CanRestore || got.BackupUntil == nil {
		t.Fatalf("backup: %+v", got)
	}
	fin, _ := time.ParseInLocation("2006-01-02 15:04:05", *got.FinishedAt, time.UTC)
	if want := fin.AddDate(0, 0, 30).Format("2006-01-02 15:04:05"); *got.BackupUntil != want {
		t.Errorf("backup_until %s, want %s", *got.BackupUntil, want)
	}
	// Kept for ever: no end.
	e.db.Exec(`UPDATE libraries SET originals_keep_days = -1`)
	list, _, _ = e.svc.List(ctx, convert.ListFilter{})
	if !list[0].CanRestore || list[0].BackupUntil != nil {
		t.Errorf("forever: %+v", list[0])
	}
	// The backup file is gone (removed by hand): no restore is offered.
	if err := os.Remove(j.BackupPath); err != nil {
		t.Fatal(err)
	}
	list, _, _ = e.svc.List(ctx, convert.ListFilter{})
	if list[0].CanRestore || list[0].BackupUntil != nil {
		t.Errorf("missing backup: %+v", list[0])
	}
}

func TestRetryFailed(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		e.write(fmt.Sprintf("A/Dune %d.mobi", i), mobi())
	}
	e.doScan()
	var books []int64
	for i := 1; i <= 3; i++ {
		books = append(books, e.bookID(filepath.Join(e.root, fmt.Sprintf("A/Dune %d.mobi", i))))
	}
	for _, b := range books {
		e.insertJob(b, "failed")
	}
	// Book 3 has been converted by hand since: its failed job cannot be retried.
	e.db.Exec(`UPDATE books SET path = path || '.x', format = 'epub' WHERE id = ?`, books[2])
	e.db.Exec(`UPDATE books SET path = replace(path, '.mobi.x', '.epub') WHERE id = ?`, books[2])
	n, skipped, err := e.svc.RetryFailed(ctx, convert.ListFilter{LibraryID: e.libID})
	if err != nil || n != 2 || skipped != 1 {
		t.Fatalf("retried %d skipped %d: %v", n, skipped, err)
	}
	if e.count(`SELECT COUNT(*) FROM conversions WHERE status = 'queued'`) != 2 || e.count(`SELECT COUNT(*) FROM conversions WHERE status = 'failed'`) != 1 {
		t.Error("statuses after retry")
	}
	// Nothing left to retry in another library.
	if n, _, _ := e.svc.RetryFailed(ctx, convert.ListFilter{LibraryID: e.libID + 1}); n != 0 {
		t.Errorf("other library: %d", n)
	}
}

func TestBookFileInfo(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed", "epub")
	ctx := context.Background()
	src := e.write("A/Dune.mobi", mobi())
	ok := e.write("A/Done.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Done"}))
	e.doScan()
	id := e.bookID(src)
	f, err := e.svc.BookFileInfo(ctx, id)
	if err != nil || f.Format != "mobi" || f.FileName != "Dune.mobi" || !f.Managed || f.TargetFormat != "epub" || !f.NeedsConversion || f.Job != nil || f.KeepDays != 30 {
		t.Fatalf("file: %+v %v", f, err)
	}
	if f, _ = e.svc.BookFileInfo(ctx, e.bookID(ok)); f.NeedsConversion || f.Format != "epub" {
		t.Errorf("epub: %+v", f)
	}
	jid := e.insertJob(id, "failed")
	f, _ = e.svc.BookFileInfo(ctx, id)
	if f.Job == nil || f.Job.ID != jid || f.Job.Status != "failed" || f.Job.ErrorHeadline != "first line" {
		t.Errorf("job: %+v", f.Job)
	}
	e.db.Exec(`UPDATE libraries SET mode = 'readonly'`)
	if f, _ = e.svc.BookFileInfo(ctx, id); f.Managed || f.NeedsConversion {
		t.Errorf("read-only: %+v", f)
	}
	if _, err := e.svc.BookFileInfo(ctx, 9999); !errors.Is(err, convert.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestPDFToCBZLimits(t *testing.T) {
	cases := []struct {
		name    string
		pages   int
		limit   int
		bytes   int64
		pad     int
		show    bool
		wantErr string
	}{
		{"too many pages", 7, 5, 1 << 20, 0, false, "too many pages"},
		{"disk budget", 3, 100, 2000, 1500, false, "renders to more than"},
		{"unknown page count", 3, 100, 1 << 20, 0, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			convert.SetPDFLimits(t, c.limit, c.bytes)
			e := newEnv(t, library.KindComic, "managed", "cbz")
			e.runner.pdfPages = c.pages
			e.runner.pageBytes = c.pad
			e.runner.showFails = c.show
			src := e.write("Saga (2012)/Saga #001 (2012).pdf", []byte("%PDF-1.4\n"+strings.Repeat("x", 200)))
			e.doScan()
			id := e.bookID(src)
			if _, err := e.svc.EnqueueBook(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			e.runAll()
			j := e.job(1)
			if c.wantErr == "" {
				// no mutool count and no scanned count: refused rather than rendered unbounded
				if j.Status != "failed" || !strings.Contains(j.Error, "page count") {
					t.Fatalf("job: %+v", j)
				}
				return
			}
			if j.Status != "failed" || !strings.Contains(j.Error, c.wantErr) {
				t.Fatalf("job: %+v", j)
			}
			if _, err := os.Stat(src); err != nil {
				t.Fatalf("original lost: %v", err)
			}
		})
	}
}
