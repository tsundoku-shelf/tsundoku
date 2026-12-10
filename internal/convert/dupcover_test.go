package convert_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func pic(seed, quality int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 240, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 240; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + (x*200/240+seed*37)%200), uint8(60 + (y*180/360+seed*91)%180), uint8(120 + seed*23%100), 255})
		}
	}
	for i := 0; i < 5; i++ {
		bx, by := (seed*53+i*97)%180, (seed*29+i*61)%270
		draw.Draw(img, image.Rect(bx, by, bx+50, by+60), image.NewUniform(color.RGBA{uint8(255 - i*40), uint8(i*50 + seed*7), uint8(seed * 31), 255}), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: quality})
	return b.Bytes()
}

func dupCBZ() []byte {
	return mediatest.Zip(
		mediatest.File{Name: "ComicInfo.xml", Data: []byte("<ComicInfo>\n  <Title>Vol</Title>\n  <PageCount>3</PageCount>\n</ComicInfo>")},
		mediatest.File{Name: "p1.jpg", Data: pic(1, 90)},
		mediatest.File{Name: "p2.jpg", Data: pic(1, 50)},
		mediatest.File{Name: "p3.jpg", Data: pic(2, 90)},
	)
}

func checkLib(t *testing.T, e *env) {
	t.Helper()
	if err := e.svc.StartDuplicateCheck(e.libID, false); err != nil {
		t.Fatal(err)
	}
	e.svc.WaitDup(e.libID)
}

func TestDuplicateCoverCheckRemoveRestore(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := e.write("S/S v01.cbz", dupCBZ())
	e.write("S/S v02.cbz", mediatest.Zip(
		mediatest.File{Name: "a.jpg", Data: pic(3, 90)}, mediatest.File{Name: "b.jpg", Data: pic(4, 90)}))
	e.doScan()
	id := e.bookID(p)
	orig, _ := os.ReadFile(p)

	if e.count(`SELECT COUNT(*) FROM books WHERE duplicate_cover IS NULL`) != 2 {
		t.Fatal("new books are not checked yet")
	}
	checkLib(t, e)
	c, err := e.svc.DuplicateCounts(context.Background(), e.libID)
	if err != nil || c[e.libID].Flagged != 1 || c[e.libID].Same != 1 || c[e.libID].Unchecked != 0 {
		t.Fatalf("counts %+v %v", c, err)
	}

	j, err := e.svc.RemoveDuplicateCover(context.Background(), id, -1)
	if err != nil {
		t.Fatal(err)
	}
	if j.Kind != "cover" || j.Status != "done" || !j.CanRestore || j.SourceFormat != "cbz" || j.TargetFormat != "cbz" {
		t.Fatalf("job %+v", j)
	}
	b := e.book(id)
	if b.Path != p || b.Pages.Int64 != 2 {
		t.Fatalf("book %+v", b)
	}
	if e.count(`SELECT COUNT(*) FROM books WHERE id = ? AND duplicate_cover = '' AND writeback_spec IS NULL`, id) != 1 {
		t.Error("flag not cleared")
	}
	if res := e.doScan(); res.Updated != 0 || res.Added != 0 || res.Removed != 0 {
		t.Errorf("the scanner sees a change: %+v", res)
	}
	if !exists(j.BackupPath) {
		t.Error("original not kept")
	}
	// The history lists it as a finished entry; a conversion of the book is not confused by it.
	if got, _, _ := e.svc.List(context.Background(), convert.ListFilter{LibraryID: e.libID}); len(got) != 1 || got[0].Kind != "cover" {
		t.Errorf("history %+v", got)
	}

	if _, err := e.svc.Restore(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(p)
	if !bytes.Equal(now, orig) {
		t.Error("restore did not bring the original back")
	}
	if e.book(id).Pages.Int64 != 3 || e.count(`SELECT COUNT(*) FROM books WHERE id = ? AND duplicate_cover IS NULL`, id) != 1 {
		t.Errorf("book after restore %+v", e.book(id))
	}
	if res := e.doScan(); res.Updated != 0 || res.Removed != 0 {
		t.Errorf("scan after restore: %+v", res)
	}
	if !exists(p) {
		t.Fatal("restore removed the file")
	}
}

func TestDuplicateCoverNeverInReadOnlyLibraries(t *testing.T) {
	e := newEnv(t, library.KindManga, "readonly", "")
	p := e.write("S/S v01.cbz", dupCBZ())
	e.doScan()
	checkLib(t, e)
	id := e.bookID(p)
	if e.count(`SELECT COUNT(*) FROM books WHERE duplicate_cover <> ''`) != 1 {
		t.Fatal("a read-only library is still checked")
	}
	orig, _ := os.ReadFile(p)
	if _, err := e.svc.RemoveDuplicateCover(context.Background(), id, -1); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("err %v", err)
	}
	if err := e.svc.StartRemoveSame(context.Background(), e.libID); !errors.Is(err, convert.ErrReadOnly) {
		t.Errorf("bulk err %v", err)
	}
	if now, _ := os.ReadFile(p); !bytes.Equal(now, orig) {
		t.Error("file touched")
	}
}

