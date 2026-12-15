package media

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	xdraw "golang.org/x/image/draw"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// picture draws a coloured test picture; different seeds give different pictures.
func picture(w, h, seed int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + (x*200/w+seed*37)%200), uint8(60 + (y*180/h+seed*91)%180), uint8(120 + seed*23%100), 255})
		}
	}
	// blocks at seed dependent places
	for i := 0; i < 5; i++ {
		bx, by := (seed*53+i*97)%(w-w/4), (seed*29+i*61)%(h-h/4)
		c := color.RGBA{uint8(255 - i*40), uint8(i*50 + seed*7), uint8(seed * 31), 255}
		draw.Draw(img, image.Rect(bx, by, bx+w/5, by+h/6), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return img
}

func jpg(img image.Image, q int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: q})
	return b.Bytes()
}

func pngBytes(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func grey(img image.Image) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
			out.Set(x, y, g)
		}
	}
	return out
}

func scale(img image.Image, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return out
}

func TestSameImage(t *testing.T) {
	a := picture(600, 900, 1)
	orig := jpg(a, 92)
	if !SameImage(orig, orig) {
		t.Error("identical bytes must be the same")
	}
	if !SameImage(orig, jpg(a, 55)) {
		t.Error("re-encoded JPEG must be the same")
	}
	if !SameImage(orig, pngBytes(scale(a, 400, 600))) {
		t.Error("a resized copy must be the same")
	}
	if SameImage(orig, jpg(picture(600, 900, 2), 92)) {
		t.Error("different pictures must differ")
	}
	if SameImage(orig, jpg(picture(900, 900, 1), 92)) {
		t.Error("a different shape must differ")
	}
	// B/W title page that reprints the cover is not its copy; a plain B/W page is not either.
	if SameImage(orig, jpg(grey(a), 92)) {
		t.Error("a black and white print is not a duplicate of a colour cover")
	}
	bw := image.NewRGBA(image.Rect(0, 0, 600, 900))
	draw.Draw(bw, bw.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(bw, image.Rect(100, 300, 500, 340), image.NewUniform(color.Black), image.Point{}, draw.Src)
	if SameImage(orig, jpg(bw, 92)) {
		t.Error("a title page is not a cover")
	}
	flat := func(c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 100, 150))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		return pngBytes(img)
	}
	if SameImage(flat(color.RGBA{200, 0, 0, 255}), flat(color.RGBA{0, 0, 200, 255})) || SameImage(flat(color.White), flat(color.Black)) {
		t.Error("flat pictures of different colours are not the same")
	}
	if SameImage(nil, orig) || SameImage([]byte("junk"), []byte("jank")) {
		t.Error("undecodable data is never the same")
	}
}

