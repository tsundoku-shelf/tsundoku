package media

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeTestZip(t *testing.T, sizes []int) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, n := range sizes {
		w, err := zw.Create(fmt.Sprintf("p%02d.jpg", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, n))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "a.cbz")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadFilesBudgetStops(t *testing.T) {
	a, err := OpenArchive(writeTestZip(t, []int{100, 100, 100, 100}), CBZ)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	files, err := a.ReadFilesBudget(PageNames(a), 1000, 150)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("budget 150 with 100-byte pages should stop after 2 files, got %d", len(files))
	}
	// A budget smaller than one file still makes progress.
	files, _ = a.ReadFilesBudget(PageNames(a), 1000, 1)
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1", len(files))
	}
}

func TestReadEachBatches(t *testing.T) {
	a, err := OpenArchive(writeTestZip(t, []int{100, 100, 5000, 100, 100, 100}), CBZ)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var got []string
	skipped, err := ReadEach(a, PageNames(a), 1000, 250, 4, func(n string, data []byte) error {
		got = append(got, n)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0] != "p00.jpg" || got[4] != "p05.jpg" {
		t.Fatalf("got %v", got)
	}
	if len(skipped) != 1 || skipped[0] != "p02.jpg" {
		t.Fatalf("skipped = %v, want [p02.jpg]", skipped)
	}
}

func TestReadEachCallbackError(t *testing.T) {
	a, err := OpenArchive(writeTestZip(t, []int{10, 10, 10}), CBZ)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	stop := errors.New("stop")
	n := 0
	_, err = ReadEach(a, PageNames(a), 1000, 0, 0, func(string, []byte) error {
		n++
		if n == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || n != 2 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}
