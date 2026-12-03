// Package mediatest builds small EPUB, MOBI, CBZ, CBR and CB7 files for tests, so the test suite
// needs no binary fixtures and no external tools.
package mediatest

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// File is a named file inside an archive.
type File struct {
	Name string
	Data []byte
}

// PNG returns a w×h PNG filled with c.
func PNG(w, h int, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// Write writes data to dir/rel, creating folders, and returns the full path.
func Write(t testing.TB, dir, rel string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Zip builds a ZIP archive with the files in order.
func Zip(files ...File) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		// An EPUB's mimetype entry is stored, not compressed.
		method := zip.Deflate
		if f.Name == "mimetype" {
			method = zip.Store
		}
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: method})
		_, _ = w.Write(f.Data)
	}
	_ = zw.Close()
	return buf.Bytes()
}

// EPUBOptions describe a generated EPUB.
type EPUBOptions struct {
	Title       string
	Authors     []string
	Roles       []string // MARC role per author ('aut' if missing or empty), e.g. "ill"
	Series      string
	SeriesIndex string
	Description string
	Language    string
	Date        string
	ISBN        string
	Cover       []byte // PNG; omitted if nil
	EPUB3       bool   // series as belongs-to-collection instead of calibre:series
}

// EPUB builds a minimal EPUB with an OPF that carries the given metadata.
func EPUB(o EPUBOptions) []byte {
	var md strings.Builder
	fmt.Fprintf(&md, "<dc:title>%s</dc:title>\n", xmlEscape(o.Title))
	for i, a := range o.Authors {
		role := "aut"
		if i < len(o.Roles) && o.Roles[i] != "" {
			role = o.Roles[i]
		}
		if o.EPUB3 {
			fmt.Fprintf(&md, "<dc:creator id=\"c%d\">%s</dc:creator>\n<meta refines=\"#c%d\" property=\"role\" scheme=\"marc:relators\">%s</meta>\n", i, xmlEscape(a), i, role)
		} else {
			fmt.Fprintf(&md, "<dc:creator opf:role=\"%s\">%s</dc:creator>\n", role, xmlEscape(a))
		}
	}
	if o.Description != "" {
		fmt.Fprintf(&md, "<dc:description>%s</dc:description>\n", xmlEscape(o.Description))
	}
	if o.Language != "" {
		fmt.Fprintf(&md, "<dc:language>%s</dc:language>\n", o.Language)
	}
	if o.Date != "" {
		fmt.Fprintf(&md, "<dc:date>%s</dc:date>\n", o.Date)
	}
	if o.ISBN != "" {
		fmt.Fprintf(&md, "<dc:identifier opf:scheme=\"ISBN\">%s</dc:identifier>\n", o.ISBN)
	}
	if o.Series != "" {
		if o.EPUB3 {
			fmt.Fprintf(&md, "<meta property=\"belongs-to-collection\" id=\"s\">%s</meta>\n<meta refines=\"#s\" property=\"collection-type\">series</meta>\n<meta refines=\"#s\" property=\"group-position\">%s</meta>\n", xmlEscape(o.Series), o.SeriesIndex)
		} else {
			fmt.Fprintf(&md, "<meta name=\"calibre:series\" content=\"%s\"/>\n<meta name=\"calibre:series_index\" content=\"%s\"/>\n", xmlEscape(o.Series), o.SeriesIndex)
		}
	}
	manifest := `<item id="text" href="text.xhtml" media-type="application/xhtml+xml"/>`
	if o.Cover != nil {
		md.WriteString(`<meta name="cover" content="cover-img"/>` + "\n")
		manifest += `<item id="cover-img" href="images/cover.png" media-type="image/png"/>`
	}
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
` + md.String() + `</metadata>
<manifest>` + manifest + `</manifest>
<spine><itemref idref="text"/></spine>
</package>`
	files := []File{
		{"mimetype", []byte("application/epub+zip")},
		{"META-INF/container.xml", []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)},
		{"OEBPS/content.opf", []byte(opf)},
		{"OEBPS/text.xhtml", []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Hello</p></body></html>`)},
	}
	if o.Cover != nil {
		files = append(files, File{"OEBPS/images/cover.png", o.Cover})
	}
	return Zip(files...)
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xmlEscapeTo(&b, s)
	return b.String()
}

