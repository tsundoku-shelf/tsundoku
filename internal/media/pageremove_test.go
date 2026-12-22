package media

import (
	"archive/zip"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func TestPrepareComicPageRemoval(t *testing.T) {
	info := `<ComicInfo><PageCount>3</PageCount><Pages><Page Image="0"/><Page Image="1"/><Page Image="2" Type="Story"/></Pages></ComicInfo>`
	p := mediatest.Write(t, t.TempDir(), "x.cbz", mediatest.Zip(
		mediatest.File{Name: "ComicInfo.xml", Data: []byte(info)},
		mediatest.File{Name: "p1.jpg", Data: jpg(picture(300, 450, 1), 90)},
		mediatest.File{Name: "p2.jpg", Data: jpg(picture(300, 450, 2), 90)},
		mediatest.File{Name: "p3.jpg", Data: jpg(picture(300, 450, 3), 90)},
	))
	if _, err := PrepareComicPageRemoval(p, 2, 4); !errors.Is(err, ErrDupChanged) {
		t.Errorf("stale count: %v", err)
	}
	if _, err := PrepareComicPageRemoval(p, 3, 3); !IsSkip(err) {
		t.Errorf("page 3: %v", err)
	}
	pr, err := PrepareComicPageRemoval(p, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pr.Removed, []int{2}) || pr.Total != 3 {
		t.Errorf("removed %v of %d", pr.Removed, pr.Total)
	}
	if err := pr.Commit(); err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.OpenReader(p)
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	zr.Close()
	if !slices.Equal(names, []string{"ComicInfo.xml", "p1.jpg", "p3.jpg"}) {
		t.Errorf("%v", names)
	}
	got := readEntryOf(t, p, "ComicInfo.xml")
	if want := `<ComicInfo><PageCount>2</PageCount><Pages><Page Image="0"/><Page Image="1" Type="Story"/></Pages></ComicInfo>`; got != want {
		t.Errorf("ComicInfo %s", got)
	}
	if _, err := PrepareComicPageRemoval(p, 2, 2); !IsSkip(err) {
		t.Errorf("two pages: %v", err)
	}
}

func readEntryOf(t *testing.T, p, name string) string {
	t.Helper()
	a, err := openZip(p)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	files, err := a.ReadFiles([]string{name}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return string(files[name])
}

func TestPrepareEPUBPageRemoval(t *testing.T) {
	opf := `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title><meta name="cover" content="img-b"/></metadata>
  <manifest>
    <item id="c1" href="p1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="p%202.xhtml" media-type="application/xhtml+xml"/>
    <item id="t" href="text.xhtml" media-type="application/xhtml+xml"/>
    <item id="l" href="late.xhtml" media-type="application/xhtml+xml"/>
    <item id="img-a" href="a.jpg" media-type="image/jpeg"/>
    <item id="img-b" href="b.jpg" media-type="image/jpeg"/>
  </manifest>
  <spine><itemref idref="c1"/><itemref idref="c2"/><itemref idref="t"/><itemref idref="l"/></spine>
</package>`
	text := []byte(`<html><body><p>` + strings.Repeat("word ", 50) + `</p><a href="p%202.xhtml">c</a></body></html>`)
	p := epubWith(t,
		mediatest.File{Name: "OEBPS/content.opf", Data: []byte(opf)},
		mediatest.File{Name: "OEBPS/p1.xhtml", Data: picPage("a.jpg")},
		mediatest.File{Name: "OEBPS/p 2.xhtml", Data: picPage("b.jpg")},
		mediatest.File{Name: "OEBPS/text.xhtml", Data: text},
		mediatest.File{Name: "OEBPS/late.xhtml", Data: picPage("a.jpg")},
		mediatest.File{Name: "OEBPS/a.jpg", Data: jpg(picture(300, 450, 1), 90)},
		mediatest.File{Name: "OEBPS/b.jpg", Data: jpg(picture(300, 450, 2), 90)},
	)
	if d, _ := DetectDuplicateCover(p, EPUB); d != nil {
		t.Fatalf("the detector is not meant to find this: %+v", d)
	}
	for doc, want := range map[string]string{
		"OEBPS/p1.xhtml":   "first page",
		"OEBPS/text.xhtml": "not a single picture",
		"OEBPS/late.xhtml": "first three",
	} {
		if _, err := PrepareEPUBPageRemoval(p, doc); !IsSkip(err) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", doc, err)
		}
	}
	if _, err := PrepareEPUBPageRemoval(p, "OEBPS/gone.xhtml"); !errors.Is(err, ErrDupChanged) {
		t.Errorf("unknown document: %v", err)
	}
	pr, err := PrepareEPUBPageRemoval(p, "OEBPS/p%202.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pr.Removed, []int{2}) || pr.Total != 4 {
		t.Errorf("removed %v of %d", pr.Removed, pr.Total)
	}
	if err := pr.Commit(); err != nil {
		t.Fatal(err)
	}
	if o := readEntryOf(t, p, "OEBPS/content.opf"); strings.Contains(o, `"c2"`) || !strings.Contains(o, `href="b.jpg"`) {
		t.Errorf("OPF (the manifest cover stays):\n%s", o)
	}
	if got := readEntryOf(t, p, "OEBPS/text.xhtml"); !strings.Contains(got, `href="p1.xhtml"`) {
		t.Errorf("link not repointed: %s", got)
	}
}
