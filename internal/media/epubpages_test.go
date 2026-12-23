package media_test

import (
	"context"
	"encoding/binary"
	"os"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

type pagesEPUB struct {
	docs     []string // bodies of the spine documents
	meta     string
	manifest string
	files    []mediatest.File
}

func (e pagesEPUB) build() []byte {
	var manifest, spine strings.Builder
	files := []mediatest.File{{Name: "META-INF/container.xml", Data: []byte(`<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`)}}
	for i, body := range e.docs {
		id := "d" + string(rune('a'+i))
		// The href is URL-encoded and has a fragment; the file name has a space.
		manifest.WriteString(`<item id="` + id + `" href="Text/a%20` + id + `.xhtml#x" media-type="application/xhtml+xml"/>`)
		spine.WriteString(`<itemref idref="` + id + `"/>`)
		files = append(files, mediatest.File{Name: "OEBPS/Text/a " + id + ".xhtml",
			Data: []byte(`<?xml version="1.0"?><html><head><title/><style>p { color: red }</style></head><body>` + body + `</body></html>`)})
	}
	// A missing document and one outside the reading order do not count.
	manifest.WriteString(`<item id="gone" href="gone.xhtml" media-type="application/xhtml+xml"/>`)
	spine.WriteString(`<itemref idref="gone"/><itemref idref="da" linear="no"/>`)
	opf := `<package><metadata>` + e.meta + `</metadata><manifest>` + manifest.String() + e.manifest + `</manifest><spine>` + spine.String() + `</spine></package>`
	files = append(files, mediatest.File{Name: "OEBPS/content.opf", Data: []byte(opf)})
	return mediatest.Zip(append(files, e.files...)...)
}

func text(n int) string { return "<p>" + strings.Repeat("a", n) + "</p>" }

func TestEPUBPages(t *testing.T) {
	nav := func(n int) pagesEPUB {
		return pagesEPUB{
			docs:     []string{text(18000)}, // estimate 10
			manifest: `<item id="nav" href="nav.xhtml" properties="nav" media-type="application/xhtml+xml"/>`,
			files: []mediatest.File{{Name: "OEBPS/nav.xhtml", Data: []byte(`<html><body><nav epub:type="toc"><a href="x">x</a></nav>` +
				`<nav epub:type="page-list"><ol>` + strings.Repeat(`<li><a href="x#p">1</a></li>`, n) + `</ol></nav><a href="y">y</a></body></html>`)}},
		}
	}
	ncx := pagesEPUB{
		docs:     []string{text(18000)},
		manifest: `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
		files: []mediatest.File{{Name: "OEBPS/toc.ncx", Data: []byte(`<ncx><navMap/><pageList>` +
			strings.Repeat(`<pageTarget value="1"><content src="x"/></pageTarget>`, 14) + `</pageList></ncx>`)}},
	}
	cases := []struct {
		name      string
		epub      pagesEPUB
		pages     int
		estimated bool
	}{
		{"text", pagesEPUB{docs: []string{text(1800), text(1)}}, 2, true},
		{"white space, entities, hidden", pagesEPUB{docs: []string{strings.Repeat("a   \n\t ", 900) + "<script>" + strings.Repeat("x", 9000) + "</script>" + strings.Repeat("&amp;", 2)}}, 2, true},
		{"CJK", pagesEPUB{docs: []string{strings.Repeat("漢", 1200)}}, 2, true},
		{"image pages", pagesEPUB{docs: []string{`<img src="a.png"/>`, `<svg><image href="b.png"/></svg>`, text(100)}}, 3, true},
		{"fixed layout", pagesEPUB{docs: []string{text(9000), text(1), ""}, meta: `<meta property="rendition:layout">pre-paginated</meta>`}, 4, false},
		{"nav page list", nav(12), 12, false},
		{"implausibly short page list", nav(3), 10, true},
		{"implausibly long page list", nav(31), 10, true},
		{"NCX page list", ncx, 14, false},
		{"broken XHTML", pagesEPUB{docs: []string{"<p><b>" + strings.Repeat("a", 3600) + "</i></div <<<"}}, 2, true},
		{"nothing to count", pagesEPUB{docs: []string{""}}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := mediatest.Write(t, t.TempDir(), "b.epub", c.epub.build())
			m, err := media.ReadEPUB(p)
			if err != nil {
				t.Fatal(err)
			}
			only, err := media.ReadPages(context.Background(), p, media.EPUB)
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range []*media.Meta{m, only} {
				if got.PageCount != c.pages || got.PagesEstimated != c.estimated {
					t.Errorf("pages %d (estimated %v), want %d (%v)", got.PageCount, got.PagesEstimated, c.pages, c.estimated)
				}
			}
			// The count of an e-book is not part of the fingerprint recorded for written files.
			without := *m
			without.PageCount = 0
			if media.Fingerprint(m) != media.Fingerprint(&without) {
				t.Error("the page count changes the fingerprint")
			}
		})
	}
}

func TestMOBIPages(t *testing.T) {
	data := mediatest.MOBI("Mort", "Terry Pratchett", nil)
	record0 := binary.BigEndian.Uint32(data[78:82])
	binary.BigEndian.PutUint32(data[record0+4:], 2300*7+1)
	p := mediatest.Write(t, t.TempDir(), "b.mobi", data)
	m, err := media.ReadMOBI(p)
	if err != nil {
		t.Fatal(err)
	}
	only, err := media.ReadPages(context.Background(), p, media.AZW3)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []*media.Meta{m, only} {
		if got.PageCount != 8 || !got.PagesEstimated {
			t.Errorf("pages %d, estimated %v", got.PageCount, got.PagesEstimated)
		}
	}
	if err := os.WriteFile(p, []byte("not a mobi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := media.ReadPages(context.Background(), p, media.MOBI); err == nil {
		t.Error("no error for a broken file")
	}
}