func TestDetectComicDup(t *testing.T) {
	a := picture(600, 900, 1)
	b := picture(600, 900, 2)
	c := picture(600, 900, 3)
	names := []string{"p001.jpg", "p002.jpg", "p003.jpg", "p004.jpg"}

	d := DetectComicDup(names, [][]byte{jpg(a, 90), jpg(a, 60), jpg(b, 90)}, -1)
	if d == nil || d.Level != DupSame || len(d.Pages) != 2 || d.Pages[1].Page != 2 || d.Keep != 0 {
		t.Fatalf("same cover: %+v", d)
	}
	d = DetectComicDup(names, [][]byte{jpg(a, 90), jpg(b, 90), jpg(a, 90)}, 2)
	if d == nil || len(d.Pages) != 2 || d.Pages[1].Page != 3 || d.Keep != 1 {
		t.Fatalf("page 3 is a copy, ComicInfo names it the cover: %+v", d)
	}
	if d := DetectComicDup(names, [][]byte{jpg(a, 90), jpg(b, 90), jpg(c, 90)}, -1); d != nil {
		t.Errorf("different pictures: %+v", d)
	}
	if d := DetectComicDup(names, [][]byte{jpg(a, 90), jpg(grey(a), 90), jpg(c, 90)}, -1); d != nil {
		t.Errorf("black and white print: %+v", d)
	}
	// A page equal to page 4 or later is not looked at.
	if d := DetectComicDup(names, [][]byte{jpg(a, 90), jpg(b, 90), jpg(c, 90), jpg(a, 90)}, -1); d != nil {
		t.Errorf("fourth page: %+v", d)
	}

	// Different pictures, but a prepended cover.
	pre := []string{"000_cover.jpg", "001.jpg", "002.jpg", "003.jpg"}
	d = DetectComicDup(pre, [][]byte{jpg(b, 90), jpg(a, 90), jpg(c, 90)}, -1)
	if d == nil || d.Level != DupDifferent || len(d.Pages) != 2 {
		t.Fatalf("prepended cover: %+v", d)
	}
	// Colour insert page: neither name looks like a cover.
	plain := []string{"001.jpg", "002.jpg", "003.jpg", "004.jpg"}
	if d := DetectComicDup(plain, [][]byte{jpg(b, 90), jpg(a, 90), jpg(c, 90)}, -1); d != nil {
		t.Errorf("colour insert page: %+v", d)
	}
	// Another folder.
	dir := []string{"cover/c.jpg", "pages/001.jpg", "pages/002.jpg"}
	if d := DetectComicDup(dir, [][]byte{jpg(b, 90), jpg(a, 90), jpg(c, 90)}, -1); d == nil || d.Level != DupDifferent {
		t.Errorf("another folder: %+v", d)
	}
	// A page of another shape is not a second cover.
	if d := DetectComicDup(pre, [][]byte{jpg(b, 90), jpg(picture(1200, 700, 5), 90), jpg(c, 90)}, -1); d != nil {
		t.Errorf("spread page: %+v", d)
	}
}

func TestPrepareDuplicateCoverCBZ(t *testing.T) {
	a, b, c := picture(300, 450, 1), picture(300, 450, 2), picture(300, 450, 3)
	info := `<?xml version="1.0"?>
<ComicInfo>
  <Title>T</Title>
  <PageCount>4</PageCount>
  <Pages>
    <Page Image="0" Type="FrontCover" />
    <Page Image="1" />
    <Page Image="2" Type="Story"/>
    <Page Image="3" />
  </Pages>
</ComicInfo>`
	dir := t.TempDir()
	p := mediatest.Write(t, dir, "x.cbz", mediatest.Zip(
		mediatest.File{Name: "ComicInfo.xml", Data: []byte(info)},
		mediatest.File{Name: "p1.jpg", Data: jpg(a, 90)},
		mediatest.File{Name: "p2.jpg", Data: jpg(a, 50)},
		mediatest.File{Name: "p3.jpg", Data: jpg(b, 90)},
		mediatest.File{Name: "p4.jpg", Data: jpg(c, 90)},
	))
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	d, err := DetectDuplicateCover(p, CBZ)
	if err != nil || d == nil || d.Level != DupSame {
		t.Fatalf("detect: %+v %v", d, err)
	}
	pr, err := PrepareDuplicateCoverRemoval(p, CBZ, d, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := pr.Commit(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o640 {
		t.Errorf("permissions %v", st.Mode())
	}
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	var ci string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.Name == "ComicInfo.xml" {
			rc, _ := f.Open()
			var buf bytes.Buffer
			buf.ReadFrom(rc)
			rc.Close()
			ci = buf.String()
		}
	}
	if strings.Join(names, ",") != "ComicInfo.xml,p1.jpg,p3.jpg,p4.jpg" {
		t.Errorf("entries %v", names)
	}
	want := `<?xml version="1.0"?>
<ComicInfo>
  <Title>T</Title>
  <PageCount>3</PageCount>
  <Pages>
    <Page Image="0" Type="FrontCover" />
    <Page Image="1" Type="Story"/>
    <Page Image="2"/>
  </Pages>
</ComicInfo>`
	if ci != want {
		t.Errorf("ComicInfo:\n%s", ci)
	}
	if again, _ := DetectDuplicateCover(p, CBZ); again != nil {
		t.Errorf("still flagged: %+v", again)
	}
	// A stale finding is refused.
	if _, err := PrepareDuplicateCoverRemoval(p, CBZ, d, 0); err != ErrDupChanged {
		t.Errorf("stale: %v", err)
	}
}

func TestPrepareDuplicateCoverCBZKeepSecond(t *testing.T) {
	a, b := picture(300, 450, 1), picture(300, 450, 2)
	p := mediatest.Write(t, t.TempDir(), "x.cbz", mediatest.Zip(
		mediatest.File{Name: "000_cover.jpg", Data: jpg(b, 90)},
		mediatest.File{Name: "001.jpg", Data: jpg(a, 90)},
		mediatest.File{Name: "002.jpg", Data: jpg(picture(300, 450, 3), 90)},
	))
	d, _ := DetectDuplicateCover(p, CBZ)
	if d == nil || d.Level != DupDifferent {
		t.Fatalf("%+v", d)
	}
	pr, err := PrepareDuplicateCoverRemoval(p, CBZ, d, 1)
	if err != nil {
		t.Fatal(err)
	}
	pr.Commit()
	zr, _ := zip.OpenReader(p)
	defer zr.Close()
	if len(zr.File) != 2 || zr.File[0].Name != "001.jpg" {
		t.Errorf("%v", zr.File)
	}
}

func epubWith(t *testing.T, files ...mediatest.File) string {
	t.Helper()
	base := []mediatest.File{
		{Name: "mimetype", Data: []byte("application/epub+zip")},
		{Name: "META-INF/container.xml", Data: []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)},
	}
	return mediatest.Write(t, t.TempDir(), "b.epub", mediatest.Zip(append(base, files...)...))
}

