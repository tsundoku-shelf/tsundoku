package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindSeriesBanner(t *testing.T) {
	dir := t.TempDir()
	if f, _ := FindSeriesBanner(dir); f != "" {
		t.Fatalf("empty folder: %q", f)
	}
	for _, n := range []string{"cover.jpg", "poster.png", "banner.gif", "banner.txt"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	if f, _ := FindSeriesBanner(dir); f != "" {
		t.Fatalf("unrelated files matched: %q", f)
	}
	os.WriteFile(filepath.Join(dir, "background.webp"), []byte("x"), 0o644)
	if f, mt := FindSeriesBanner(dir); filepath.Base(f) != "background.webp" || mt == 0 {
		t.Fatalf("background: %q", f)
	}
	os.WriteFile(filepath.Join(dir, "fanart.png"), []byte("x"), 0o644)
	if f, _ := FindSeriesBanner(dir); filepath.Base(f) != "fanart.png" {
		t.Fatalf("fanart before background: %q", f)
	}
	os.WriteFile(filepath.Join(dir, "banner.jpg"), []byte("x"), 0o644)
	if f, _ := FindSeriesBanner(dir); filepath.Base(f) != "banner.jpg" {
		t.Fatalf("banner first: %q", f)
	}
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
}
