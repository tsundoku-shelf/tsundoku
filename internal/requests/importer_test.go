package requests

import (
	"context"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

type importEnv struct {
	*fixture
	dl string // download folder
}

func newImportEnv(t *testing.T) *importEnv {
	t.Helper()
	f := newFixture(t, false)
	d := t.TempDir()
	f.svc.Scans = library.NewManager(context.Background(), &library.Scanner{DB: f.store.DB, DataDir: t.TempDir()}, 0)
	return &importEnv{fixture: f, dl: filepath.Join(d, "downloads")}
}

// lib adds a library with its own root folder.
func (e *importEnv) lib(name, kind, mode string) (id int64, root string) {
	e.t.Helper()
	root = filepath.Join(e.t.TempDir(), name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		e.t.Fatal(err)
	}
	res, err := e.store.DB.Exec(`INSERT INTO libraries (name, root_path, kind, mode) VALUES (?, ?, ?, ?)`, name, root, kind, mode)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ = res.LastInsertId()
	return id, root
}

// importing makes a request whose download is complete at path.
func (e *importEnv) importing(mt metadata.MediaType, title, author string, vol *float64, path, protocol string) *Request {
	e.t.Helper()
	r := e.request(StatusImporting, mt, title, author, vol, "")
	if _, err := e.store.DB.Exec(`UPDATE requests SET download_path = ?, release_protocol = ? WHERE id = ?`, path, protocol, r.ID); err != nil {
		e.t.Fatal(err)
	}
	return e.get(r.ID)
}

func epub(title string) []byte {
	return mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{"Frank Herbert"}})
}

func cbz(name string) []byte {
	return mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(8, 8, color.RGBA{R: 200, A: 255})}, mediatest.File{Name: "x.txt", Data: []byte(name)})
}

func f64(v float64) *float64 { return &v }

func exists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Stat(p)
	return err == nil
}

func TestImportDirectoryPayloadHardlinksAndLinksTheRequest(t *testing.T) {
	e := newImportEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune - Frank Herbert [EPUB]")
	src := mediatest.Write(t, dir, "Dune.epub", epub("Dune"))
	mediatest.Write(t, dir, "Dune.nfo", []byte("junk"))
	mediatest.Write(t, dir, "cover.jpg", []byte("junk"))
	mediatest.Write(t, dir, "Sample/dune-sample.epub", epub("Dune sample"))
	mediatest.Write(t, dir, "Dune.pdf", []byte("%PDF-1.4 not a real pdf"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "torrent")

	e.svc.ImportDue(ctx(t))

	r = e.get(r.ID)
	if r.Status != StatusAvailable || r.StatusDetail != "Imported into Books" || r.BookID == nil {
		t.Fatalf("after import: %+v", r)
	}
	dest := filepath.Join(root, "Frank Herbert", "Dune.epub")
	a, err1 := os.Stat(src)
	b, err2 := os.Stat(dest)
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		t.Fatalf("a torrent is hard linked and keeps seeding: %v %v", err1, err2)
	}
	var n int
	e.store.DB.QueryRow(`SELECT COUNT(*) FROM books WHERE library_id = ?`, libID).Scan(&n)
	if n != 1 {
		t.Fatalf("the library has %d books, want only the epub (not the pdf, sample or junk)", n)
	}
	var path string
	e.store.DB.QueryRow(`SELECT path FROM books WHERE id = ?`, *r.BookID).Scan(&path)
	if path != dest {
		t.Fatalf("book path %s", path)
	}
}

func TestImportSingleFileAndCopyWhenLinkFails(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
	old := linkFile
	linkFile = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EXDEV} }
	t.Cleanup(func() { linkFile = old })
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")

	e.svc.ImportDue(ctx(t))

	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	dest := filepath.Join(root, "Frank Herbert", "Dune.epub")
	a, _ := os.Stat(src)
	b, err := os.Stat(dest)
	if err != nil || os.SameFile(a, b) || a.Size() != b.Size() {
		t.Fatalf("a copy, the source stays: %v", err)
	}
	ents, _ := os.ReadDir(filepath.Dir(dest))
	if len(ents) != 1 {
		t.Fatalf("temp files left: %v", ents)
	}
}

