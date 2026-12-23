package library_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// volume is a comic archive with content of its own, so no two look like the same file.
func volume(n int) []byte {
	return mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(10+n, 30, blue)})
}

func (e *env) seriesID(title string) int64 {
	e.t.Helper()
	return int64(e.count(`SELECT id FROM series WHERE title = ?`, title))
}

func (e *env) scanSeries(id int64) library.Result {
	e.t.Helper()
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{SeriesID: id})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) has(path string) bool {
	e.t.Helper()
	return e.count(`SELECT COUNT(*) FROM books WHERE path = ?`, path) == 1
}

func TestSeriesScanMangaInEveryRoot(t *testing.T) {
	e := newEnv(t, library.KindManga)
	second := t.TempDir()
	e.lib.Roots = []string{e.root, second}
	e.write("Saga/Saga v01.cbz", volume(1))
	e.write("Other/Other v01.cbz", volume(2))
	mediatest.Write(t, second, "Unrelated/Unrelated v01.cbz", volume(3))
	e.scan(false)
	if _, err := e.db.Exec(`UPDATE libraries SET last_scan_at = '2000-01-01 00:00:00'`); err != nil {
		t.Fatal(err)
	}

	v2 := e.write("Saga/Saga v02.cbz", volume(4))
	v3 := mediatest.Write(t, second, "Saga/Saga v03.cbz", volume(5))
	other := e.write("Other/Other v02.cbz", volume(6))
	res := e.scanSeries(e.seriesID("Saga"))
	if res.Added != 2 || !e.has(v2) || !e.has(v3) || e.has(other) {
		t.Fatalf("series scan: %+v", res)
	}
	if n := e.count(`SELECT COUNT(*) FROM books b JOIN series s ON s.id = b.series_id WHERE s.title = 'Saga'`); n != 3 {
		t.Errorf("volumes of Saga: %d", n)
	}
	if got := e.str(`SELECT last_scan_at FROM libraries`); got != "2000-01-01 00:00:00" && got != "2000-01-01T00:00:00Z" {
		t.Errorf("last_scan_at changed: %s", got)
	}
}

func TestSeriesScanBookSeriesAcrossTitleFolders(t *testing.T) {
	for _, prefix := range []string{"", "_oneshots/"} {
		e := newEnv(t, library.KindBook)
		book := func(title, series, index string) []byte {
			return mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{"Jane Doe"}, Series: series, SeriesIndex: index})
		}
		e.write(prefix+"Jane Doe/First (2001).epub", book("First", "Cycle", "1"))
		e.write("Someone Else/Else (2001).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Else"}))
		e.scan(false)

		added := e.write(prefix+"Jane Doe/Second/Second (2002).epub", book("Second", "Cycle", "2"))
		other := e.write("Someone Else/New (2002).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "New"}))
		if prefix != "" {
			e.write(prefix+"Another/Stranger.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Stranger"}))
		}
		res := e.scanSeries(e.seriesID("Cycle"))
		if res.Added != 1 || !e.has(added) || e.has(other) {
			t.Fatalf("prefix %q: %+v", prefix, res)
		}
	}
}

func TestSeriesScanFlatFilesInRoot(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Berserk v01.cbz", volume(1))
	e.write("Other/Other v01.cbz", volume(2))
	e.scan(false)

	v2 := e.write("Berserk v02.cbz", volume(3))
	below := e.write("Other/Other v02.cbz", volume(4))
	res := e.scanSeries(e.seriesID("Berserk"))
	if res.Added != 1 || !e.has(v2) || e.has(below) {
		t.Fatalf("series scan: %+v", res)
	}
}

func TestSeriesScanNeverRemoves(t *testing.T) {
	e := newEnv(t, library.KindManga)
	v1 := e.write("Saga/Saga v01.cbz", volume(1))
	e.write("Saga/Saga v02.cbz", volume(2))
	e.scan(false)
	if err := os.Remove(v1); err != nil {
		t.Fatal(err)
	}
	res := e.scanSeries(e.seriesID("Saga"))
	if res.Removed != 0 || !e.has(v1) {
		t.Fatalf("series scan removed a book: %+v", res)
	}
}

