package requests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestPathMappingRejectsDotDotAndCleans(t *testing.T) {
	m := PathMapping{Remote: "/downloads", Local: "/data/dl"}
	for _, in := range []string{"/downloads/../etc/passwd", "/downloads/a/../../x", `\downloads\..\x`, "../x"} {
		if got := m.Map(in); got != "" {
			t.Errorf("Map(%q) = %q, want empty", in, got)
		}
		if got := (PathMapping{}).Map(in); got != "" {
			t.Errorf("unmapped Map(%q) = %q, want empty", in, got)
		}
	}
	if got := (PathMapping{Remote: "/downloads", Local: "/data/../etc"}).Map("/downloads/x"); got != "" {
		t.Errorf("Local with ..: %q", got)
	}
	if got := (PathMapping{Remote: "/a/../b", Local: "/data"}).Map("/b/x"); got != "" {
		t.Errorf("Remote with ..: %q", got)
	}
	if got := m.Map("/downloads//books/./x/"); got != "/data/dl/books/x" {
		t.Errorf("clean: %q", got)
	}
	if got := m.Map("/downloads2/x"); got != "/downloads2/x" {
		t.Errorf("prefix only: %q", got)
	}
}

// mappedEnv has a qBittorrent client whose download root is e.dl.
func mappedEnv(t *testing.T) (*importEnv, int64) {
	e := newImportEnv(t)
	e.lib("Books", "book", "managed")
	if err := os.MkdirAll(e.dl, 0o755); err != nil {
		t.Fatal(err)
	}
	c := e.addQB(1, PathMapping{Remote: "/downloads", Local: e.dl})
	return e, c.ID
}

func TestImportRefusesSourceOutsideTheDownloadRoot(t *testing.T) {
	e, cid := mappedEnv(t)
	outside := filepath.Join(t.TempDir(), "secret")
	mediatest.Write(t, outside, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, outside, "usenet")
	if _, err := e.store.DB.Exec(`UPDATE requests SET client_id = ? WHERE id = ?`, cid, r.ID); err != nil {
		t.Fatal(err)
	}
	e.svc.ImportDue(ctx(t))
	r = e.get(r.ID)
	if r.Status != StatusFailed || !strings.Contains(r.StatusDetail, "outside the download folder") || !strings.Contains(r.StatusDetail, "path mapping") {
		t.Fatalf("%+v", r)
	}
	if !exists(t, filepath.Join(outside, "dune.epub")) {
		t.Fatal("the file outside the root must not be touched")
	}
}

func TestImportRefusesSymlinkEscapingTheRoot(t *testing.T) {
	e, cid := mappedEnv(t)
	outside := filepath.Join(t.TempDir(), "secret")
	mediatest.Write(t, outside, "dune.epub", epub("Dune"))
	link := filepath.Join(e.dl, "job")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip(err)
	}
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, link, "usenet")
	e.store.DB.Exec(`UPDATE requests SET client_id = ? WHERE id = ?`, cid, r.ID)
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusFailed {
		t.Fatalf("%+v", r)
	}
	if !exists(t, filepath.Join(outside, "dune.epub")) {
		t.Fatal("the target of the symlink must not be touched")
	}
}

func TestImportSkipsSymlinkedFilesInsideTheSource(t *testing.T) {
	e, cid := mappedEnv(t)
	outside := t.TempDir()
	mediatest.Write(t, outside, "dune.epub", epub("Dune"))
	job := filepath.Join(e.dl, "job")
	os.MkdirAll(job, 0o755)
	if err := os.Symlink(filepath.Join(outside, "dune.epub"), filepath.Join(job, "dune.epub")); err != nil {
		t.Skip(err)
	}
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, job, "usenet")
	e.store.DB.Exec(`UPDATE requests SET client_id = ? WHERE id = ?`, cid, r.ID)
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusFailed {
		t.Fatalf("%+v", r)
	}
	if !exists(t, filepath.Join(outside, "dune.epub")) {
		t.Fatal("outside file touched")
	}
}

func TestImportRefusesDotDotAndLibraryAndRoot(t *testing.T) {
	e := newImportEnv(t)
	_, libRoot := e.lib("Books", "book", "managed")
	mediatest.Write(t, libRoot, "keep.epub", epub("Keep"))
	e.svc.DataDir = t.TempDir()
	for _, p := range []string{libRoot, filepath.Dir(libRoot), e.svc.DataDir, "/", e.dl + "/../x"} {
		r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, p, "usenet")
		e.svc.ImportDue(ctx(t))
		if r = e.get(r.ID); r.Status != StatusFailed {
			t.Errorf("%s: %+v", p, r)
		}
	}
	if !exists(t, filepath.Join(libRoot, "keep.epub")) {
		t.Fatal("library file touched")
	}
}

func TestCleanupNeverClimbsAboveTheRoot(t *testing.T) {
	e, cid := mappedEnv(t)
	job := filepath.Join(e.dl, "books", "Dune")
	os.MkdirAll(job, 0o755)
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, job, "usenet")
	e.store.DB.Exec(`UPDATE requests SET client_id = ? WHERE id = ?`, cid, r.ID)
	e.svc.cleanupDownload(ctx(t), e.get(r.ID))
	if exists(t, job) {
		t.Error("empty job folder should be removed")
	}
	if !exists(t, e.dl) {
		t.Fatal("the root must stay")
	}
	// A path outside the root is left alone.
	other := filepath.Join(t.TempDir(), "x")
	os.MkdirAll(other, 0o755)
	r2 := e.importing(metadata.MediaBook, "Dune2", "Frank Herbert", nil, other, "usenet")
	e.store.DB.Exec(`UPDATE requests SET client_id = ? WHERE id = ?`, cid, r2.ID)
	e.svc.cleanupDownload(ctx(t), e.get(r2.ID))
	if !exists(t, other) {
		t.Fatal("folder outside the root removed")
	}
}