func TestImportUsenetMovesTheFile(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	src := mediatest.Write(t, dir, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "usenet")

	e.svc.ImportDue(ctx(t))

	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	if exists(t, src) || !exists(t, filepath.Join(root, "Frank Herbert", "Dune.epub")) {
		t.Fatal("usenet files are moved")
	}
}

func TestImportMovesAcrossFileSystemsByCopyAndDelete(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	src := mediatest.Write(t, e.dl, "dune.epub", epub("Dune"))
	old := linkFile
	linkFile = func(string, string) error { return syscall.EXDEV }
	t.Cleanup(func() { linkFile = old })
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "usenet")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable || exists(t, src) {
		t.Fatalf("%+v", r)
	}
}

func TestImportMangaVolumeFromPack(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Manga", "manga", "managed")
	dir := filepath.Join(e.dl, "Berserk pack")
	for _, n := range []string{"Berserk v01.cbz", "Berserk v02.cbz", "Berserk v03.cbz", "Berserk v02.pdf"} {
		mediatest.Write(t, dir, n, cbz(n))
	}
	r := e.importing(metadata.MediaManga, "Berserk", "", f64(2), dir, "torrent")

	e.svc.ImportDue(ctx(t))

	r = e.get(r.ID)
	if r.Status != StatusAvailable || r.SeriesID == nil || r.BookID == nil {
		t.Fatalf("%+v", r)
	}
	if !exists(t, filepath.Join(root, "Berserk", "Berserk v02.cbz")) || exists(t, filepath.Join(root, "Berserk", "Berserk v01.cbz")) {
		t.Fatal("only volume 2, in the best format")
	}
	var title string
	var num float64
	e.store.DB.QueryRow(`SELECT s.title, b.number FROM books b JOIN series s ON s.id = b.series_id WHERE b.id = ?`, *r.BookID).Scan(&title, &num)
	if title != "Berserk" || num != 2 {
		t.Fatalf("series %q volume %v", title, num)
	}

	// A volume that is not in the pack fails and says what is there.
	r2 := e.importing(metadata.MediaManga, "Berserk", "", f64(9), dir, "torrent")
	e.svc.ImportDue(ctx(t))
	r2 = e.get(r2.ID)
	if r2.Status != StatusFailed || !strings.Contains(r2.StatusDetail, "No file for volume 9") {
		t.Fatalf("%+v", r2)
	}
}