func TestSeriesScanFollowsMovesIntoTheSeries(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Saga/Saga v01.cbz", volume(1))
	outside := e.write("Unsorted/Saga v02.cbz", volume(2))
	original := e.write("Keep/Keep v01.cbz", volume(3))
	e.scan(false)
	id := e.count(`SELECT id FROM books WHERE path = ?`, outside)

	moved := filepath.Join(e.root, "Saga", "Saga v02.cbz")
	if err := os.Rename(outside, moved); err != nil {
		t.Fatal(err)
	}
	copied := e.write("Saga/Saga v03.cbz", volume(3)) // the original still exists
	res := e.scanSeries(e.seriesID("Saga"))
	if res.Moved != 1 || res.Added != 1 || res.Removed != 0 {
		t.Fatalf("series scan: %+v", res)
	}
	if got := e.count(`SELECT id FROM books WHERE path = ?`, moved); got != id {
		t.Errorf("moved book got a new ID: %d, was %d", got, id)
	}
	if !e.has(original) || !e.has(copied) {
		t.Error("a copy of an existing file must be a book of its own")
	}
	if n := e.count(`SELECT COUNT(*) FROM series WHERE title = 'Unsorted'`); n != 0 {
		t.Error("the emptied series is still there")
	}
}

func TestSeriesScanErrors(t *testing.T) {
	e := newEnv(t, library.KindManga)
	second := t.TempDir()
	e.lib.Roots = []string{e.root, second}
	e.write("Saga/Saga v01.cbz", volume(1))
	mediatest.Write(t, second, "Other/Other v01.cbz", volume(2))
	e.scan(false)
	saga := e.seriesID("Saga")

	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{SeriesID: 999}); !errors.Is(err, library.ErrSeriesNotFound) {
		t.Errorf("unknown series: %v", err)
	}
	if err := os.RemoveAll(second); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{SeriesID: saga}); !errors.Is(err, library.ErrLibraryUnavailable) {
		t.Errorf("missing root: %v", err)
	}
}