func TestDuplicateCoverBulkOnlySame(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	same := e.write("S/S v01.cbz", dupCBZ())
	diff := e.write("S/S v02.cbz", mediatest.Zip(
		mediatest.File{Name: "000_cover.jpg", Data: pic(5, 90)},
		mediatest.File{Name: "001.jpg", Data: pic(1, 90)},
		mediatest.File{Name: "002.jpg", Data: pic(2, 90)},
	))
	e.doScan()
	checkLib(t, e)
	c, _ := e.svc.DuplicateCounts(context.Background(), e.libID)
	if c[e.libID].Flagged != 2 || c[e.libID].Same != 1 {
		t.Fatalf("counts %+v", c)
	}
	if err := e.svc.StartRemoveSame(context.Background(), e.libID); err != nil {
		t.Fatal(err)
	}
	e.svc.WaitDup(e.libID)
	if st := e.svc.DupStatus(e.libID); st.Done != 1 || st.Failed != 0 {
		t.Errorf("status %+v", st)
	}
	if e.book(e.bookID(same)).Pages.Int64 != 2 || e.book(e.bookID(diff)).Pages.Int64 != 3 {
		t.Error("only the certain case may be removed")
	}
	// The other one is decided by a person: keep the second picture.
	if _, err := e.svc.RemoveDuplicateCover(context.Background(), e.bookID(diff), 1); err != nil {
		t.Fatal(err)
	}
	if e.book(e.bookID(diff)).Pages.Int64 != 2 {
		t.Error("not removed")
	}
	if d, err := media.DetectDuplicateCover(diff, media.CBZ); err != nil || d != nil {
		t.Errorf("still flagged %+v %v", d, err)
	}
	if _, err := e.svc.RemoveDuplicateCover(context.Background(), e.bookID(diff), 0); !errors.Is(err, convert.ErrNoDuplicate) {
		t.Errorf("second removal: %v", err)
	}
}

func TestDuplicateCoverChangedFileIsRefused(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed", "cbz")
	p := e.write("S/S v01.cbz", dupCBZ())
	e.doScan()
	checkLib(t, e)
	e.write("S/S v01.cbz", mediatest.Zip(
		mediatest.File{Name: "p1.jpg", Data: pic(1, 90)}, mediatest.File{Name: "p2.jpg", Data: pic(7, 90)}, mediatest.File{Name: "p3.jpg", Data: pic(8, 90)}))
	_, err := e.svc.RemoveDuplicateCover(context.Background(), e.bookID(p), -1)
	if !errors.Is(err, convert.ErrDupChanged) {
		t.Fatalf("err %v", err)
	}
	if e.count(`SELECT COUNT(*) FROM conversions`) != 0 {
		t.Error("a refused cleanup left a history entry")
	}
}
