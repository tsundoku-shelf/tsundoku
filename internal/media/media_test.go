package media_test

import (
	"image/color"
	"os/exec"
	"sort"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

var red = color.RGBA{200, 30, 30, 255}

func TestReadEPUB(t *testing.T) {
	for _, epub3 := range []bool{false, true} {
		dir := t.TempDir()
		p := mediatest.Write(t, dir, "book.epub", mediatest.EPUB(mediatest.EPUBOptions{
			Title: "Guards! Guards!", Authors: []string{"Terry Pratchett"},
			Series: "Discworld", SeriesIndex: "8", Description: "<p>The <b>Watch</b></p>",
			Language: "en", Date: "1989-11-01T00:00:00+00:00", ISBN: "9780552134620",
			Cover: mediatest.PNG(600, 900, red), EPUB3: epub3,
		}))
		m, err := media.Read(p, media.DetectFormat(p))
		if err != nil {
			t.Fatal(err)
		}
		if m.Title != "Guards! Guards!" || m.Series != "Discworld" || m.Number == nil || *m.Number != 8 {
			t.Errorf("epub3=%v: got title=%q series=%q number=%v", epub3, m.Title, m.Series, m.Number)
		}
		if len(m.Authors) != 1 || m.Authors[0] != (media.Person{Name: "Terry Pratchett", Role: "author"}) {
			t.Errorf("authors = %+v", m.Authors)
		}
		if m.Summary != "The Watch" || m.Year != 1989 || m.ReleaseDate != "1989-11-01" || m.ISBN != "9780552134620" {
			t.Errorf("summary=%q year=%d date=%q isbn=%q", m.Summary, m.Year, m.ReleaseDate, m.ISBN)
		}
		if len(m.Cover) == 0 {
			t.Error("no cover")
		}
	}
}

func comicFiles() []mediatest.File {
	return []mediatest.File{
		{Name: "page10.jpg", Data: mediatest.PNG(10, 10, red)}, // misnamed PNG: decoding sniffs content
		{Name: "page2.png", Data: mediatest.PNG(10, 10, red)},
		{Name: "page1.png", Data: mediatest.PNG(300, 450, red)},
		mediatest.ComicInfo("Series", "Saga", "Number", "7", "Writer", "Brian K. Vaughan",
			"Penciller", "Fiona Staples", "Year", "2013", "Month", "4", "Manga", "YesAndRightToLeft"),
		{Name: "__MACOSX/._page1.png", Data: []byte("junk")},
	}
}

func TestReadComicArchives(t *testing.T) {
	for name, data := range map[string][]byte{
		"saga.cbz": mediatest.Zip(comicFiles()...),
		"saga.cbr": mediatest.RAR(comicFiles()...),
		"saga.cb7": mediatest.SevenZip(comicFiles()...),
	} {
		t.Run(name, func(t *testing.T) {
			p := mediatest.Write(t, t.TempDir(), name, data)
			m, err := media.Read(p, media.DetectFormat(p))
			if err != nil {
				t.Fatal(err)
			}
			if m.Series != "Saga" || m.Number == nil || *m.Number != 7 || m.PageCount != 3 {
				t.Errorf("series=%q number=%v pages=%d", m.Series, m.Number, m.PageCount)
			}
			if m.ReleaseDate != "2013-04" || !m.RightToLeft {
				t.Errorf("date=%q rtl=%v", m.ReleaseDate, m.RightToLeft)
			}
			if len(m.Authors) != 2 || m.Authors[1].Role != "penciller" {
				t.Errorf("authors = %+v", m.Authors)
			}
			thumb, err := media.Thumbnail(m.Cover)
			if err != nil {
				t.Fatalf("cover: %v", err)
			}
			if len(thumb) == 0 {
				t.Error("empty thumbnail")
			}
		})
	}
}

func TestCBRThatIsAZip(t *testing.T) {
	p := mediatest.Write(t, t.TempDir(), "renamed.cbr", mediatest.Zip(comicFiles()...))
	if _, err := media.Read(p, media.CBR); err != nil {
		t.Fatal(err)
	}
}

func TestComicWithoutImages(t *testing.T) {
	p := mediatest.Write(t, t.TempDir(), "empty.cbz", mediatest.Zip(mediatest.File{Name: "readme.txt", Data: []byte("x")}))
	m, err := media.Read(p, media.CBZ)
	if err == nil || m == nil {
		t.Fatalf("want error and non-nil meta, got %v, %v", m, err)
	}
}

func TestReadMOBI(t *testing.T) {
	p := mediatest.Write(t, t.TempDir(), "book.azw3", mediatest.MOBI("Mort", "Terry Pratchett", mediatest.PNG(60, 90, red)))
	m, err := media.Read(p, media.DetectFormat(p))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Mort" || len(m.Authors) != 1 || m.Authors[0].Name != "Terry Pratchett" {
		t.Errorf("title=%q authors=%+v", m.Title, m.Authors)
	}
	if _, err := media.Thumbnail(m.Cover); err != nil {
		t.Errorf("cover: %v", err)
	}
}

func TestNaturalSort(t *testing.T) {
	in := []string{"p10.jpg", "p2.jpg", "P1.jpg", "p02a.jpg", "cover.jpg"}
	sort.Slice(in, func(i, j int) bool { return media.NaturalLess(in[i], in[j]) })
	want := []string{"cover.jpg", "P1.jpg", "p2.jpg", "p02a.jpg", "p10.jpg"}
	for i := range want {
		if in[i] != want[i] {
			t.Fatalf("got %v, want %v", in, want)
		}
	}
}

func TestParsePDFDict(t *testing.T) {
	// "Ä" as UTF-16BE hex, an escaped parenthesis and an octal escape.
	got := media.ParsePDFDictForTest([]byte(`<</Title(Die \(neue\) Welt\341)/Author<FEFF00C4>/Pages 3 0 R>>`))
	if got["Title"] != "Die (neue) Weltá" || got["Author"] != "Ä" {
		t.Errorf("got %q", got)
	}
}

func TestReadPDFWithoutMutool(t *testing.T) {
	if _, err := exec.LookPath("mutool"); err == nil {
		t.Skip("mutool installed; the fallback is not used")
	}
	pdf := "%PDF-1.4\n1 0 obj <</Type /Catalog /Pages 2 0 R>> endobj\n" +
		"2 0 obj <</Type /Pages /Kids [3 0 R 4 0 R] /Count 2>> endobj\n" +
		"3 0 obj <</Type /Page /Parent 2 0 R>> endobj\n4 0 obj <</Type /Page /Parent 2 0 R>> endobj\n" +
		"trailer <</Root 1 0 R>>\n%%EOF\n"
	p := mediatest.Write(t, t.TempDir(), "doc.pdf", []byte(pdf))
	m, err := media.Read(p, media.PDF)
	if err != nil || m.PageCount != 2 {
		t.Errorf("pages = %d, err = %v", m.PageCount, err)
	}
}
