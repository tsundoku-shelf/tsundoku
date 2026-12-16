package media_test

import (
	"archive/zip"
	"bytes"
	"image/color"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

const opf2 = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="bookid">
  <!-- keep me -->
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:title>Old Title</dc:title>
    <dc:creator opf:role="aut">Old Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:1234</dc:identifier>
    <dc:contributor>Somebody</dc:contributor>
    <dc:subject>Fantasy</dc:subject>
    <meta name="custom:thing" content="keep"/>
  </metadata>
  <manifest>
    <item id="text" href="text.xhtml" media-type="application/xhtml+xml"/>
    %s
  </manifest>
  <spine><itemref idref="text"/></spine>
</package>`

const opf3 = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <!-- keep me -->
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title id="t1">Old Title</dc:title>
    <dc:creator id="c1">Old Author</dc:creator>
    <meta refines="#c1" property="role" scheme="marc:relators">aut</meta>
    <dc:identifier id="bookid">urn:uuid:1234</dc:identifier>
    <dc:subject>Fantasy</dc:subject>
    <meta property="dcterms:modified">2020-01-01T00:00:00Z</meta>
    <meta name="custom:thing" content="keep"/>
  </metadata>
  <manifest>
    <item id="text" href="text.xhtml" media-type="application/xhtml+xml"/>
    %s
  </manifest>
  <spine><itemref idref="text"/></spine>
</package>`

func epubFile(t *testing.T, dir string, v3 bool, manifestExtra string, extra ...mediatest.File) string {
	t.Helper()
	opf := opf2
	if v3 {
		opf = opf3
	}
	files := []mediatest.File{
		{Name: "mimetype", Data: []byte("application/epub+zip")},
		{Name: "META-INF/container.xml", Data: []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)},
		{Name: "OEBPS/content.opf", Data: []byte(strings.Replace(opf, "%s", manifestExtra, 1))},
		{Name: "OEBPS/text.xhtml", Data: []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Hello hello hello hello hello hello</p></body></html>`)},
	}
	return mediatest.Write(t, dir, "book.epub", mediatest.Zip(append(files, extra...)...))
}

func fullEmbed() *media.Embed {
	n := 8.0
	return &media.Embed{
		Title: "Guards! Guards!", SortTitle: "Guards! Guards!", Series: "Discworld", Number: &n, Count: 41,
		Authors: []media.EmbedPerson{
			{Name: "Terry Pratchett", Role: "author", Sort: "Pratchett, Terry"},
			{Name: "Andrea Kamphuis", Role: "translator", Sort: "Kamphuis, Andrea"},
			{Name: "Josh Kirby", Role: "illustrator"},
		},
		Summary: "The Watch & the dragon.\n\nSecond paragraph.", Publisher: "Gollancz", ReleaseDate: "1989-11-01",
		Language: "en", ISBN: "9780552134620", Genres: []string{"Fantasy"}, Tags: []string{"Humour"},
		IDs: map[string]string{"goodreads": "64216"},
	}
}

// commit writes e into the file and reports whether the file changed.
func commit(t *testing.T, p string, f media.Format, e *media.Embed) bool {
	t.Helper()
	prep, err := media.Prepare(p, f, e)
	if err != nil {
		t.Fatal(err)
	}
	if prep == nil {
		return false
	}
	if err := prep.Commit(); err != nil {
		t.Fatal(err)
	}
	return true
}

func readEntry(t *testing.T, p, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == name {
			rc, _ := f.Open()
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	t.Fatalf("%s: no entry %s", p, name)
	return ""
}

func TestWriteEPUBRoundTrip(t *testing.T) {
	for _, v3 := range []bool{false, true} {
		name := map[bool]string{false: "epub2", true: "epub3"}[v3]
		t.Run(name, func(t *testing.T) {
			p := epubFile(t, t.TempDir(), v3, "")
			e := fullEmbed()
			if !commit(t, p, media.EPUB, e) {
				t.Fatal("nothing written")
			}
			m, err := media.Read(p, media.EPUB)
			if err != nil {
				t.Fatal(err)
			}
			if m.Title != e.Title || m.Series != "Discworld" || m.Number == nil || *m.Number != 8 {
				t.Errorf("title/series: %q %q %v", m.Title, m.Series, m.Number)
			}
			wantAuthors := []media.Person{{Name: "Terry Pratchett", Role: "author"}, {Name: "Andrea Kamphuis", Role: "translator"}, {Name: "Josh Kirby", Role: "illustrator"}}
			if len(m.Authors) != 3 || m.Authors[0] != wantAuthors[0] || m.Authors[1] != wantAuthors[1] || m.Authors[2] != wantAuthors[2] {
				t.Errorf("authors: %+v", m.Authors)
			}
			if m.Summary != e.Summary || m.Publisher != "Gollancz" || m.ReleaseDate != "1989-11-01" || m.Year != 1989 ||
				m.Language != "en" || m.ISBN != "9780552134620" {
				t.Errorf("scalars: %+v", m)
			}
			if strings.Join(m.Genres, ",") != "Fantasy,Humour" {
				t.Errorf("subjects: %v", m.Genres)
			}

			opf := readEntry(t, p, "OEBPS/content.opf")
			for _, keep := range []string{"<!-- keep me -->", `name="custom:thing"`, "urn:uuid:1234"} {
				if !strings.Contains(opf, keep) {
					t.Errorf("OPF lost %q:\n%s", keep, opf)
				}
			}
			if strings.Count(opf, "<dc:creator") != 3 || strings.Contains(opf, "Old Author") {
				t.Errorf("creators not replaced:\n%s", opf)
			}
			if v3 {
				for _, want := range []string{`property="belongs-to-collection"`, `property="group-position"`, `property="file-as"`,
					`name="calibre:series"`, `property="dcterms:identifier">goodreads:64216<`, `2020-01-01T00:00:00Z`} {
					if !strings.Contains(opf, want) {
						t.Errorf("EPUB 3 OPF lacks %s:\n%s", want, opf)
					}
				}
			} else {
				for _, want := range []string{`opf:file-as="Pratchett, Terry"`, `opf:role="trl"`, `opf:scheme="GOODREADS"`,
					`name="calibre:series_index" content="8"`, `opf:scheme="ISBN"`} {
					if !strings.Contains(opf, want) {
						t.Errorf("EPUB 2 OPF lacks %s:\n%s", want, opf)
					}
				}
				if strings.Contains(opf, "belongs-to-collection") {
					t.Error("EPUB 2 must not get EPUB 3 collection markup")
				}
			}

			// The second time there is nothing to do.
			before, _ := os.Stat(p)
			time.Sleep(10 * time.Millisecond)
			if commit(t, p, media.EPUB, e) {
				t.Fatal("a file that says everything already was written again")
			}
			after, _ := os.Stat(p)
			if !before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() {
				t.Error("no-op write touched the file")
			}

			// Text with angle brackets is stored escaped and found equal afterwards.
			odd := fullEmbed()
			odd.Summary = "x < y and <b>bold</b>"
			if !commit(t, p, media.EPUB, odd) || commit(t, p, media.EPUB, odd) {
				t.Error("a summary with markup characters must be written once and then be stable")
			}
			odd.Summary = e.Summary
			commit(t, p, media.EPUB, odd)

			// One changed value changes only that value.
			e2 := fullEmbed()
			e2.Title = "Guards! Guards! (2nd)"
			e2.Genres = []string{"Fantasy", "Satire"}
			if !commit(t, p, media.EPUB, e2) {
				t.Fatal("change not written")
			}
			m2, _ := media.Read(p, media.EPUB)
			if m2.Title != e2.Title || len(m2.Authors) != 3 || strings.Join(m2.Genres, ",") != "Fantasy,Humour,Satire" {
				t.Errorf("after change: %+v", m2)
			}
			opf = readEntry(t, p, "OEBPS/content.opf")
			if strings.Count(opf, `name="calibre:series"`) != 1 || strings.Count(opf, "<dc:creator") != 3 {
				t.Errorf("duplicates after second write:\n%s", opf)
			}
		})
	}
}

type rawEntry struct {
	method uint16
	crc    uint32
	raw    []byte
}

func rawEntries(t *testing.T, p string) ([]string, map[string]rawEntry) {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var order []string
	out := map[string]rawEntry{}
	for _, f := range zr.File {
		r, err := f.OpenRaw()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		order = append(order, f.Name)
		out[f.Name] = rawEntry{f.Method, f.CRC32, b}
	}
	return order, out
}

func TestWriteEPUBKeepsZipIntact(t *testing.T) {
	big := bytes.Repeat([]byte("chapter text "), 5000)
	p := epubFile(t, t.TempDir(), true, "", mediatest.File{Name: "OEBPS/ch1.xhtml", Data: big},
		mediatest.File{Name: "OEBPS/images/a.png", Data: mediatest.PNG(40, 40, red)})
	order0, before := rawEntries(t, p)
	if order0[0] != "mimetype" || before["mimetype"].method != zip.Store {
		t.Fatal("fixture is not a proper EPUB")
	}
	if !commit(t, p, media.EPUB, fullEmbed()) {
		t.Fatal("nothing written")
	}
	order1, after := rawEntries(t, p)
	if strings.Join(order0, "|") != strings.Join(order1, "|") {
		t.Errorf("entries reordered: %v -> %v", order0, order1)
	}
	if order1[0] != "mimetype" || after["mimetype"].method != zip.Store {
		t.Error("mimetype must stay first and stored")
	}
	for name, b := range before {
		if name == "OEBPS/content.opf" {
			continue
		}
		a := after[name]
		if a.method != b.method || a.crc != b.crc || !bytes.Equal(a.raw, b.raw) {
			t.Errorf("%s was not copied byte for byte", name)
		}
	}
	if bytes.Equal(before["OEBPS/content.opf"].raw, after["OEBPS/content.opf"].raw) {
		t.Error("OPF unchanged")
	}
	if _, err := os.Stat(p + ".bak"); err == nil {
		t.Error("no backup files are made")
	}
	left, _ := os.ReadDir(strings.TrimSuffix(p, "/book.epub"))
	if len(left) != 1 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestWriteEPUBCover(t *testing.T) {
	jpeg, err := media.Thumbnail(mediatest.PNG(300, 450, red))
	if err != nil {
		t.Fatal(err)
	}
	for _, v3 := range []bool{false, true} {
		// A PNG cover stays a PNG: the JPEG is re-encoded into it.
		p := epubFile(t, t.TempDir(), v3, `<item id="cover-img" href="images/cover.png" media-type="image/png"`+map[bool]string{true: ` properties="cover-image"`}[v3]+`/>`,
			mediatest.File{Name: "OEBPS/images/cover.png", Data: mediatest.PNG(30, 45, red)})
		// the fixture needs a <meta name="cover"> in EPUB 2
		if !v3 {
			p = epubFile(t, t.TempDir(), v3, `<item id="cover-img" href="images/cover.png" media-type="image/png"/>`,
				mediatest.File{Name: "OEBPS/images/cover.png", Data: mediatest.PNG(30, 45, red)})
		}
		e := &media.Embed{Title: "T", Cover: jpeg}
		if !commit(t, p, media.EPUB, e) {
			t.Fatal("cover not written")
		}
		// The existing entry keeps its name and type, so the cover page stays right.
		got := readEntry(t, p, "OEBPS/images/cover.png")
		if !strings.HasPrefix(got, "\x89PNG") {
			t.Fatalf("v3=%v: cover entry is not a PNG any more", v3)
		}
		m, err := media.Read(p, media.EPUB)
		if err != nil || !bytes.Equal(m.Cover, []byte(got)) {
			t.Fatalf("v3=%v: cover after write: %v, %d bytes", v3, err, len(m.Cover))
		}
		if bytes.Contains([]byte(readEntry(t, p, "OEBPS/content.opf")), []byte("tsundoku-cover")) {
			t.Error("a new cover item was added")
		}
		if commit(t, p, media.EPUB, e) {
			t.Error("same cover written again")
		}

		// A JPEG cover is replaced where it is.
		other, _ := media.Thumbnail(mediatest.PNG(300, 450, blue))
		q := epubFile(t, t.TempDir(), v3, `<item id="cover-img" href="images/cover.jpg" media-type="image/jpeg"`+map[bool]string{true: ` properties="cover-image"`}[v3]+`/>`,
			mediatest.File{Name: "OEBPS/images/cover.jpg", Data: other})
		if !v3 {
			q = epubFile(t, t.TempDir(), v3, `<item id="cover-img" href="images/cover.jpg" media-type="image/jpeg"/>`,
				mediatest.File{Name: "OEBPS/images/cover.jpg", Data: other})
		}
		before := readEntry(t, q, "OEBPS/content.opf")
		if !commit(t, q, media.EPUB, &media.Embed{Cover: jpeg}) {
			t.Fatal("jpeg cover not replaced")
		}
		if readEntry(t, q, "OEBPS/images/cover.jpg") != string(jpeg) {
			t.Error("cover not replaced in place")
		}
		if readEntry(t, q, "OEBPS/content.opf") != before {
			t.Error("the OPF changed although only the image differs")
		}
	}
}

func TestWriteEPUBPNGCover(t *testing.T) {
	big := mediatest.PNG(600, 900, red)
	p := epubFile(t, t.TempDir(), true, `<item id="cover-img" href="images/c.png" media-type="image/png" properties="cover-image"/>`,
		mediatest.File{Name: "OEBPS/images/c.png", Data: mediatest.PNG(30, 45, blue)})
	if !commit(t, p, media.EPUB, &media.Embed{Cover: big}) {
		t.Fatal("not written")
	}
	if got := readEntry(t, p, "OEBPS/images/c.png"); got != string(big) {
		t.Error("PNG cover not replaced in place with the original")
	}
	if commit(t, p, media.EPUB, &media.Embed{Cover: big}) {
		t.Error("written twice")
	}
}

func TestWriteEPUBSkipsDRM(t *testing.T) {
	enc := func(alg string) string {
		return `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#"><EncryptionMethod Algorithm="` + alg + `"/></EncryptedData></encryption>`
	}
	drm := epubFile(t, t.TempDir(), false, "", mediatest.File{Name: "META-INF/encryption.xml", Data: []byte(enc("http://www.w3.org/2001/04/xmlenc#aes128-cbc"))})
	_, err := media.Prepare(drm, media.EPUB, fullEmbed())
	if !media.IsSkip(err) {
		t.Errorf("DRM EPUB: %v", err)
	}
	adobe := epubFile(t, t.TempDir(), false, "", mediatest.File{Name: "META-INF/rights.xml", Data: []byte("<rights/>")})
	if _, err := media.Prepare(adobe, media.EPUB, fullEmbed()); !media.IsSkip(err) {
		t.Errorf("rights.xml: %v", err)
	}
	fonts := epubFile(t, t.TempDir(), false, "", mediatest.File{Name: "META-INF/encryption.xml", Data: []byte(enc("http://www.idpf.org/2008/embedding"))})
	if prep, err := media.Prepare(fonts, media.EPUB, fullEmbed()); err != nil || prep == nil {
		t.Errorf("obfuscated fonts are no DRM: %v %v", prep, err)
	} else {
		prep.Discard()
	}
}

func TestOtherFormatsAreNotModified(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []media.Format{media.CBR, media.CB7, media.MOBI, media.AZW3, media.PDF} {
		if f.Writable() {
			t.Errorf("%s must not be writable", f)
		}
		if _, err := media.Prepare(mediatest.Write(t, dir, "x."+string(f), []byte("data")), f, fullEmbed()); !media.IsSkip(err) {
			t.Errorf("%s: %v", f, err)
		}
	}
	// A .cbz that is really a RAR file is left alone as well.
	rar := mediatest.Write(t, dir, "fake.cbz", mediatest.RAR(mediatest.File{Name: "1.png", Data: mediatest.PNG(5, 5, red)}))
	if _, err := media.Prepare(rar, media.CBZ, fullEmbed()); !media.IsSkip(err) {
		t.Errorf("RAR as CBZ: %v", err)
	}
}

func cbzFile(t *testing.T, dir string, files ...mediatest.File) string {
	t.Helper()
	files = append(files, mediatest.File{Name: "001.png", Data: mediatest.PNG(60, 90, red)},
		mediatest.File{Name: "002.png", Data: mediatest.PNG(60, 90, red)})
	return mediatest.Write(t, dir, "v01.cbz", mediatest.Zip(files...))
}

func TestWriteComicInfo(t *testing.T) {
	existing := mediatest.ComicInfo("Series", "Old Series", "Number", "1", "Notes", "scanned by me", "Characters", "Yotsuba")
	existing.Data = bytes.Replace(existing.Data, []byte("</ComicInfo>"), []byte("  <Pages><Page Image=\"0\" Type=\"FrontCover\"/><Page Image=\"1\"/></Pages>\n</ComicInfo>"), 1)
	p := cbzFile(t, t.TempDir(), existing)
	_, before := rawEntries(t, p)

	n := 3.0
	e := &media.Embed{
		Title: "Volume 3", Series: "Yotsuba&!", Number: &n, Count: 15, MangaVolume: true, ReadingDirection: "rtl",
		Authors: []media.EmbedPerson{{Name: "Kiyohiko Azuma", Role: "writer"}, {Name: "Kiyohiko Azuma", Role: "artist"},
			{Name: "Ed Editor", Role: "editor"}, {Name: "Tina Translator", Role: "translator"}},
		Summary: "Yotsuba moves.", Publisher: "Yen Press", ReleaseDate: "2005-06-17", Language: "en", ISBN: "9780759529427",
		AgeRating: "Teen", Genres: []string{"Comedy"}, Tags: []string{"Slice of Life"}, Web: "https://anilist.co/manga/30104", PageCount: 2,
	}
	if !commit(t, p, media.CBZ, e) {
		t.Fatal("nothing written")
	}
	m, ci, err := media.ReadComic(p, media.CBZ)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Volume 3" || m.Series != "Yotsuba&!" || m.Number == nil || *m.Number != 3 || m.Summary != "Yotsuba moves." ||
		m.Publisher != "Yen Press" || m.ReleaseDate != "2005-06-17" || m.Language != "en" || m.ISBN != "9780759529427" ||
		m.AgeRating != "Teen" || !m.RightToLeft || strings.Join(m.Genres, ",") != "Comedy" {
		t.Errorf("meta: %+v", m)
	}
	roles := map[string]string{}
	for _, a := range m.Authors {
		roles[a.Role] += a.Name + ";"
	}
	if roles["writer"] != "Kiyohiko Azuma;" || roles["penciller"] != "Kiyohiko Azuma;" || roles["editor"] != "Ed Editor;" || roles["translator"] != "Tina Translator;" {
		t.Errorf("roles: %v", roles)
	}
	if ci == nil || len(ci.Pages) != 2 || ci.Pages[0].Type != "FrontCover" {
		t.Errorf("pages not kept: %+v", ci)
	}
	xmlText := readEntry(t, p, "ComicInfo.xml")
	for _, want := range []string{"<Notes>scanned by me</Notes>", "<Characters>Yotsuba</Characters>", "<Volume>3</Volume>",
		"<Count>15</Count>", "<Tags>Slice of Life</Tags>", "<Web>https://anilist.co/manga/30104</Web>", "<Manga>YesAndRightToLeft</Manga>"} {
		if !strings.Contains(xmlText, want) {
			t.Errorf("ComicInfo lacks %s:\n%s", want, xmlText)
		}
	}
	if i, j := strings.Index(xmlText, "<Title>"), strings.Index(xmlText, "<Series>"); i < 0 || j < i {
		t.Errorf("elements out of schema order:\n%s", xmlText)
	}
	// The pages are untouched.
	_, after := rawEntries(t, p)
	for _, n := range []string{"001.png", "002.png"} {
		if after[n].crc != before[n].crc || !bytes.Equal(after[n].raw, before[n].raw) || after[n].method != before[n].method {
			t.Errorf("%s changed", n)
		}
	}
	st, _ := os.Stat(p)
	time.Sleep(10 * time.Millisecond)
	if commit(t, p, media.CBZ, e) {
		t.Fatal("no-op write rewrote the file")
	}
	if st2, _ := os.Stat(p); !st2.ModTime().Equal(st.ModTime()) {
		t.Error("no-op touched the file")
	}
}

// The cover artist of the edit form (cover_artist) goes into <CoverArtist> and is read back as the same role.
func TestWriteComicInfoCoverArtist(t *testing.T) {
	p := cbzFile(t, t.TempDir())
	n := 1.0
	e := &media.Embed{Title: "One", Series: "S", Number: &n, Authors: []media.EmbedPerson{{Name: "Cora Cover", Role: "cover_artist"}, {Name: "Wanda", Role: "writer"}}}
	if !commit(t, p, media.CBZ, e) {
		t.Fatal("not written")
	}
	if x := readEntry(t, p, "ComicInfo.xml"); !strings.Contains(x, "<CoverArtist>Cora Cover</CoverArtist>") {
		t.Fatalf("no cover artist:\n%s", x)
	}
	m, _, err := media.ReadComic(p, media.CBZ)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range m.Authors {
		got[a.Role] = a.Name
	}
	if got["cover_artist"] != "Cora Cover" || got["writer"] != "Wanda" {
		t.Errorf("roles: %v", got)
	}
	if commit(t, p, media.CBZ, e) {
		t.Error("written twice")
	}
}

func TestWriteComicInfoCreatesFile(t *testing.T) {
	p := cbzFile(t, t.TempDir())
	n := 1.0
	e := &media.Embed{Title: "One", Series: "S", Number: &n, Authors: []media.EmbedPerson{{Name: "A", Role: "author"}}, Year: 2010}
	if !commit(t, p, media.CBZ, e) {
		t.Fatal("not written")
	}
	m, ci, err := media.ReadComic(p, media.CBZ)
	if err != nil || ci == nil || m.Series != "S" || m.Year != 2010 || m.PageCount != 2 {
		t.Fatalf("%v %+v %+v", err, m, ci)
	}
	if commit(t, p, media.CBZ, e) {
		t.Error("written twice")
	}
}

func TestFingerprint(t *testing.T) {
	a := &media.Meta{Title: "A", Cover: []byte{1}}
	b := &media.Meta{Title: "A", Cover: []byte{1}}
	if media.Fingerprint(a) != media.Fingerprint(b) {
		t.Error("equal metadata, different fingerprints")
	}
	b.Cover = []byte{2}
	if media.Fingerprint(a) == media.Fingerprint(b) {
		t.Error("cover is part of the fingerprint")
	}
}

var blue = color.RGBA{30, 60, 200, 255}

// addRawDirs rewrites the zip at p with a directory entry per name in dirs, placed before the first
// entry inside it (at the end if none is). Like some zip tools, it stores them as Deflate with the
// 2-byte empty deflate stream. archive/zip refuses to write that, so the entries are written under a
// placeholder name ("dir?") and the final "?" is patched to "/" in the bytes.
func addRawDirs(t *testing.T, p string, dirs ...string) {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	done := map[string]bool{}
	raw := func(d string) {
		done[d] = true
		w, err := zw.CreateRaw(&zip.FileHeader{Name: strings.TrimSuffix(d, "/") + "?", Method: zip.Deflate, CompressedSize64: 2, UncompressedSize64: 0, CRC32: 0})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte{0x03, 0x00}); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		for _, d := range dirs {
			if !done[d] && strings.HasPrefix(f.Name, d) {
				raw(d)
			}
		}
		if err := zw.Copy(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range dirs {
		if !done[d] {
			raw(d)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	for _, d := range dirs {
		out = bytes.ReplaceAll(out, []byte(strings.TrimSuffix(d, "/")+"?"), []byte(d))
	}
	if err := os.WriteFile(p, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func zipOrder(t *testing.T, p string) []string {
	t.Helper()
	order, _ := rawEntries(t, p)
	return order
}

// Archives with directory entries (as some zip tools write them) can still be written back.
func TestWriteEPUBWithDirEntries(t *testing.T) {
	p := epubFile(t, t.TempDir(), true, "")
	addRawDirs(t, p, "META-INF/", "OEBPS/")
	before := zipOrder(t, p)
	if !commit(t, p, media.EPUB, fullEmbed()) {
		t.Fatal("nothing written")
	}
	after := zipOrder(t, p)
	if strings.Join(before, "|") != strings.Join(after, "|") {
		t.Errorf("entries changed: %v -> %v", before, after)
	}
	if after[0] != "mimetype" {
		t.Errorf("mimetype not first: %v", after)
	}
	for _, d := range []string{"META-INF/", "OEBPS/"} {
		found := false
		for _, n := range after {
			found = found || n == d
		}
		if !found {
			t.Errorf("directory entry %s lost", d)
		}
	}
	m, err := media.ReadEPUB(p)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Guards! Guards!" {
		t.Errorf("title not written: %q", m.Title)
	}
}

func TestWriteComicInfoWithDirEntries(t *testing.T) {
	p := cbzFile(t, t.TempDir())
	addRawDirs(t, p, "extras/")
	e := &media.Embed{Title: "Volume 3", Series: "S"}
	if !commit(t, p, media.CBZ, e) {
		t.Fatal("nothing written")
	}
	found := false
	for _, n := range zipOrder(t, p) {
		found = found || n == "extras/"
	}
	if !found {
		t.Error("directory entry lost")
	}
	m, _, err := media.ReadComic(p, media.CBZ)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Volume 3" || m.Series != "S" {
		t.Errorf("meta: %+v", m)
	}
}