func xmlEscapeTo(b *bytes.Buffer, s string) error {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	_, err := b.WriteString(r.Replace(s))
	return err
}

// ComicInfo returns a ComicInfo.xml file with the given elements, e.g. ComicInfo("Series", "Saga", "Number", "1").
func ComicInfo(kv ...string) File {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n<ComicInfo>\n")
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, "  <%s>%s</%s>\n", kv[i], xmlEscape(kv[i+1]), kv[i])
	}
	b.WriteString("</ComicInfo>\n")
	return File{"ComicInfo.xml", []byte(b.String())}
}

// RAR builds an uncompressed RAR 4 archive ("stored" method).
func RAR(files ...File) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x00}) // marker
	block := func(body []byte) {
		var crc [2]byte
		binary.LittleEndian.PutUint16(crc[:], uint16(crc32.ChecksumIEEE(body)))
		out.Write(crc[:])
		out.Write(body)
	}
	// Main archive header: type, flags, size, 6 reserved bytes.
	main := []byte{0x73, 0, 0, 13, 0, 0, 0, 0, 0, 0, 0}
	block(main)
	for _, f := range files {
		name := []byte(f.Name)
		var h bytes.Buffer
		le := func(v any) { _ = binary.Write(&h, binary.LittleEndian, v) }
		h.WriteByte(0x74)              // file header
		le(uint16(0x8000))             // data follows
		le(uint16(32 + len(name)))     // header size
		le(uint32(len(f.Data)))        // packed size
		le(uint32(len(f.Data)))        // unpacked size
		h.WriteByte(0)                 // host OS: MS-DOS
		le(crc32.ChecksumIEEE(f.Data)) // file CRC
		le(uint32(0x5A210000))         // DOS time (2025-01-01)
		h.WriteByte(20)                // version needed
		h.WriteByte(0x30)              // method: store
		le(uint16(len(name)))
		le(uint32(0x20)) // attributes: archive
		h.Write(name)
		block(h.Bytes())
		out.Write(f.Data)
	}
	out.Write([]byte{0xC4, 0x3D, 0x7B, 0x00, 0x40, 0x07, 0x00}) // end of archive
	return out.Bytes()
}

// SevenZip builds a 7z archive that stores every file uncompressed in its own folder (Copy coder).
func SevenZip(files ...File) []byte {
	var packed bytes.Buffer
	for _, f := range files {
		packed.Write(f.Data)
	}
	var h bytes.Buffer
	num := func(v uint64) { writeNumber(&h, v) }
	n := uint64(len(files))

	h.WriteByte(0x01) // Header
	h.WriteByte(0x04) // MainStreamsInfo
	h.WriteByte(0x06) // PackInfo
	num(0)
	num(n)
	h.WriteByte(0x09) // Size
	for _, f := range files {
		num(uint64(len(f.Data)))
	}
	h.WriteByte(0x00)
	h.WriteByte(0x07) // UnpackInfo
	h.WriteByte(0x0B) // Folder
	num(n)
	h.WriteByte(0) // not external
	for range files {
		num(1)            // one coder
		h.WriteByte(0x01) // simple coder, 1-byte ID
		h.WriteByte(0x00) // Copy
	}
	h.WriteByte(0x0C) // CodersUnpackSize
	for _, f := range files {
		num(uint64(len(f.Data)))
	}
	h.WriteByte(0x00)
	h.WriteByte(0x08) // SubStreamsInfo
	h.WriteByte(0x0A) // CRC
	h.WriteByte(1)    // all defined
	for _, f := range files {
		_ = binary.Write(&h, binary.LittleEndian, crc32.ChecksumIEEE(f.Data))
	}
	h.WriteByte(0x00)
	h.WriteByte(0x00) // end MainStreamsInfo
	h.WriteByte(0x05) // FilesInfo
	num(n)
	var names bytes.Buffer
	names.WriteByte(0) // not external
	for _, f := range files {
		for _, u := range utf16.Encode([]rune(f.Name)) {
			_ = binary.Write(&names, binary.LittleEndian, u)
		}
		names.Write([]byte{0, 0})
	}
	h.WriteByte(0x11) // Name
	num(uint64(names.Len()))
	h.Write(names.Bytes())
	h.WriteByte(0x00) // end FilesInfo
	h.WriteByte(0x00) // end Header

	var start bytes.Buffer
	_ = binary.Write(&start, binary.LittleEndian, uint64(packed.Len()))
	_ = binary.Write(&start, binary.LittleEndian, uint64(h.Len()))
	_ = binary.Write(&start, binary.LittleEndian, crc32.ChecksumIEEE(h.Bytes()))

	var out bytes.Buffer
	out.Write([]byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C, 0, 4})
	_ = binary.Write(&out, binary.LittleEndian, crc32.ChecksumIEEE(start.Bytes()))
	out.Write(start.Bytes())
	out.Write(packed.Bytes())
	out.Write(h.Bytes())
	return out.Bytes()
}

