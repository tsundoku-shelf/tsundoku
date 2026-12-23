package media

import (
	"archive/zip"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// The page count of an EPUB. A reflowable book has no pages of its own, so unless the file says how
// many the printed edition has (or is fixed-layout), the count is estimated from the text.
const (
	// charsPerPage is the German "Normseite", close to a paperback page.
	charsPerPage = 1800
	// cjkWeight is how many characters a CJK character counts for: a page of them holds far fewer.
	cjkWeight = 3
	// imagePageChars: a document with less text than this but with an image is one page.
	imagePageChars = 50

	maxSpineDocs    = 10000
	maxPageDocBytes = 16 << 20  // read of one document
	maxPagesBytes   = 256 << 20 // read of all documents together
	maxPageToken    = 4 << 20   // buffered by the tokenizer
)

// countEPUBPages sets m.PageCount and m.PagesEstimated from the content of the book. It never fails:
// what cannot be read is left out, and a book with nothing to count keeps PageCount 0.
func countEPUBPages(a *zipArchive, pkg *opfPackage, opfPath string, m *Meta) {
	m.BookPages = true
	hrefs := make(map[string]string, len(pkg.Manifest))
	for _, it := range pkg.Manifest {
		hrefs[it.ID] = it.Href
	}
	var spine []*zip.File // documents of the linear reading order
	items := 0            // linear reading order items, whether their file exists or not
	seen := map[*zip.File]bool{}
	for _, ref := range pkg.Spine {
		href, ok := hrefs[ref.IDRef]
		if !ok || strings.EqualFold(strings.TrimSpace(ref.Linear), "no") || items >= maxSpineDocs {
			continue
		}
		items++
		// A document listed twice is read once.
		if f := a.resolve(opfPath, href); f != nil && !seen[f] {
			seen[f] = true
			spine = append(spine, f)
		}
	}

	if fixedLayout(pkg) {
		m.PageCount = items
		return
	}

	budget := int64(maxPagesBytes)
	// each runs fn over the tokens of a document.
	each := func(f *zip.File, fn func(*html.Tokenizer)) {
		if f == nil || budget <= 0 {
			return
		}
		rc, err := f.Open()
		if err != nil {
			return
		}
		defer rc.Close()
		limit := min(budget, maxPageDocBytes)
		lr := &io.LimitedReader{R: rc, N: limit}
		z := html.NewTokenizer(lr)
		z.SetMaxBuf(maxPageToken)
		fn(z)
		budget -= limit - lr.N
	}

	chars, imagePages := 0, 0
	for _, f := range spine {
		var n int
		var image bool
		each(f, func(z *html.Tokenizer) { n, image = documentText(z) })
		if n < imagePageChars && image {
			imagePages++
		} else {
			chars += n
		}
	}
	estimate := (chars+charsPerPage-1)/charsPerPage + imagePages
	if estimate == 0 {
		return
	}
	m.PageCount, m.PagesEstimated = estimate, true

	// A list of the printed edition's pages is better than the estimate, if it can be one.
	for _, it := range pkg.Manifest {
		var n int
		switch {
		case strings.Contains(" "+it.Properties+" ", " nav "):
			each(a.resolve(opfPath, it.Href), func(z *html.Tokenizer) { n = navPages(z) })
		case it.MediaType == "application/x-dtbncx+xml":
			each(a.resolve(opfPath, it.Href), func(z *html.Tokenizer) { n = ncxPages(z) })
		}
		if n > 0 && n*3 >= estimate && n <= estimate*3 {
			m.PageCount, m.PagesEstimated = n, false
			return
		}
	}
}

// fixedLayout reports whether the whole book is pre-paginated.
func fixedLayout(pkg *opfPackage) bool {
	for _, mt := range pkg.Metadata.Metas {
		if mt.Property == "rendition:layout" && mt.Refines == "" {
			return strings.TrimSpace(mt.Value) == "pre-paginated"
		}
	}
	return false
}

// resolve finds the file a manifest href (relative to the OPF, URL-encoded) points to, or nil.
func (a *zipArchive) resolve(opfPath, href string) *zip.File {
	href, _, _ = strings.Cut(href, "#")
	if href == "" {
		return nil
	}
	if u, err := url.PathUnescape(href); err == nil {
		if f := a.files[path.Join(path.Dir(opfPath), u)]; f != nil {
			return f
		}
	}
	return a.files[path.Join(path.Dir(opfPath), href)]
}

// nextTag is z.Next for XHTML: <title/> or <script/> do not start raw text there.
func nextTag(z *html.Tokenizer) html.TokenType {
	tt := z.Next()
	if tt == html.SelfClosingTagToken {
		z.NextIsNotRawText()
	}
	return tt
}

// documentText returns the number of visible characters of an XHTML document (white space collapsed,
// CJK characters weighted) and whether it shows an image.
func documentText(z *html.Tokenizer) (chars int, image bool) {
	hidden := map[string]int{} // open head, script and style elements
	space := false
	for {
		switch tt := nextTag(z); tt {
		case html.ErrorToken:
			return chars, image
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch tag := string(name); tag {
			case "img", "image", "svg:image":
				image = true
			case "body":
				hidden["head"] = 0 // in case </head> is missing
			case "head", "script", "style":
				if tt == html.StartTagToken {
					hidden[tag]++
				}
			case "p", "div", "br", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
				space = chars > 0
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if tag := string(name); hidden[tag] > 0 {
				hidden[tag]--
			}
		case html.TextToken:
			if hidden["head"]+hidden["script"]+hidden["style"] > 0 {
				continue
			}
			for _, r := range string(z.Text()) { // entities are decoded
				switch {
				case unicode.IsSpace(r):
					space = chars > 0
					continue
				case r == '\u00ad' || r == '\u200b' || r == '\ufeff': // invisible
					continue
				}
				if space {
					chars++
					space = false
				}
				if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
					chars += cjkWeight
				} else {
					chars++
				}
			}
		}
	}
}

// navPages counts the links of the page list of an EPUB 3 navigation document.
func navPages(z *html.Tokenizer) int {
	n, depth := 0, 0 // depth of <nav> inside the page list, 0 outside
	for {
		switch tt := nextTag(z); tt {
		case html.ErrorToken:
			return n
		case html.StartTagToken:
			name, more := z.TagName()
			switch string(name) {
			case "nav":
				if depth > 0 {
					depth++
					continue
				}
				for more {
					var k, v []byte
					k, v, more = z.TagAttr()
					if (string(k) == "epub:type" && strings.Contains(" "+string(v)+" ", " page-list ")) ||
						(string(k) == "role" && string(v) == "doc-pagelist") {
						depth = 1
					}
				}
			case "a":
				if depth > 0 {
					n++
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); depth > 0 && string(name) == "nav" {
				if depth--; depth == 0 {
					return n
				}
			}
		}
	}
}

// ncxPages counts the entries of the <pageList> of an NCX file.
func ncxPages(z *html.Tokenizer) int {
	n, inside := 0, false
	for {
		switch tt := nextTag(z); tt {
		case html.ErrorToken:
			return n
		case html.StartTagToken, html.SelfClosingTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "pagelist":
				inside = true
			case "pagetarget":
				if inside {
					n++
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "pagelist" {
				return n
			}
		}
	}
}