func picPage(img string) []byte {
	return []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>x</title></head><body><div><img src="` + img + `" alt=""/></div></body></html>`)
}

func TestEPUBDuplicateCoverPage(t *testing.T) {
	a := picture(300, 450, 1)
	opf := `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title><meta name="cover" content="img-a"/></metadata>
  <manifest>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="c1" href="cover1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="cover2.xhtml" media-type="application/xhtml+xml"/>
    <item id="t" href="text.xhtml" media-type="application/xhtml+xml"/>
    <item id="img-a" href="images/a.jpg" media-type="image/jpeg"/>
    <item id="img-b" href="images/b.jpg" media-type="image/jpeg"/>
  </manifest>
  <spine toc="ncx"><itemref idref="c1"/><itemref idref="c2"/><itemref idref="t"/></spine>
  <guide><reference type="cover" title="Cover" href="cover2.xhtml"/></guide>
</package>`
	ncx := `<ncx><navMap><navPoint><content src="cover2.xhtml"/></navPoint><navPoint><content src="text.xhtml#x"/></navPoint></navMap></ncx>`
	p := epubWith(t,
		mediatest.File{Name: "OEBPS/content.opf", Data: []byte(opf)},
		mediatest.File{Name: "OEBPS/toc.ncx", Data: []byte(ncx)},
		mediatest.File{Name: "OEBPS/cover1.xhtml", Data: picPage("images/a.jpg")},
		mediatest.File{Name: "OEBPS/cover2.xhtml", Data: picPage("images/b.jpg")},
		mediatest.File{Name: "OEBPS/text.xhtml", Data: []byte(`<html><body><p>` + strings.Repeat("word ", 50) + `</p></body></html>`)},
		mediatest.File{Name: "OEBPS/images/a.jpg", Data: jpg(a, 90)},
		mediatest.File{Name: "OEBPS/images/b.jpg", Data: jpg(a, 40)},
	)
	d, err := DetectDuplicateCover(p, EPUB)
	if err != nil || d == nil || d.Level != DupSame || d.Action != DupRemove || len(d.Pages) != 2 || d.Keep != 0 {
		t.Fatalf("%+v %v", d, err)
	}
	pr, err := PrepareDuplicateCoverRemoval(p, EPUB, d, 0)
	if err != nil {
		t.Fatal(err)
	}
	pr.Commit()
	zr, _ := zip.OpenReader(p)
	defer zr.Close()
	got := map[string]string{}
	var order []string
	for _, f := range zr.File {
		rc, _ := f.Open()
		var buf bytes.Buffer
		buf.ReadFrom(rc)
		rc.Close()
		got[f.Name] = buf.String()
		order = append(order, f.Name)
	}
	if order[0] != "mimetype" {
		t.Errorf("order %v", order)
	}
	if _, ok := got["OEBPS/cover2.xhtml"]; ok {
		t.Error("removed page is still in the archive")
	}
	if _, ok := got["OEBPS/images/b.jpg"]; ok {
		t.Error("unused image is still in the archive")
	}
	if _, ok := got["OEBPS/images/a.jpg"]; !ok {
		t.Error("the cover image is gone")
	}
	o := got["OEBPS/content.opf"]
	for _, bad := range []string{`id="c2"`, `idref="c2"`, "img-b"} {
		if strings.Contains(o, bad) {
			t.Errorf("OPF still has %s:\n%s", bad, o)
		}
	}
	if !strings.Contains(o, `<reference type="cover" title="Cover" href="cover1.xhtml"/>`) {
		t.Errorf("guide not repointed:\n%s", o)
	}
	if !strings.Contains(got["OEBPS/toc.ncx"], `<content src="cover1.xhtml"/>`) || !strings.Contains(got["OEBPS/toc.ncx"], "text.xhtml#x") {
		t.Errorf("NCX: %s", got["OEBPS/toc.ncx"])
	}
	if again, _ := DetectDuplicateCover(p, EPUB); again != nil {
		t.Errorf("still flagged: %+v", again)
	}
	if n, err := EPUBSpineCount(p); err != nil || n != 2 {
		t.Errorf("spine %d %v", n, err)
	}
}

func TestEPUBDetectLevels(t *testing.T) {
	a, b := jpg(picture(300, 450, 1), 90), jpg(picture(300, 450, 2), 90)
	txt := epubDupPage{Doc: "t.xhtml", ID: "t"}
	pic := func(doc, img string, data []byte) epubDupPage {
		return epubDupPage{Doc: doc, ID: doc, Image: img, Data: data}
	}

	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "a.jpg", a), txt, pic("d.xhtml", "b.jpg", b)}, "a.jpg", a); d != nil {
		t.Errorf("text between: %+v", d)
	}
	d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", a), pic("d.xhtml", "page.jpg", b), txt}, "cover.jpg", a)
	if d == nil || d.Level != DupDifferent || d.Action != DupRemove {
		t.Errorf("two picture pages, one named cover: %+v", d)
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "i1.jpg", a), pic("d.xhtml", "i2.jpg", b), txt}, "i1.jpg", a); d != nil {
		t.Errorf("illustration after cover: %+v", d)
	}
	// Old cover page, newer manifest cover.
	d = detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", a), txt}, "tsundoku-cover.jpg", b)
	if d == nil || d.Action != DupRepoint || d.Keep != 1 || d.Pages[1].Name != "tsundoku-cover.jpg" {
		t.Errorf("repoint: %+v", d)
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "x.jpg", a), txt}, "y.jpg", b); d != nil {
		t.Errorf("no cover-like name: %+v", d)
	}
}

func TestPicturePage(t *testing.T) {
	if img, ok := picturePage(picPage("../img/a.jpg"), "OEBPS/text/c.xhtml"); !ok || img != "OEBPS/img/a.jpg" {
		t.Errorf("%q %v", img, ok)
	}
	svg := []byte(`<html><body><svg xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="a.jpg"/></svg></body></html>`)
	if _, ok := picturePage(svg, "c.xhtml"); !ok {
		t.Error("svg image page")
	}
	long := []byte(`<html><body><img src="a.jpg"/><p>` + strings.Repeat("x", 41) + `</p></body></html>`)
	if _, ok := picturePage(long, "c.xhtml"); ok {
		t.Error("text page")
	}
	two := []byte(`<html><body><img src="a.jpg"/><img src="b.jpg"/></body></html>`)
	if _, ok := picturePage(two, "c.xhtml"); ok {
		t.Error("two images")
	}
	_ = filepath.Join
}

// ---- title page heuristic ----

func titlePageImg(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	black := image.NewUniform(color.Black)
	for i, bw := range []int{60, 45, 30} { // title, subtitle, author bars
		y := h/4 + i*h/10
		draw.Draw(img, image.Rect(w/2-bw*w/200, y, w/2+bw*w/200, y+h/40), black, image.Point{}, draw.Src)
	}
	draw.Draw(img, image.Rect(w/2-w/20, h*3/4, w/2+w/20, h*3/4+w/10), image.NewUniform(color.RGBA{200, 40, 40, 255}), image.Point{}, draw.Src)
	return img
}

func mangaCoverImg(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{235}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, h/3, w, h), image.NewUniform(color.Gray{40}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(w/5, h/2, w*4/5, h*9/10), image.NewUniform(color.Gray{150}), image.Point{}, draw.Src)
	return img
}

func whiteCoverWithArtImg(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(w/10, h/3, w*9/10, h*9/10), picture(w, h, 4).SubImage(image.Rect(0, 0, w*8/10, h*6/10)), image.Point{}, draw.Src)
	return img
}

func TestLooksLikeTitlePage(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"white page with text and emblem", jpg(titlePageImg(600, 900), 85), true},
		{"white page with text, png", pngBytes(titlePageImg(600, 900)), true},
		{"full colour picture", jpg(picture(600, 900, 1), 90), false},
		{"b/w manga cover", jpg(mangaCoverImg(600, 900), 90), false},
		{"b/w manga cover, grey only", jpg(grey(picture(600, 900, 2)), 90), false},
		{"mostly white cover with large colour art", jpg(whiteCoverWithArtImg(600, 900), 90), false},
		{"undecodable", []byte("nope"), false},
	}
	for _, tc := range tests {
		if got := looksLikeTitlePage(tc.data); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDupDifferentIgnoresTitlePages(t *testing.T) {
	cover := jpg(picture(600, 900, 1), 90)
	cover2 := jpg(picture(600, 900, 2), 90)
	title := jpg(titlePageImg(600, 900), 85)
	page := jpg(picture(600, 900, 3), 90)

	pre := []string{"000_cover.jpg", "001.jpg", "002.jpg"}
	if d := DetectComicDup(pre, [][]byte{cover, cover2, page}, -1); d == nil || d.Level != DupDifferent {
		t.Errorf("two real covers: %+v", d)
	}
	if d := DetectComicDup(pre, [][]byte{cover, title, page}, -1); d != nil {
		t.Errorf("comic: title page second: %+v", d)
	}
	if d := DetectComicDup(pre, [][]byte{title, cover, page}, -1); d != nil {
		t.Errorf("comic: title page first: %+v", d)
	}

	txt := epubDupPage{Doc: "t.xhtml", ID: "t"}
	pic := func(doc, img string, data []byte) epubDupPage {
		return epubDupPage{Doc: doc, ID: doc, Image: img, Data: data}
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", cover), pic("d.xhtml", "page.jpg", cover2), txt}, "cover.jpg", cover); d == nil || d.Level != DupDifferent {
		t.Errorf("epub: two real covers: %+v", d)
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", cover), pic("d.xhtml", "page.jpg", title), txt}, "cover.jpg", cover); d != nil {
		t.Errorf("epub pair with title page: %+v", d)
	}
	// Repoint.
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", cover), txt}, "tsundoku-cover.jpg", cover2); d == nil || d.Action != DupRepoint {
		t.Errorf("repoint, two real covers: %+v", d)
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", title), txt}, "tsundoku-cover.jpg", cover2); d != nil {
		t.Errorf("repoint, page is a title page: %+v", d)
	}
	if d := detectEPUBDup([]epubDupPage{pic("c.xhtml", "cover.jpg", cover), txt}, "tsundoku-cover.jpg", title); d != nil {
		t.Errorf("repoint, manifest cover is a title page: %+v", d)
	}
}
