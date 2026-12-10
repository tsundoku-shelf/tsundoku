package metadata_test

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

// wbEnv has a managed, a read-only and a managed library with write-back off, each with one EPUB.
type wbEnv struct {
	*env
	roots map[int64]string
}

func newWBEnv(t *testing.T) *wbEnv {
	e := newEnv(t)
	e.svc.Writeback = &writeback.Writer{DB: e.db, DataDir: e.dir}
	w := &wbEnv{env: e, roots: map[int64]string{}}
	for _, l := range []struct {
		id        int64
		mode      string
		writeback int
	}{{3, "managed", 1}, {4, "readonly", 1}, {5, "managed", 0}} {
		root := t.TempDir()
		w.roots[l.id] = root
		exec(t, e.db, `INSERT INTO libraries (id, name, root_path, kind, mode, writeback) VALUES (?, ?, ?, 'book', ?, ?)`,
			l.id, "L"+l.mode, root, l.mode, l.writeback)
		mediatest.Write(t, root, "Author/Series/01 - Title.epub", mediatest.EPUB(mediatest.EPUBOptions{
			Title: "Title", Authors: []string{"Author"}, Series: "Series", SeriesIndex: "1"}))
		sc := &library.Scanner{DB: e.db, DataDir: e.dir}
		if _, err := sc.Scan(context.Background(), library.Library{ID: l.id, Root: root, Kind: library.KindBook}, library.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *wbEnv) bookIn(lib int64) metadata.Target {
	var id int64
	if err := w.db.QueryRow(`SELECT id FROM books WHERE library_id = ?`, lib).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return book(id)
}

func (w *wbEnv) seriesIn(lib int64) metadata.Target {
	var id int64
	if err := w.db.QueryRow(`SELECT id FROM series WHERE library_id = ?`, lib).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return series(id)
}

func TestWritebackOnlyForManagedLibraries(t *testing.T) {
	w := newWBEnv(t)
	for lib, want := range map[int64]int{3: 1, 4: 0, 5: 0} {
		n, err := w.svc.Queue.EnqueueWriteback(context.Background(), 0, w.bookIn(lib), w.seriesIn(lib))
		if err != nil {
			t.Fatal(err)
		}
		// the series of a managed library has a folder; the book counts as well
		if n != want*2 {
			t.Errorf("library %d: %d jobs queued, want %d", lib, n, want*2)
		}
	}
	if n := count(t, w.db, `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback'`); n != 2 {
		t.Errorf("jobs = %d", n)
	}
	// The whole-library action refuses read-only libraries and libraries with write-back off.
	if _, err := w.svc.WriteLibrary(context.Background(), 4); !errors.Is(err, metadata.ErrLibraryReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	if _, err := w.svc.WriteLibrary(context.Background(), 5); !errors.Is(err, metadata.ErrWritebackOff) {
		t.Errorf("switched off: %v", err)
	}
	if n, err := w.svc.WriteLibrary(context.Background(), 3); err != nil || n != 2 {
		t.Errorf("managed: %d %v", n, err)
	}
}

func TestWritebackDebounceAndDedupe(t *testing.T) {
	w := newWBEnv(t)
	ctx := context.Background()
	q := w.svc.Queue
	b := w.bookIn(3)
	enqueue := func() {
		t.Helper()
		if _, err := q.EnqueueWriteback(ctx, 30*time.Second, b); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() *metadata.Job {
		t.Helper()
		j, err := q.ClaimWriteback(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	start := w.now.Load()
	enqueue()
	w.now.Store(start + 29)
	if claim() != nil {
		t.Fatal("claimed before the delay is over")
	}
	enqueue() // another change: the wait starts again
	w.now.Store(start + 40)
	if claim() != nil {
		t.Fatal("a burst of edits must wait for the last one")
	}
	if n := count(t, w.db, `SELECT COUNT(*) FROM metadata_jobs`); n != 1 {
		t.Fatalf("%d jobs for one book", n)
	}
	w.now.Store(start + 60)
	j := claim()
	if j == nil || j.Kind != metadata.JobWriteback || j.Target != b {
		t.Fatalf("job: %+v", j)
	}
	// lookup workers never take it
	if other, _ := q.Claim(ctx); other != nil {
		t.Errorf("a lookup worker took a write-back: %+v", other)
	}

	// A change while it is written: it runs again afterwards, once.
	enqueue()
	if err := q.Complete(ctx, j); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.db, `SELECT COUNT(*) FROM metadata_jobs WHERE state = 'queued' AND kind = 'writeback'`); n != 1 {
		t.Fatalf("the change during the write was lost (%d queued)", n)
	}
	w.now.Store(start + 100)
	j = claim()
	if j == nil {
		t.Fatal("not queued again")
	}
	if err := q.Complete(ctx, j); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.db, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Errorf("%d jobs left", n)
	}
}

func TestLookupReplacesQueuedWriteback(t *testing.T) {
	w := newWBEnv(t)
	ctx := context.Background()
	b := w.bookIn(3)
	if _, err := w.svc.Queue.EnqueueWriteback(ctx, time.Minute, b); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Queue.Enqueue(ctx, metadata.JobRefresh, metadata.PriorityRequest, true, b); err != nil {
		t.Fatal(err)
	}
	if got := w.str(`SELECT kind || '/' || not_before FROM metadata_jobs`); got != "refresh/0" {
		t.Errorf("job = %q: a lookup must not wait for the write-back's delay", got)
	}
	// And a write-back does not replace a queued lookup.
	if _, err := w.svc.Queue.EnqueueWriteback(ctx, time.Minute, b); err != nil {
		t.Fatal(err)
	}
	if got := w.str(`SELECT kind FROM metadata_jobs`); got != "refresh" {
		t.Errorf("job = %q", got)
	}
}

type logCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func (l *logCounter) Enabled(context.Context, slog.Level) bool { return true }
func (l *logCounter) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	l.n[r.Message]++
	l.mu.Unlock()
	return nil
}
func (l *logCounter) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logCounter) WithGroup(string) slog.Handler      { return l }
func (l *logCounter) count(msg string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n[msg]
}

// Edits in the web UI end up in the file, once for a burst of them, and never in a read-only library.
func TestManualEditsAreWrittenDebounced(t *testing.T) {
	w := newWBEnv(t)
	logs := &logCounter{n: map[string]int{}}
	log := slog.New(logs)
	w.svc.Log = log
	w.svc.Writeback.Log = log
	w.svc.Queue.Now = nil // real time
	w.svc.WritebackDelay = time.Second
	w.start()
	ctx := context.Background()

	edit := func(lib int64, title string) {
		t.Helper()
		if err := w.svc.Edit(ctx, w.bookIn(lib), metadata.Patch{Title: &title}); err != nil {
			t.Fatal(err)
		}
	}
	for _, lib := range []int64{3, 4, 5} {
		edit(lib, "First edit")
		time.Sleep(100 * time.Millisecond)
		edit(lib, "Final title")
	}
	if n := count(t, w.db, `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback'`); n != 1 {
		t.Fatalf("%d write-back jobs queued, want one (managed library only, burst deduplicated)", n)
	}
	path := func(lib int64) string { return w.str(`SELECT path FROM books WHERE library_id = ?`, lib) }
	p := path(3)

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m, err := media.Read(p, media.EPUB); err == nil && m.Title == "Final title" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	m, err := media.Read(p, media.EPUB)
	if err != nil || m.Title != "Final title" {
		t.Fatalf("file not written: %v %+v", err, m)
	}
	w.idle()
	if n := logs.count("writeback: file updated"); n != 1 {
		t.Errorf("file rewritten %d times for a burst of two edits", n)
	}
	for _, lib := range []int64{4, 5} {
		m, _ := media.Read(path(lib), media.EPUB)
		if m.Title != "Title" {
			t.Errorf("library %d was written: %q", lib, m.Title)
		}
	}
	// A manual cover goes into the EPUB in its original resolution, not as thumbnail.
	big := mediatest.PNG(900, 1350, color.RGBA{10, 120, 40, 255})
	if err := w.svc.SetCoverImage(ctx, w.bookIn(3), big); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m, err := media.Read(p, media.EPUB); err == nil && len(m.Cover) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if m, _ := media.Read(p, media.EPUB); !bytes.Equal(m.Cover, big) {
		t.Errorf("the original cover (%d bytes) is not in the EPUB (%d bytes)", len(big), len(m.Cover))
	}
	orig := library.BookOriginalCoverPath(w.dir, w.bookIn(3).ID)
	if _, err := os.Stat(orig); err != nil {
		t.Fatalf("original not kept: %v", err)
	}
	// Resetting the cover removes the original with the thumbnail.
	if err := w.svc.Reset(ctx, w.bookIn(3), metadata.FieldCover); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orig); err == nil {
		t.Error("original cover not cleaned up on reset")
	}
}

// A cover that only exists as thumbnail (stored before originals were kept) is never written.
func TestWritebackWithoutOriginalLeavesCover(t *testing.T) {
	w := newWBEnv(t)
	b := w.bookIn(3)
	p := w.str(`SELECT path FROM books WHERE id = ?`, b.ID)
	exec(t, w.db, `UPDATE books SET has_cover = 1 WHERE id = ?`, b.ID)
	exec(t, w.db, `INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('book', ?, 'cover', '', 'manual')`, b.ID)
	thumb, _ := media.Thumbnail(mediatest.PNG(300, 450, color.RGBA{200, 0, 0, 255}))
	if err := os.MkdirAll(filepath.Dir(library.BookCoverPath(w.dir, b.ID)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(library.BookCoverPath(w.dir, b.ID), thumb, 0o644); err != nil {
		t.Fatal(err)
	}
	exec(t, w.db, `UPDATE books SET title = 'Other' WHERE id = ?`, b.ID)
	if _, err := w.svc.Writeback.WriteBook(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	m, _ := media.Read(p, media.EPUB)
	if m.Title != "Other" || len(m.Cover) != 0 {
		t.Errorf("title %q, cover %d bytes: the thumbnail must not be written", m.Title, len(m.Cover))
	}
}

// Confirming a match stores a new provider ID; that has to be written into the files even if the
// refresh that follows has no empty field to fill.
func TestResolveQueuesWritebackForNewProviderID(t *testing.T) {
	w := newWBEnv(t)
	w.enable(metadatatest.New("anilist").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "42", Title: "Series"}}))
	w.start()
	s := w.seriesIn(3)
	if _, err := w.svc.Resolve(context.Background(), s, "anilist", "set", "42"); err != nil {
		t.Fatal(err)
	}
	q := `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback' AND target_type = 'series' AND target_id = ?`
	deadline := time.Now().Add(10 * time.Second)
	for count(t, w.db, q, s.ID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no write-back queued after confirming a match that fills nothing")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := w.str(`SELECT value FROM series_provider_ids WHERE series_id = ? AND provider = 'anilist'`, s.ID); got != "42" {
		t.Errorf("provider id %q", got)
	}
}