func TestImportWholePackWithoutVolume(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Manga", "manga", "managed")
	dir := filepath.Join(e.dl, "pack")
	for _, n := range []string{"One Piece - Vol. 1.cbz", "One Piece - Vol. 2.cbz"} {
		mediatest.Write(t, dir, n, cbz(n))
	}
	r := e.importing(metadata.MediaManga, "One Piece", "", nil, dir, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	for _, n := range []string{"One Piece v01.cbz", "One Piece v02.cbz"} {
		if !exists(t, filepath.Join(root, "One Piece", n)) {
			t.Fatalf("%s missing", n)
		}
	}
}

func TestImportNeverOverwritesAnExistingVolume(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Manga", "manga", "managed")
	old := mediatest.Write(t, root, "Berserk/Berserk v02.cbr", []byte("old file"))
	dir := filepath.Join(e.dl, "pack")
	mediatest.Write(t, dir, "Berserk v02.cbz", cbz("new"))
	r := e.importing(metadata.MediaManga, "Berserk", "", f64(2), dir, "torrent")

	e.svc.ImportDue(ctx(t))

	r = e.get(r.ID)
	if r.Status != StatusAvailable || r.StatusDetail != "already in library" {
		t.Fatalf("%+v", r)
	}
	if data, _ := os.ReadFile(old); string(data) != "old file" || exists(t, filepath.Join(root, "Berserk", "Berserk v02.cbz")) {
		t.Fatal("the existing file stays and nothing is added next to it")
	}
	if !exists(t, filepath.Join(dir, "Berserk v02.cbz")) {
		t.Fatal("the download stays")
	}
}

func TestImportNeedsAManagedLibrary(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Manga RO", "manga", "readonly")
	dir := filepath.Join(e.dl, "pack")
	mediatest.Write(t, dir, "Berserk v01.cbz", cbz("x"))
	r := e.importing(metadata.MediaManga, "Berserk", "", f64(1), dir, "torrent")

	e.svc.ImportDue(ctx(t))

	r = e.get(r.ID)
	if r.Status != StatusFailed || !strings.HasPrefix(r.StatusDetail, "No library to import into for manga") {
		t.Fatalf("%+v", r)
	}

	// Two managed libraries: an admin has to choose; then the retry works.
	a, _ := e.lib("Manga A", "manga", "managed")
	b, rootB := e.lib("Manga B", "manga", "managed")
	if tgt, _ := e.store.ImportTarget(ctx(t), metadata.MediaManga); tgt != nil {
		t.Fatalf("two candidates and no choice: %+v", tgt)
	}
	if err := e.store.SetImportTargets(ctx(t), map[metadata.MediaType]*int64{metadata.MediaManga: &b}); err != nil {
		t.Fatal(err)
	}
	ro := int64(1)
	if err := e.store.SetImportTargets(ctx(t), map[metadata.MediaType]*int64{metadata.MediaManga: &ro}); err == nil {
		t.Fatal("a readonly library is never a target")
	}
	if err := e.store.SetImportTargets(ctx(t), map[metadata.MediaType]*int64{metadata.MediaBook: &a}); err == nil {
		t.Fatal("a library of another kind is not a target")
	}
	if _, err := e.svc.RetryImport(ctx(t), r.ID); err != nil {
		t.Fatal(err)
	}
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable || r.StatusDetail != "Imported into Manga B" || !exists(t, filepath.Join(rootB, "Berserk", "Berserk v01.cbz")) {
		t.Fatalf("%+v", r)
	}
}

func TestImportOnlyManagedLibraryIsTheDefault(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Comics RO", "comic", "readonly")
	id, _ := e.lib("Comics", "comic", "managed")
	tgt, err := e.store.ImportTarget(ctx(t), metadata.MediaComic)
	if err != nil || tgt == nil || tgt.ID != id {
		t.Fatalf("%+v %v", tgt, err)
	}
}

func TestImportWrongPathHintsAtThePathMapping(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, "/downloads/tsundoku/Dune", "torrent")
	e.svc.ImportDue(ctx(t))
	r = e.get(r.ID)
	if r.Status != StatusFailed || !strings.Contains(r.StatusDetail, "/downloads/tsundoku/Dune") || !strings.Contains(r.StatusDetail, "path mapping") {
		t.Fatalf("%+v", r)
	}
}

func TestImportNothingToImport(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "Dune.nfo", []byte("x"))
	mediatest.Write(t, dir, "Dune.jpg", []byte("x"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusFailed || !strings.Contains(r.StatusDetail, "No importable file") {
		t.Fatalf("%+v", r)
	}
}

func TestImportUnpacksASingleArchive(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "Dune.zip", mediatest.Zip(
		mediatest.File{Name: "Dune/Dune.epub", Data: epub("Dune")}, mediatest.File{Name: "Dune/readme.txt", Data: []byte("x")}))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "usenet")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable || !exists(t, filepath.Join(root, "Frank Herbert", "Dune.epub")) {
		t.Fatalf("%+v", r)
	}

	// Two archives, no book: Tsundoku does not guess.
	dir2 := filepath.Join(e.dl, "Other")
	mediatest.Write(t, dir2, "a.zip", mediatest.Zip(mediatest.File{Name: "x.epub", Data: epub("A")}))
	mediatest.Write(t, dir2, "b.zip", mediatest.Zip(mediatest.File{Name: "y.epub", Data: epub("B")}))
	r2 := e.importing(metadata.MediaBook, "Other", "", nil, dir2, "usenet")
	e.svc.ImportDue(ctx(t))
	if r2 = e.get(r2.ID); r2.Status != StatusFailed || !strings.Contains(r2.StatusDetail, "2 archives") {
		t.Fatalf("%+v", r2)
	}
}

func TestImportPicksTheBestFormatOfABook(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "Dune.mobi", []byte("mobi"))
	mediatest.Write(t, dir, "Dune.epub", epub("Dune"))
	mediatest.Write(t, dir, "Dune.pdf", []byte("%PDF"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable || !exists(t, filepath.Join(root, "Frank Herbert", "Dune.epub")) || exists(t, filepath.Join(root, "Frank Herbert", "Dune.mobi")) {
		t.Fatalf("%+v", r)
	}
}

func TestImportUnwritableLibraryFailsWithAHint(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(root, 0o755) })
	src := mediatest.Write(t, e.dl, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusFailed || !strings.Contains(r.StatusDetail, "Permission denied") {
		t.Fatalf("%+v", r)
	}
}