func writeNumber(b *bytes.Buffer, v uint64) {
	first := byte(0)
	mask := byte(0x80)
	i := 0
	for ; i < 8; i++ {
		if v < uint64(1)<<(7*(i+1)) {
			first |= byte(v >> (8 * i))
			break
		}
		first |= mask
		mask >>= 1
	}
	b.WriteByte(first)
	for j := 0; j < i; j++ {
		b.WriteByte(byte(v >> (8 * j)))
	}
}

// MOBI builds a minimal MOBI file with an EXTH title, author and cover image.
func MOBI(title, author string, cover []byte) []byte {
	be := binary.BigEndian
	// EXTH
	var exth bytes.Buffer
	type rec struct {
		typ  uint32
		data []byte
	}
	recs := []rec{{503, []byte(title)}, {100, []byte(author)}}
	if cover != nil {
		recs = append(recs, rec{201, be.AppendUint32(nil, 0)})
	}
	var body bytes.Buffer
	for _, r := range recs {
		_ = binary.Write(&body, be, r.typ)
		_ = binary.Write(&body, be, uint32(8+len(r.data)))
		body.Write(r.data)
	}
	exth.WriteString("EXTH")
	_ = binary.Write(&exth, be, uint32(12+body.Len()))
	_ = binary.Write(&exth, be, uint32(len(recs)))
	exth.Write(body.Bytes())
	for exth.Len()%4 != 0 {
		exth.WriteByte(0)
	}

	const mobiHeaderLen = 232
	rec0 := make([]byte, 16+mobiHeaderLen)
	be.PutUint16(rec0[0:], 1) // compression: none
	be.PutUint32(rec0[4:], 5) // text length
	be.PutUint16(rec0[8:], 1) // text records
	be.PutUint16(rec0[10:], 4096)
	copy(rec0[16:], "MOBI")
	be.PutUint32(rec0[20:], mobiHeaderLen)
	be.PutUint32(rec0[24:], 2)     // mobi book
	be.PutUint32(rec0[28:], 65001) // UTF-8
	nameOff := len(rec0) + exth.Len()
	be.PutUint32(rec0[84:], uint32(nameOff))
	be.PutUint32(rec0[88:], uint32(len(title)))
	be.PutUint32(rec0[108:], 2) // first image record
	be.PutUint32(rec0[128:], 0x40)
	rec0 = append(rec0, exth.Bytes()...)
	rec0 = append(rec0, title...)
	rec0 = append(rec0, 0, 0)

	records := [][]byte{rec0, []byte("Hello")}
	if cover != nil {
		records = append(records, cover)
	}
	var out bytes.Buffer
	name := make([]byte, 32)
	copy(name, strings.ReplaceAll(title, " ", "_"))
	out.Write(name)
	out.Write(make([]byte, 28)) // attributes .. sort info
	out.WriteString("BOOKMOBI")
	out.Write(make([]byte, 8)) // unique id seed, next record list
	_ = binary.Write(&out, be, uint16(len(records)))
	off := 78 + 8*len(records) + 2
	for i, r := range records {
		_ = binary.Write(&out, be, uint32(off))
		_ = binary.Write(&out, be, uint32(i*2)) // attributes + unique id
		off += len(r)
	}
	out.Write([]byte{0, 0})
	for _, r := range records {
		out.Write(r)
	}
	return out.Bytes()
}
