package media

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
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

// fakeArchive returns, per call, the subset of the requested names chosen by pick.
type fakeArchive struct {
	calls int
	pick  func(call int, names []string) []string
}

func (f *fakeArchive) Names() []string                                   { return nil }
func (f *fakeArchive) Close() error                                      { return nil }
func (f *fakeArchive) ExtractTo(string, io.Writer, int64) (int64, error) { return 0, nil }
func (f *fakeArchive) ReadFiles(names []string, limit int64) (map[string][]byte, error) {
	return f.ReadFilesBudget(names, limit, 0)
}
func (f *fakeArchive) ReadFilesBudget(names []string, limit, budget int64) (map[string][]byte, error) {
	f.calls++
	out := map[string][]byte{}
	for _, n := range f.pick(f.calls, names) {
		out[n] = []byte(n)
	}
	return out, nil
}

func TestReadEachStrictOrderWithNonPrefixSubset(t *testing.T) {
	// Every call returns the first name plus the last requested one (a non-prefix subset).
	f := &fakeArchive{pick: func(_ int, names []string) []string {
		if len(names) == 1 {
			return names
		}
		return []string{names[len(names)-1], names[0]}
	}}
	names := []string{"a", "b", "c", "d", "e"}
	var got []string
	skipped, err := ReadEach(f, names, 100, 0, 0, func(n string, _ []byte) error {
		got = append(got, n)
		return nil
	})
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
	if fmt.Sprint(got) != fmt.Sprint(names) {
		t.Fatalf("got %v, want %v", got, names)
	}
}

func TestReadEachEmptyPrefixFallback(t *testing.T) {
	// The first name is never returned while others are; the loop must still terminate.
	f := &fakeArchive{pick: func(_ int, names []string) []string {
		if len(names) > 1 {
			return names[1:]
		}
		return nil
	}}
	var got []string
	skipped, err := ReadEach(f, []string{"a", "b", "c"}, 100, 0, 0, func(n string, _ []byte) error {
		got = append(got, n)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[b c]" || fmt.Sprint(skipped) != "[a]" {
		t.Fatalf("got %v skipped %v", got, skipped)
	}
}

func TestExtractToZip(t *testing.T) {
	a, err := OpenArchive(writeTestZip(t, []int{100, 5000}), CBZ)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var buf bytes.Buffer
	n, err := a.ExtractTo("p00.jpg", &buf, 100)
	if err != nil || n != 100 || buf.Len() != 100 {
		t.Fatalf("n=%d len=%d err=%v", n, buf.Len(), err)
	}
	buf.Reset()
	if _, err := a.ExtractTo("p01.jpg", &buf, 4999); !errors.Is(err, ErrEntryTooLarge) {
		t.Fatalf("err = %v, want ErrEntryTooLarge", err)
	}
	if _, err := a.ExtractTo("nope", &buf, 10); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("err = %v, want ErrEntryNotFound", err)
	}
}

func TestCopyLimitedCountsRealBytes(t *testing.T) {
	// A source that lies about its size is caught by counting what is actually produced.
	var buf bytes.Buffer
	_, err := copyLimited(&buf, bytes.NewReader(make([]byte, 1000)), 999)
	if !errors.Is(err, ErrEntryTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if buf.Len() > 1000 {
		t.Fatalf("wrote %d bytes", buf.Len())
	}
	buf.Reset()
	if n, err := copyLimited(&buf, bytes.NewReader(make([]byte, 1000)), 1000); err != nil || n != 1000 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