func TestPollKicksTheImportAndRemoveAfterImportDefaults(t *testing.T) {
	f := newFixture(t, false)
	qb := f.addQB(1, PathMapping{})
	sab := f.addSAB()
	if qb.RemoveAfterImport || !sab.RemoveAfterImport {
		t.Fatalf("defaults: torrent %v, usenet %v", qb.RemoveAfterImport, sab.RemoveAfterImport)
	}
	on := true
	up, err := f.store.UpdateClient(ctx(t), qb.ID, ClientInput{Name: "qBittorrent", Kind: QBittorrent, BaseURL: qb.BaseURL, Enabled: true, RemoveAfterImport: &on})
	if err != nil || !up.RemoveAfterImport {
		t.Fatalf("%+v %v", up, err)
	}
	// Left out: keeps the stored value.
	up, err = f.store.UpdateClient(ctx(t), qb.ID, ClientInput{Name: "qBittorrent", Kind: QBittorrent, BaseURL: qb.BaseURL, Enabled: true})
	if err != nil || !up.RemoveAfterImport {
		t.Fatalf("%+v %v", up, err)
	}
}

func TestImportRemovesTheDownloadFromTheClientIfAsked(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	qb := e.addQB(1, PathMapping{})
	on := true
	if _, err := e.store.UpdateClient(ctx(t), qb.ID, ClientInput{Name: "qBittorrent", Kind: QBittorrent, BaseURL: qb.BaseURL, Username: "admin", Enabled: true, RemoveAfterImport: &on}); err != nil {
		t.Fatal(err)
	}
	src := mediatest.Write(t, e.dl, "dune.epub", epub("Dune"))
	e.qb.items[hashA] = &qbItem{Hash: hashA, Name: "dune.epub", State: "stalledUP", Path: e.dl, Progress: 1}
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	if _, err := e.store.DB.Exec(`UPDATE requests SET client_id = ?, client_item_id = ? WHERE id = ?`, qb.ID, hashA, r.ID); err != nil {
		t.Fatal(err)
	}
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable || len(e.qb.removed) != 1 || e.qb.removed[0] != hashA {
		t.Fatalf("%+v removed=%v", r, e.qb.removed)
	}
}

func TestImportPinsTheProviderIDOfTheRequest(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Manga", "manga", "managed")
	e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "pack")
	mediatest.Write(t, dir, "Berserk v01.cbz", cbz("x"))
	mediatest.Write(t, dir, "Dune.epub", epub("Dune"))
	m := e.importing(metadata.MediaManga, "Berserk", "", f64(1), dir, "torrent")
	b := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "torrent")
	e.store.DB.Exec(`UPDATE requests SET provider = 'AniList', provider_id = '30002' WHERE id = ?`, m.ID)
	e.store.DB.Exec(`UPDATE requests SET provider = 'openlibrary', provider_id = 'OL1W' WHERE id = ?`, b.ID)
	e.svc.ImportDue(ctx(t))
	m, b = e.get(m.ID), e.get(b.ID)
	if m.Status != StatusAvailable || b.Status != StatusAvailable {
		t.Fatalf("%+v %+v", m, b)
	}
	var v string
	if err := e.store.DB.QueryRow(`SELECT value FROM series_provider_ids WHERE series_id = ? AND provider = 'anilist'`, *m.SeriesID).Scan(&v); err != nil || v != "30002" {
		t.Fatalf("series id: %q %v", v, err)
	}
	if err := e.store.DB.QueryRow(`SELECT value FROM book_provider_ids WHERE book_id = ? AND provider = 'openlibrary'`, *b.BookID).Scan(&v); err != nil || v != "OL1W" {
		t.Fatalf("book id: %q %v", v, err)
	}
}

// fakeConverter records what the importer asks to be converted.
type fakeConverter struct{ ids []int64 }

func (f *fakeConverter) EnqueueBooks(_ context.Context, ids []int64) (int, error) {
	f.ids = append(f.ids, ids...)
	return len(ids), nil
}

