package media

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/url"
	"path"
	"regexp"
	"strings"
)

const (
	coverJPEGQuality = 92
	// How far into the spine a cover page is looked for.
	coverPageDocs  = 5 // references to a replaced cover image are redirected in this many documents
	repairPageDocs = 2 // a cover page of an earlier write is looked for in this many documents
	pageMaxBytes   = 2 << 20
	// A picture page has at most this many characters of text outside head, style and script.
	picturePageText = 20
)

// imageKind names the image types Go can encode: "png", "jpeg" and "gif", from a media type or, if
// that is empty, a file name. Everything else (WebP, SVG, ...) gives "".
func imageKind(mediaType, name string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image/png":
		return "png"
	case "image/jpeg", "image/jpg":
		return "jpeg"
	case "image/gif":
		return "gif"
	case "":
		switch strings.ToLower(path.Ext(name)) {
		case ".png":
			return "png"
		case ".jpg", ".jpeg":
			return "jpeg"
		case ".gif":
			return "gif"
		}
	}
	return ""
}

// reencodeCover converts a cover into the given kind. JPEG output is flattened onto white, as JPEG
// has no transparency. It reports false if the data cannot be decoded or the kind not encoded.
func reencodeCover(data []byte, kind string) ([]byte, bool) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	var buf bytes.Buffer
	switch kind {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		flat := image.NewRGBA(img.Bounds())
		draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
		err = jpeg.Encode(&buf, flat, &jpeg.Options{Quality: coverJPEGQuality})
	case "gif":
		err = gif.Encode(&buf, img, nil)
	default:
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

var (
	imgTagRe  = regexp.MustCompile(`(?is)<(?:img|image)\b[^>]*>`)
	refAttrRe = regexp.MustCompile(`(?i)(\b(?:xlink:href|href|src))(\s*=\s*)("[^"]*"|'[^']*')`)
	hiddenRe  = regexp.MustCompile(`(?is)<(head|style|script|title)\b.*?</(?:head|style|script|title)\s*>`)
	tagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
)

// resolveRef turns an attribute value of the document docName into an archive path ("" for
// absolute URLs, data URIs and fragments).
func resolveRef(docName, v string) string {
	if i := strings.IndexAny(v, "#?"); i >= 0 {
		v = v[:i]
	}
	v = strings.TrimSpace(v)
	if v == "" || strings.Contains(v, ":") || strings.HasPrefix(v, "//") {
		return ""
	}
	if u, err := url.PathUnescape(v); err == nil {
		v = u
	}
	if strings.HasPrefix(v, "/") {
		return path.Clean(strings.TrimPrefix(v, "/"))
	}
	return path.Join(path.Dir(docName), v)
}

// relRef is the reference from the document docName to the archive path target.
func relRef(docName, target string) string {
	from := strings.Split(path.Dir(docName), "/")
	if path.Dir(docName) == "." {
		from = nil
	}
	to := strings.Split(target, "/")
	i := 0
	for i < len(from) && i < len(to)-1 && from[i] == to[i] {
		i++
	}
	var parts []string
	for j := i; j < len(from); j++ {
		parts = append(parts, "..")
	}
	for _, s := range to[i:] {
		parts = append(parts, (&url.URL{Path: s}).EscapedPath())
	}
	return strings.Join(parts, "/")
}

// redirectRefs replaces every src, href and xlink:href of the document that points to oldName by a
// reference to newName. It reports whether anything changed.
func redirectRefs(doc []byte, docName, oldName, newName string) ([]byte, bool) {
	changed := false
	out := refAttrRe.ReplaceAllFunc(doc, func(m []byte) []byte {
		sm := refAttrRe.FindSubmatch(m)
		val := string(sm[3][1 : len(sm[3])-1])
		if resolveRef(docName, val) != oldName {
			return m
		}
		changed = true
		q := sm[3][:1]
		return append(append(append(append(append([]byte{}, sm[1]...), sm[2]...), q...), relRef(docName, newName)...), q...)
	})
	return out, changed
}

// pictureRefs returns the image paths a document shows, and whether it is a picture page: at least
// one image and next to no text.
func pictureRefs(doc []byte, docName string) (refs []string, picture bool) {
	seen := map[string]bool{}
	for _, tag := range imgTagRe.FindAll(doc, -1) {
		for _, sm := range refAttrRe.FindAllSubmatch(tag, -1) {
			if r := resolveRef(docName, string(sm[3][1:len(sm[3])-1])); r != "" && !seen[r] {
				seen[r] = true
				refs = append(refs, r)
			}
		}
	}
	if len(refs) == 0 {
		return nil, false
	}
	text := tagRe.ReplaceAll(hiddenRe.ReplaceAll(doc, nil), nil)
	return refs, len([]rune(strings.Join(strings.Fields(string(text)), " "))) <= picturePageText
}

// spineDocs lists the archive paths of the first n linear spine documents that are markup.
func spineDocs(pkg *opfPackage, opfDir string, n int) []string {
	var out []string
	for _, ref := range pkg.Spine {
		if len(out) >= n {
			break
		}
		if strings.EqualFold(strings.TrimSpace(ref.Linear), "no") {
			continue
		}
		for _, it := range pkg.Manifest {
			if it.ID != ref.IDRef {
				continue
			}
			switch strings.ToLower(it.MediaType) {
			case "application/xhtml+xml", "text/html", "image/svg+xml":
				href := it.Href
				if u, err := url.PathUnescape(href); err == nil {
					href = u
				}
				out = append(out, path.Join(opfDir, href))
			}
			break
		}
	}
	return out
}

// redirectCoverRefs makes the first spine documents that show the image oldName show newName
// instead, so a cover page agrees with the cover in the manifest. The old image stays in the
// archive: other pages may still use it, and a manifest entry without its file would be invalid.
func (o *opfEdit) redirectCoverRefs(pkg *opfPackage, opfDir string, a *zipArchive, oldName, newName string) {
	for _, doc := range spineDocs(pkg, opfDir, coverPageDocs) {
		files, err := a.ReadFiles([]string{doc}, pageMaxBytes)
		if err != nil || files[doc] == nil {
			continue
		}
		if out, ok := redirectRefs(files[doc], doc, oldName, newName); ok {
			o.extra = append(o.extra, zipEntry{Name: doc, Data: out})
		}
	}
}

// repairCoverPage fixes a file in which an earlier write added its own cover entry (cover) but left
// the book's cover page on another picture: the first picture page among the first linear spine
// documents is pointed to the cover. A page with several images, or one that already shows the
// cover, is left alone.
func (o *opfEdit) repairCoverPage(pkg *opfPackage, opfDir string, a *zipArchive, cover string) {
	for _, doc := range spineDocs(pkg, opfDir, repairPageDocs) {
		files, err := a.ReadFiles([]string{doc}, pageMaxBytes)
		if err != nil || files[doc] == nil {
			continue
		}
		refs, picture := pictureRefs(files[doc], doc)
		if !picture {
			continue
		}
		if len(refs) == 1 && refs[0] != cover {
			if _, ok := a.files[refs[0]]; ok {
				if out, ok := redirectRefs(files[doc], doc, refs[0], cover); ok {
					o.extra = append(o.extra, zipEntry{Name: doc, Data: out})
				}
			}
		}
		return // only the first picture page
	}
}
