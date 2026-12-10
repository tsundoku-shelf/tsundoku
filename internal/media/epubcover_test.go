package media_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

const coverOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Old Title</dc:title>
    <dc:identifier id="bookid">urn:uuid:1234</dc:identifier>
  </metadata>
  <manifest>
    <item id="cover-page" href="xhtml/cover.xhtml" media-type="application/xhtml+xml"/>
    <item id="text" href="text.xhtml" media-type="application/xhtml+xml"/>
    %s
  </manifest>
  <spine><itemref idref="cover-page"/><itemref idref="text"/></spine>
</package>`

const imgPage = `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>Cover</title></head><body><div><img src="../images/cover.%s" alt="Cover"/></div></body></html>`

const svgPage = `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink"><head><title>Cover</title></head><body><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 900"><image width="600" height="900" xlink:href="../images/cover.%s"/></svg></body></html>`

func coverEPUB(t *testing.T, manifest, page string, extra ...mediatest.File) string {
	t.Helper()
	files := []mediatest.File{
		{Name: "mimetype", Data: []byte("application/epub+zip")},
		{Name: "META-INF/container.xml", Data: []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)},
		{Name: "OEBPS/content.opf", Data: []byte(strings.Replace(coverOPF, "%s", manifest, 1))},
		{Name: "OEBPS/xhtml/cover.xhtml", Data: []byte(page)},
		{Name: "OEBPS/text.xhtml", Data: []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Hello hello hello hello hello hello hello</p></body></html>`)},
	}
	return mediatest.Write(t, t.TempDir(), "book.epub", mediatest.Zip(append(files, extra...)...))
}

func entryNames(t *testing.T, p string) []string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		out = append(out, f.Name)
	}
	return out
}

func TestEPUBCoverReencodedIntoExistingEntry(t *testing.T) {
	jpeg, err := media.Thumbnail(mediatest.PNG(300, 450, red))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.Replace(imgPage, "%s", "png", 1)
	p := coverEPUB(t, `<item id="img" href="images/cover.png" media-type="image/png" properties="cover-image"/>`, page,
		mediatest.File{Name: "OEBPS/images/cover.png", Data: mediatest.PNG(30, 45, blue)})
	before := entryNames(t, p)
	if !commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
		t.Fatal("cover not written")
	}
	got := readEntry(t, p, "OEBPS/images/cover.png")
	if !strings.HasPrefix(got, "\x89PNG") || got == string(mediatest.PNG(30, 45, blue)) {
		t.Fatal("cover.png was not replaced by a PNG of the new cover")
	}
	if readEntry(t, p, "OEBPS/xhtml/cover.xhtml") != page {
		t.Error("cover page changed although the entry kept its name")
	}
	if strings.Join(entryNames(t, p), ",") != strings.Join(before, ",") {
		t.Errorf("entries changed: %v -> %v", before, entryNames(t, p))
	}
	if commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
		t.Error("written twice")
	}
}

func TestEPUBCoverReencodedIntoJPEGEntry(t *testing.T) {
	png := mediatest.PNG(300, 450, red)
	p := coverEPUB(t, `<item id="img" href="images/cover.jpg" media-type="image/jpeg" properties="cover-image"/>`,
		strings.Replace(imgPage, "%s", "jpg", 1),
		mediatest.File{Name: "OEBPS/images/cover.jpg", Data: []byte("\xff\xd8\xff old")})
	if !commit(t, p, media.EPUB, &media.Embed{Cover: png}) {
		t.Fatal("not written")
	}
	got := readEntry(t, p, "OEBPS/images/cover.jpg")
	if !strings.HasPrefix(got, "\xff\xd8\xff") || bytes.Contains([]byte(got), []byte("old")) {
		t.Fatal("entry is not a fresh JPEG")
	}
}

func TestEPUBCoverFallbackRewritesCoverPage(t *testing.T) {
	jpeg, _ := media.Thumbnail(mediatest.PNG(300, 450, red))
	for name, tpl := range map[string]string{"img": imgPage, "svg": svgPage} {
		t.Run(name, func(t *testing.T) {
			page := strings.Replace(tpl, "%s", "webp", 1)
			p := coverEPUB(t, `<item id="img" href="images/cover.webp" media-type="image/webp" properties="cover-image"/>`, page,
				mediatest.File{Name: "OEBPS/images/cover.webp", Data: []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")})
			if !commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
				t.Fatal("not written")
			}
			if readEntry(t, p, "OEBPS/tsundoku-cover.jpg") != string(jpeg) {
				t.Error("new cover entry missing")
			}
			got := readEntry(t, p, "OEBPS/xhtml/cover.xhtml")
			if strings.Contains(got, "cover.webp") || !strings.Contains(got, `../tsundoku-cover.jpg`) {
				t.Errorf("cover page not redirected: %s", got)
			}
			// the old image stays for other pages
			readEntry(t, p, "OEBPS/images/cover.webp")
			if commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
				t.Error("written twice")
			}
		})
	}
}

func TestEPUBCoverRepairsEarlierWrite(t *testing.T) {
	jpeg, _ := media.Thumbnail(mediatest.PNG(300, 450, red))
	page := strings.Replace(imgPage, "%s", "png", 1)
	// A file as an older version left it: our cover is the manifest cover, the page shows the old PNG.
	p := coverEPUB(t, `<item id="img" href="images/cover.png" media-type="image/png"/>
    <item id="tsundoku-cover" href="tsundoku-cover.jpg" media-type="image/jpeg" properties="cover-image"/>`, page,
		mediatest.File{Name: "OEBPS/images/cover.png", Data: mediatest.PNG(30, 45, blue)},
		mediatest.File{Name: "OEBPS/tsundoku-cover.jpg", Data: jpeg})
	if !commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
		t.Fatal("not repaired")
	}
	got := readEntry(t, p, "OEBPS/xhtml/cover.xhtml")
	if !strings.Contains(got, `src="../tsundoku-cover.jpg"`) || strings.Contains(got, "cover.png") {
		t.Errorf("cover page not repaired: %s", got)
	}
	if readEntry(t, p, "OEBPS/tsundoku-cover.jpg") != string(jpeg) {
		t.Error("cover changed")
	}
	if commit(t, p, media.EPUB, &media.Embed{Cover: jpeg}) {
		t.Error("repaired twice")
	}

	// A first page with text is not a picture page and stays.
	text := `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Chapter one begins here with a long title</h1><img src="../images/cover.png"/></body></html>`
	q := coverEPUB(t, `<item id="img" href="images/cover.png" media-type="image/png"/>
    <item id="tsundoku-cover" href="tsundoku-cover.jpg" media-type="image/jpeg" properties="cover-image"/>`, text,
		mediatest.File{Name: "OEBPS/images/cover.png", Data: mediatest.PNG(30, 45, blue)},
		mediatest.File{Name: "OEBPS/tsundoku-cover.jpg", Data: jpeg})
	if commit(t, q, media.EPUB, &media.Embed{Cover: jpeg}) {
		t.Error("a page with text was changed")
	}
}