func TestImportQueuesConversionOfPlacedBooksOnly(t *testing.T) {
	e := newImportEnv(t)
	libID, _ := e.lib("Books", "book", "managed")
	fc := &fakeConverter{}
	e.svc.Convert = fc
	src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")

	e.svc.ImportDue(ctx(t))

	r = e.get(r.ID)
	if r.Status != StatusAvailable || r.BookID == nil {
		t.Fatalf("after import: %+v", r)
	}
	if len(fc.ids) != 1 || fc.ids[0] != *r.BookID {
		t.Fatalf("queued %v, want the imported book %d", fc.ids, *r.BookID)
	}
	_ = libID

	// A book that was already in the library is not queued again by a second request.
	fc.ids = nil
	r2 := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	e.svc.ImportDue(ctx(t))
	if r2 = e.get(r2.ID); r2.StatusDetail != DetailAlreadyInLib || len(fc.ids) != 0 {
		t.Errorf("already in library: %q, queued %v", r2.StatusDetail, fc.ids)
	}
}

func TestImportQueuesRealConversionJobs(t *testing.T) {
	for _, tc := range []struct {
		name, kind, mode, target string
		queued                   int
	}{
		{"kepub library", "book", "managed", "kepub", 1},
		{"epub library, nothing to do", "book", "managed", "epub", 0},
		{"no target format", "book", "managed", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newImportEnv(t)
			libID, _ := e.lib("Books", tc.kind, tc.mode)
			if tc.target != "" {
				if _, err := e.store.DB.Exec(`UPDATE libraries SET target_format = ? WHERE id = ?`, tc.target, libID); err != nil {
					t.Fatal(err)
				}
			}
			e.svc.Convert = &convert.Service{DB: e.store.DB, DataDir: t.TempDir()}
			src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
			r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")

			e.svc.ImportDue(ctx(t))

			if r = e.get(r.ID); r.Status != StatusAvailable {
				t.Fatalf("%+v", r)
			}
			var n int
			var bookID int64
			e.store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(book_id), 0) FROM conversions WHERE status = 'queued'`).Scan(&n, &bookID)
			if n != tc.queued || (n == 1 && bookID != *r.BookID) {
				t.Errorf("queued jobs %d (book %d), want %d for book %d", n, bookID, tc.queued, *r.BookID)
			}
		})
	}
}

func TestImportUsesTheNamingTemplatesOfTheLibrary(t *testing.T) {
	e := newImportEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	if _, err := e.store.DB.Exec(`UPDATE libraries SET naming_template_noseries = '{author_sort}/{title} ({year})' WHERE id = ?`, libID); err != nil {
		t.Fatal(err)
	}
	src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	// No year known: the optional group disappears.
	if !exists(t, filepath.Join(root, "Herbert, Frank", "Dune.epub")) {
		t.Fatal("the template names the file")
	}
	// An existing volume is found under the template's folder, and nothing is overwritten.
	src2 := mediatest.Write(t, e.dl, "release2.epub", epub("Dune"))
	r2 := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src2, "torrent")
	e.svc.ImportDue(ctx(t))
	if r2 = e.get(r2.ID); r2.Status != StatusAvailable {
		t.Fatalf("%+v", r2)
	}
	ents, _ := os.ReadDir(filepath.Join(root, "Herbert, Frank"))
	if len(ents) != 1 {
		t.Fatalf("%v", ents)
	}

	// A broken stored template fails the import with a message instead of misplacing the file.
	if _, err := e.store.DB.Exec(`UPDATE libraries SET naming_template_noseries = '{nope}' WHERE id = ?`, libID); err != nil {
		t.Fatal(err)
	}
	src3 := mediatest.Write(t, e.dl, "release3.epub", epub("Emma"))
	r3 := e.importing(metadata.MediaBook, "Emma", "Jane Austen", nil, src3, "torrent")
	e.svc.ImportDue(ctx(t))
	if r3 = e.get(r3.ID); r3.Status != StatusFailed || !strings.Contains(r3.StatusDetail, "naming template") {
		t.Fatalf("%+v", r3)
	}
}

// withBooks gives the service a real book service on the library of the import env.
func (e *importEnv) withBooks() {
	e.svc.Books = &library.BookService{DB: e.store.DB, DataDir: e.t.TempDir()}
}

func (e *importEnv) cancel(id int64) {
	e.t.Helper()
	if _, err := e.store.Transition(ctx(e.t), id, Active, StatusCancelled, nil, ""); err != nil {
		e.t.Fatal(err)
	}
}

func countBooks(e *importEnv, libID int64) int {
	var n int
	e.store.DB.QueryRow(`SELECT COUNT(*) FROM books WHERE library_id = ?`, libID).Scan(&n)
	return n
}

func TestImportOfACancelledRequestPlacesNothing(t *testing.T) {
	e := newImportEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")

	// The worker listed the request, then it was cancelled before the import began.
	e.cancel(r.ID)
	e.svc.ImportOne(ctx(t), r)

	got := e.get(r.ID)
	if got.Status != StatusCancelled || got.BookID != nil {
		t.Fatalf("after import: %+v", got)
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("library folder not empty: %v", ents)
	}
	if n := countBooks(e, libID); n != 0 {
		t.Fatalf("%d books", n)
	}
}

func TestImportLosingTheRaceAgainstACancelUndoesThePlacedBooks(t *testing.T) {
	e := newImportEnv(t)
	e.withBooks()
	libID, root := e.lib("Books", "book", "managed")
	fc := &fakeConverter{}
	e.svc.Convert = fc
	src := mediatest.Write(t, e.dl, "release.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	e.store.DB.Exec(`UPDATE requests SET provider = 'openlibrary', provider_id = 'OL1W' WHERE id = ?`, r.ID)
	r = e.get(r.ID)
	dest := filepath.Join(root, "Frank Herbert", "Dune.epub")
	e.svc.imp.beforeClaim = func(*Request) {
		if !exists(t, dest) {
			t.Error("the file should be placed when the cancel arrives")
		}
		e.cancel(r.ID)
	}

	e.svc.ImportOne(ctx(t), r)

	got := e.get(r.ID)
	if got.Status != StatusCancelled || got.BookID != nil {
		t.Fatalf("after import: %+v", got)
	}
	if exists(t, dest) {
		t.Fatal("the placed file is still in the library folder")
	}
	if n := countBooks(e, libID); n != 0 {
		t.Fatalf("%d books left", n)
	}
	var n int
	e.store.DB.QueryRow(`SELECT COUNT(*) FROM book_provider_ids`).Scan(&n)
	if n != 0 || len(fc.ids) != 0 {
		t.Fatalf("provider IDs %d, conversions %v", n, fc.ids)
	}
	if !exists(t, src) {
		t.Fatal("the download must stay")
	}
}

func TestImportLosingTheRaceKeepsBooksThatWereThere(t *testing.T) {
	e := newImportEnv(t)
	e.withBooks()
	libID, root := e.lib("Manga", "manga", "managed")
	dir := filepath.Join(e.dl, "pack")
	for _, n := range []string{"Berserk v01.cbz", "Berserk v02.cbz"} {
		mediatest.Write(t, dir, n, cbz(n))
	}
	// Volume 1 is imported first and stays in the library.
	first := e.importing(metadata.MediaManga, "Berserk", "", f64(1), dir, "torrent")
	e.svc.ImportDue(ctx(t))
	if first = e.get(first.ID); first.Status != StatusAvailable {
		t.Fatalf("%+v", first)
	}
	// No volume: both volumes are candidates, 1 is skipped, 2 is placed, then the cancel arrives.
	r := e.importing(metadata.MediaManga, "Berserk", "", nil, dir, "torrent")
	e.svc.imp.beforeClaim = func(*Request) { e.cancel(r.ID) }

	e.svc.ImportOne(ctx(t), r)

	if got := e.get(r.ID); got.Status != StatusCancelled || got.BookID != nil {
		t.Fatalf("%+v", got)
	}
	if !exists(t, filepath.Join(root, "Berserk", "Berserk v01.cbz")) || exists(t, filepath.Join(root, "Berserk", "Berserk v02.cbz")) {
		t.Fatal("volume 1 stays, volume 2 goes")
	}
	if n := countBooks(e, libID); n != 1 {
		t.Fatalf("%d books, want 1", n)
	}
}

func TestImportRejectsAnOversizedArchiveEntry(t *testing.T) {
	old := maxExtract
	maxExtract = 1024
	defer func() { maxExtract = old }()
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "Dune.zip", mediatest.Zip(mediatest.File{Name: "Dune.epub", Data: epub("Dune")}))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "usenet")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusFailed || !strings.Contains(r.StatusDetail, "larger than") {
		t.Fatalf("%+v", r)
	}
	var leftovers []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			leftovers = append(leftovers, p)
		}
		return nil
	})
	if len(leftovers) != 0 {
		t.Fatalf("files left behind: %v", leftovers)
	}
}
