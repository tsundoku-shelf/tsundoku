package requests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestRemoveEmptyDirsClimbsToTheCategoryFolderOnly(t *testing.T) {
	root := t.TempDir()
	cat := filepath.Join(root, "books")
	job := filepath.Join(cat, "Dune", "sub")
	if err := os.MkdirAll(job, 0o755); err != nil {
		t.Fatal(err)
	}
	stop := []string{root, cat}

	// A file that was moved away: its parent chain goes, up to but not including the category folder.
	if n := removeEmptyDirs(filepath.Join(job, "dune.epub"), stop); n != 2 {
		t.Fatalf("removed %d, want 2", n)
	}
	for _, p := range []string{job, filepath.Join(cat, "Dune")} {
		if exists(t, p) {
			t.Errorf("%s should be gone", p)
		}
	}
	if !exists(t, cat) || !exists(t, root) {
		t.Fatal("the category folder and the root must stay")
	}
	// The stop folders themselves are never removed, even when empty.
	if n := removeEmptyDirs(cat, stop); n != 0 || !exists(t, cat) {
		t.Fatalf("category folder removed: %d", n)
	}
}

func TestRemoveEmptyDirsKeepsFilesAndFoldersWithFiles(t *testing.T) {
	root := t.TempDir()
	job := filepath.Join(root, "job")
	mediatest.Write(t, filepath.Join(job, "nested"), "readme.txt", []byte("x"))
	if err := os.MkdirAll(filepath.Join(job, "empty", "deeper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if n := removeEmptyDirs(job, []string{root}); n != 2 {
		t.Fatalf("removed %d, want the 2 empty folders", n)
	}
	if !exists(t, filepath.Join(job, "nested", "readme.txt")) || exists(t, filepath.Join(job, "empty")) {
		t.Fatal("files stay, empty folders go")
	}
	// A leftover file keeps its folder and the parents.
	if n := removeEmptyDirs(filepath.Join(job, "nested"), []string{root}); n != 0 || !exists(t, job) {
		t.Fatalf("removed %d", n)
	}
	// A file that still exists is not touched.
	f := filepath.Join(job, "nested", "readme.txt")
	if n := removeEmptyDirs(f, []string{root}); n != 0 || !exists(t, f) {
		t.Fatal("a file must not be removed")
	}
	// Outside every stop folder only the folder itself is considered, never its parents.
	other := t.TempDir()
	sub := filepath.Join(other, "a", "b")
	os.MkdirAll(sub, 0o755)
	if n := removeEmptyDirs(sub, []string{root}); n != 1 || !exists(t, filepath.Join(other, "a")) {
		t.Fatalf("removed %d", n)
	}
	// No stop folders: no climbing either.
	if n := removeEmptyDirs(filepath.Join(other, "a"), nil); n != 1 || !exists(t, other) {
		t.Fatalf("removed %d", n)
	}
}

func TestImportRemovesTheEmptyDownloadFolder(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "usenet")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	if exists(t, dir) {
		t.Fatal("the emptied download folder should be removed")
	}
}

func TestImportKeepsTheDownloadFolderWithLeftovers(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	mediatest.Write(t, dir, "dune.epub", epub("Dune"))
	mediatest.Write(t, dir, "info.nfo", []byte("nfo"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "usenet")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	if !exists(t, filepath.Join(dir, "info.nfo")) {
		t.Fatal("leftover files must stay")
	}
}

func TestImportKeepsTorrentFilesForSeeding(t *testing.T) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	dir := filepath.Join(e.dl, "Dune")
	src := mediatest.Write(t, dir, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, dir, "torrent")
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	if !exists(t, src) {
		t.Fatal("seeding files must stay")
	}
}
