package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// limitsZip writes a ZIP (read through the same Archive interface as RAR and 7z) with n pages of size bytes.
func limitsZip(t *testing.T, n, size int) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < n; i++ {
		w, _ := zw.Create(fmt.Sprintf("p%03d.jpg", i))
		_, _ = w.Write(bytes.Repeat([]byte{byte('a' + i%20)}, size))
	}
	_ = zw.Close()
	p := filepath.Join(t.TempDir(), "in.cbr")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func setLimits(t *testing.T, page, batch, total int64, pages int) {
	oldP, oldB, oldT, oldN := maxPage, batchBytes, maxTotalBytes, maxTotalPages
	maxPage, batchBytes, maxTotalBytes, maxTotalPages = page, batch, total, pages
	t.Cleanup(func() { maxPage, batchBytes, maxTotalBytes, maxTotalPages = oldP, oldB, oldT, oldN })
}

func TestRepackComicBatchBudgetStillComplete(t *testing.T) {
	setLimits(t, 1000, 250, 1<<20, 100)
	src := limitsZip(t, 10, 100)
	dst := filepath.Join(t.TempDir(), "out.cbz")
	n, err := repackComic(context.Background(), src, media.CBR, dst, nil)
	if err != nil || n != 10 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestRepackComicCaps(t *testing.T) {
	cases := []struct {
		name             string
		page, batch, tot int64
		pages            int
		wantErr          string
	}{
		{"total bytes", 1000, 250, 450, 100, "unpacks to more than"},
		{"page count", 1000, 250, 1 << 20, 5, "too many pages"},
		{"page size", 50, 250, 1 << 20, 100, "could not be read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setLimits(t, c.page, c.batch, c.tot, c.pages)
			dst := filepath.Join(t.TempDir(), "out.cbz")
			_, err := repackComic(context.Background(), limitsZip(t, 10, 100), media.CBR, dst, nil)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want %q", err, c.wantErr)
			}
			if _, err := os.Stat(dst); err == nil {
				t.Fatal("partial output was left behind")
			}
		})
	}
}