// waitSeries waits until the series scan is over.
func waitSeries(t *testing.T, m *library.Manager, id int64) library.SeriesStatus {
	t.Helper()
	for range 500 {
		if st := m.SeriesStatus(id); !st.Running {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("series scan did not finish")
	return library.SeriesStatus{}
}

func TestManagerSeriesScan(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Saga/Saga v01.cbz", volume(1))
	e.scan(false)
	saga := e.seriesID("Saga")
	m := library.NewManager(context.Background(), e.s, 0)
	var added []int64
	after := 0
	m.OnAdded = func(_ context.Context, _ int64, ids []int64) { added = append(added, ids...) }
	m.AfterScan = func(context.Context, int64) { after++ }

	e.write("Saga/Saga v02.cbz", volume(2))
	if err := m.StartSeries(e.lib.ID, saga); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	st := m.SeriesStatus(saga)
	if st.Running || st.Error != "" || st.NewVolumes != 1 || st.Result == nil || st.Result.Added != 1 {
		t.Fatalf("status: %+v", st)
	}
	if len(added) != 1 || after != 1 {
		t.Errorf("hooks: added %v, after %d", added, after)
	}
	if lib := m.Status(e.lib.ID); !lib.StartedAt.IsZero() {
		t.Errorf("a series scan changed the library status: %+v", lib)
	}
	if err := m.StartSeries(e.lib.ID, 999); !errors.Is(err, library.ErrSeriesNotFound) {
		t.Errorf("unknown series: %v", err)
	}
}

func TestManagerSeriesScanOfWantedSeries(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Other/Other v01.cbz", volume(1))
	e.scan(false)
	id, created := e.wanted(library.WantedSeries{LibraryID: e.lib.ID, Title: "Saga", Wanted: library.WantedByStaff})
	if !created {
		t.Fatal("wanted series was not created")
	}
	m := library.NewManager(context.Background(), e.s, 0)

	e.write("Saga/Saga v01.cbz", volume(2))
	e.write("Saga/Saga v02.cbz", volume(3))
	if err := m.StartSeries(e.lib.ID, id); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	st := m.SeriesStatus(id)
	if st.Running || st.Error != "" || st.NewVolumes != 2 {
		t.Fatalf("status: %+v", st)
	}
	if got := e.seriesID("Saga"); got != id {
		t.Errorf("folder was not adopted: series %d, wanted %d", got, id)
	}
	if n := e.count(`SELECT COUNT(*) FROM series WHERE title = 'Saga'`); n != 1 {
		t.Errorf("series named Saga: %d", n)
	}
}

func TestManagerSeriesScanWaitsForOtherScans(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Saga/Saga v01.cbz", volume(1))
	e.write("Other/Other v01.cbz", volume(2))
	e.scan(false)
	saga, other := e.seriesID("Saga"), e.seriesID("Other")

	// The gate holds a running scan inside Scanner.Scan, so another one has to queue behind it.
	gate := &library.Gate{}
	e.s.Gate = gate
	m := library.NewManager(context.Background(), e.s, 0)
	gate.For(e.lib.ID).Lock()
	e.write("Saga/Saga v02.cbz", volume(3))
	if err := m.Start(e.lib.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := m.StartSeries(e.lib.ID, saga); err != nil {
		t.Fatal(err)
	}
	if err := m.StartSeries(e.lib.ID, other); err != nil {
		t.Fatal(err)
	}
	if err := m.StartSeries(e.lib.ID, saga); !errors.Is(err, library.ErrScanRunning) {
		t.Errorf("second start: %v", err)
	}
	for _, id := range []int64{saga, other} {
		if st := m.SeriesStatus(id); !st.Running || st.Progress.Phase != "waiting" {
			t.Errorf("series %d: %+v", id, st)
		}
	}
	gate.For(e.lib.ID).Unlock()
	m.Wait()
	// The full scan found the volume, after it was asked for: it counts as new.
	if st := waitSeries(t, m, saga); st.Error != "" || st.NewVolumes != 1 || st.Result.Added != 0 {
		t.Errorf("series status: %+v", st)
	}
	if st := m.Status(e.lib.ID); st.Error != "" || st.Result == nil || st.Result.Added != 1 {
		t.Errorf("library status: %+v", st)
	}

	// The other way round: a full scan asked for during a series scan waits for it.
	gate.For(e.lib.ID).Lock()
	e.write("Saga/Saga v03.cbz", volume(4))
	if err := m.StartSeries(e.lib.ID, saga); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(e.lib.ID, false); err != nil {
		t.Fatal(err)
	}
	gate.For(e.lib.ID).Unlock()
	m.Wait()
	ss, ls := m.SeriesStatus(saga), m.Status(e.lib.ID)
	if ss.Error != "" || ls.Error != "" || ss.Result.Added != 1 || ls.Result.Added != 0 {
		t.Errorf("series %+v, library %+v", ss.Result, ls.Result)
	}
}

func TestManagerShutdownEndsWaitingScans(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Saga/Saga v01.cbz", volume(1))
	e.scan(false)
	saga := e.seriesID("Saga")
	gate := &library.Gate{}
	e.s.Gate = gate
	ctx, cancel := context.WithCancel(context.Background())
	m := library.NewManager(ctx, e.s, 0)
	m.RetryDelay = time.Millisecond
	gate.For(e.lib.ID).Lock()
	if err := m.Start(e.lib.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := m.StartSeries(e.lib.ID, saga); err != nil {
		t.Fatal(err)
	}
	cancel()
	for range 500 {
		if !m.SeriesStatus(saga).Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := m.SeriesStatus(saga); st.Running || !slices.Contains([]string{context.Canceled.Error()}, st.Error) {
		t.Errorf("waiting scan after shutdown: %+v", st)
	}
	gate.For(e.lib.ID).Unlock()
	m.Wait()
}
