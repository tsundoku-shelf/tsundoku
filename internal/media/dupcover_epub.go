package media

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
)

// epubBook is an opened EPUB with its parsed package document.
type epubBook struct {
	rc      *zip.ReadCloser
	a       *zipArchive
	opfPath string
	opfDir  string
	opf     []byte
	pkg     opfPackage
}

func openEPUBBook(p string) (*epubBook, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	b := &epubBook{rc: rc, a: newZipArchive(rc)}
	fail := func(err error) (*epubBook, error) { rc.Close(); return nil, err }
	files, err := b.a.ReadFiles([]string{"META-INF/container.xml"}, 1<<20)
	if err != nil {
		return fail(err)
	}
	var c epubContainer
	if err := xml.Unmarshal(files["META-INF/container.xml"], &c); err != nil || len(c.Rootfiles) == 0 {
		return fail(fmt.Errorf("invalid EPUB: missing META-INF/container.xml"))
	}
	b.opfPath = c.Rootfiles[0].FullPath
	b.opfDir = path.Dir(b.opfPath)
	files, err = b.a.ReadFiles([]string{b.opfPath}, 16<<20)
	if err != nil {
		return fail(err)
	}
	b.opf = files[b.opfPath]
	if b.opf == nil {
		return fail(fmt.Errorf("invalid EPUB: %s not found", b.opfPath))
	}
	if err := xml.Unmarshal(b.opf, &b.pkg); err != nil {
		return fail(fmt.Errorf("invalid OPF: %w", err))
	}
	return b, nil
}

func (b *epubBook) close() { b.rc.Close() }

// archivePath turns a manifest href into the name of the entry.
func (b *epubBook) archivePath(href string) string {
	if u, err := url.PathUnescape(href); err == nil {
		href = u
	}
	if i := strings.IndexAny(href, "#?"); i >= 0 {
		href = href[:i]
	}
	return path.Join(b.opfDir, href)
}

type spineDoc struct{ ID, Path string }

// linearDocs lists the first n linear spine documents that are markup.
func (b *epubBook) linearDocs(n int) []spineDoc {
	var out []spineDoc
	for _, ref := range b.pkg.Spine {
		if len(out) >= n {
			break
		}
		if strings.EqualFold(strings.TrimSpace(ref.Linear), "no") {
			continue
		}
		for _, it := range b.pkg.Manifest {
			if it.ID != ref.IDRef {
				continue
			}
			switch strings.ToLower(it.MediaType) {
			case "application/xhtml+xml", "text/html", "image/svg+xml":
				out = append(out, spineDoc{ID: it.ID, Path: b.archivePath(it.Href)})
			}
			break
		}
	}
	return out
}

// coverPath is the archive path of the manifest cover image ("" if there is none).
func (b *epubBook) coverPath() string {
	if h := opfCoverHref(&b.pkg); h != "" {
		return b.archivePath(h)
	}
	return ""
}

// picturePage tells which single image a document shows if it is a picture page: exactly one image
// and at most dupPageText characters of other text.
func picturePage(doc []byte, docName string) (image string, ok bool) {
	seen := map[string]bool{}
	var refs []string
	for _, tag := range imgTagRe.FindAll(doc, -1) {
		for _, sm := range refAttrRe.FindAllSubmatch(tag, -1) {
			if r := resolveRef(docName, string(sm[3][1:len(sm[3])-1])); r != "" && !seen[r] {
				seen[r] = true
				refs = append(refs, r)
			}
		}
	}
	if len(refs) != 1 {
		return "", false
	}
	text := tagRe.ReplaceAll(hiddenRe.ReplaceAll(doc, nil), nil)
	if len([]rune(strings.Join(strings.Fields(string(text)), ""))) > dupPageText {
		return "", false
	}
	return refs[0], true
}

type epubDupPage struct {
	Doc, ID, Image string
	Data           []byte // the picture
}

// DetectEPUBDup is the pure core: pages are the first three linear spine documents (Image "" if a
// page is not a picture page or its picture is missing), cover is the manifest cover image.
//
//   - same: two picture pages show the same picture (same file, same bytes or SameImage).
//   - different: the first two pages are both picture pages with different pictures and one of them
//     is called cover (file, document or id) and neither is a plain title page.
//   - repoint (different): the first page is a picture page whose picture is not the manifest cover
//     while the manifest cover is a separate image of a similar shape, one of the two called cover; an
//     older cover page left behind next to a newer cover. Nothing is removed. Neither picture may be a
//     plain title page (looksLikeTitlePage); "different" findings never offer one as a second cover.
func detectEPUBDup(pages []epubDupPage, cover string, coverData []byte) *DupCover {
	var pic []int
	for i, p := range pages {
		if p.Image != "" && len(p.Data) > 0 {
			pic = append(pic, i)
		}
	}
	keepFor := func(d *DupCover) *DupCover {
		for i, p := range d.Pages {
			if cover != "" && p.Name == cover {
				d.Keep = i
				break
			}
		}
		return d
	}
	mk := func(i int) DupPage { return DupPage{Page: i + 1, Name: pages[i].Image, Doc: pages[i].Doc} }
	for x, i := range pic {
		group := []DupPage{mk(i)}
		for _, j := range pic[x+1:] {
			if pages[i].Image == pages[j].Image || SameImage(pages[i].Data, pages[j].Data) {
				group = append(group, mk(j))
			}
		}
		if len(group) > 1 {
			return keepFor(&DupCover{Level: DupSame, Action: DupRemove, Pages: group})
		}
	}
	if len(pic) >= 2 && pic[0] == 0 && pic[1] == 1 {
		named := func(p epubDupPage) bool {
			return coverNamed(p.Image) || coverNamed(p.Doc) || coverNamed(p.ID)
		}
		w1, h1, ok1 := imageSize(pages[0].Data)
		w2, h2, ok2 := imageSize(pages[1].Data)
		if (named(pages[0]) || named(pages[1])) && ok1 && ok2 && aspectClose(w1, h1, w2, h2, dupAspectLoose) &&
			!looksLikeTitlePage(pages[0].Data) && !looksLikeTitlePage(pages[1].Data) {
			return keepFor(&DupCover{Level: DupDifferent, Action: DupRemove, Pages: []DupPage{mk(0), mk(1)}})
		}
	}
	if len(pic) > 0 && pic[0] == 0 && cover != "" && len(coverData) > 0 {
		for _, i := range pic {
			if pages[i].Image == cover {
				return nil // a leading page already shows the cover
			}
		}
		w1, h1, ok1 := imageSize(pages[0].Data)
		w2, h2, ok2 := imageSize(coverData)
		if ok1 && ok2 && aspectClose(w1, h1, w2, h2, 0.25) && !SameImage(pages[0].Data, coverData) &&
			!looksLikeTitlePage(pages[0].Data) && !looksLikeTitlePage(coverData) &&
			(coverNamed(pages[0].Image) || coverNamed(cover)) {
			return &DupCover{Level: DupDifferent, Action: DupRepoint, Keep: 1,
				Pages: []DupPage{mk(0), {Page: 0, Name: cover}}}
		}
	}
	return nil
}

func detectEPUBFile(p string) (*DupCover, error) {
	b, err := openEPUBBook(p)
	if err != nil {
		return nil, err
	}
	defer b.close()
	return b.detectDup()
}

func (b *epubBook) detectDup() (*DupCover, error) {
	docs := b.linearDocs(dupPages)
	if len(docs) == 0 {
		return nil, nil
	}
	names := make([]string, len(docs))
	for i, d := range docs {
		names[i] = d.Path
	}
	files, err := b.a.ReadFiles(names, pageMaxBytes)
	if err != nil {
		return nil, err
	}
	pages := make([]epubDupPage, len(docs))
	for i, d := range docs {
		pages[i] = epubDupPage{Doc: d.Path, ID: d.ID}
		doc, ok := files[d.Path]
		if !ok {
			continue
		}
		if strings.HasSuffix(strings.ToLower(d.Path), ".svg") && len(imgTagRe.FindAll(doc, -1)) == 0 {
			continue
		}
		img, ok := picturePage(doc, d.Path)
		if !ok {
			continue
		}
		data, err := b.a.ReadFiles([]string{img}, dupMaxBytes)
		if err != nil || data[img] == nil {
			continue
		}
		pages[i].Image, pages[i].Data = img, data[img]
	}
	cover := b.coverPath()
	var coverData []byte
	if cover != "" {
		if f, err := b.a.ReadFiles([]string{cover}, dupMaxBytes); err == nil {
			coverData = f[cover]
		}
	}
	return detectEPUBDup(pages, cover, coverData), nil
}

// prepareEPUBDup applies a finding to an EPUB.
func prepareEPUBDup(p string, want *DupCover, keep int) (*Prepared, error) {
	b, err := openEPUBBook(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable EPUB: " + err.Error()}
	}
	defer b.close()
	if why := epubProtected(b.a); why != "" {
		return nil, &SkipError{Reason: why}
	}
	got, err := b.detectDup()
	if err != nil {
		return nil, err
	}
	if !got.Same(want) {
		return nil, ErrDupChanged
	}
	if want.Action == DupRepoint {
		return b.repoint(p, want, keep)
	}
	return b.removePages(p, want, keep)
}

func (b *epubBook) repoint(p string, d *DupCover, keep int) (*Prepared, error) {
	if keep != 1 || len(d.Pages) != 2 {
		return nil, fmt.Errorf("the cover page can only be pointed at the current cover")
	}
	doc := d.Pages[0].Doc
	files, err := b.a.ReadFiles([]string{doc}, pageMaxBytes)
	if err != nil || files[doc] == nil {
		return nil, fmt.Errorf("cannot read %s", doc)
	}
	out, ok := redirectRefs(files[doc], doc, d.Pages[0].Name, d.Pages[1].Name)
	if !ok {
		return nil, fmt.Errorf("%s does not show %s", doc, d.Pages[0].Name)
	}
	return rewriteZip(p, b.rc, map[string]zipEntry{doc: {Name: doc, Data: out}}, nil)
}

// removePages drops the candidates but the kept one: spine entries, manifest items, documents and the
// pictures nothing else uses; links to a removed document are repointed to the kept one.
func (b *epubBook) removePages(p string, d *DupCover, keep int) (*Prepared, error) {
	if keep < 0 || keep >= len(d.Pages) {
		return nil, fmt.Errorf("keep must be 0 to %d", len(d.Pages)-1)
	}
	kept := d.Pages[keep]
	removedDoc := map[string]bool{}
	var images []string
	for i, pg := range d.Pages {
		if i == keep || pg.Doc == kept.Doc {
			continue
		}
		removedDoc[pg.Doc] = true
		if pg.Name != kept.Name {
			images = append(images, pg.Name)
		}
	}
	if len(removedDoc) == 0 {
		return nil, fmt.Errorf("nothing to remove")
	}
	root, err := parseXML(b.opf)
	if err != nil {
		return nil, &SkipError{Reason: "OPF cannot be edited: " + err.Error()}
	}
	manifest, spine := root.child("manifest"), root.child("spine")
	if manifest == nil || spine == nil {
		return nil, &SkipError{Reason: "OPF has no manifest or spine"}
	}
	ed := newEditor(b.opf, manifest)
	items := map[string]*xnode{} // archive path -> manifest item
	for _, it := range manifest.childrenNamed("item") {
		items[b.archivePath(it.attr("href"))] = it
	}
	removedID := map[string]bool{}
	skip := map[string]bool{}
	for doc := range removedDoc {
		it := items[doc]
		if it == nil {
			return nil, fmt.Errorf("%s is not in the manifest", doc)
		}
		removedID[it.attr("id")] = true
		ed.remove(it)
		skip[doc] = true
	}
	remaining := 0
	var ordinals []int
	for i, ref := range spine.children {
		if ref.local != "itemref" {
			continue
		}
		if removedID[ref.attr("idref")] {
			ed.remove(ref)
			ordinals = append(ordinals, i+1)
		} else {
			remaining++
		}
	}
	if remaining == 0 {
		return nil, fmt.Errorf("the reading order would be empty")
	}

	// Read every other document once: links to repoint, pictures still in use.
	cover := b.coverPath()
	used := map[string]bool{}
	cssText := ""
	complete := true
	replace := map[string]zipEntry{}
	for pth, it := range items {
		if skip[pth] {
			continue
		}
		mt := strings.ToLower(it.attr("media-type"))
		markup := mt == "application/xhtml+xml" || mt == "text/html" || mt == "image/svg+xml" || mt == "application/x-dtbncx+xml"
		if !markup && mt != "text/css" {
			continue
		}
		f, ok := b.a.files[pth]
		if !ok {
			continue
		}
		if f.UncompressedSize64 > 8<<20 {
			complete = false
			continue
		}
		files, err := b.a.ReadFiles([]string{pth}, 8<<20)
		if err != nil || files[pth] == nil {
			complete = false
			continue
		}
		data := files[pth]
		if mt == "text/css" {
			cssText += "\n" + string(data)
			continue
		}
		for _, sm := range refAttrRe.FindAllSubmatch(data, -1) {
			if r := resolveRef(pth, string(sm[3][1:len(sm[3])-1])); r != "" {
				used[r] = true
			}
		}
		changed := false
		for doc := range removedDoc {
			var ok bool
			if data, ok = redirectRefs(data, pth, doc, kept.Doc); ok {
				changed = true
			}
		}
		if changed {
			replace[pth] = zipEntry{Name: pth, Data: data}
		}
	}
	if guide := root.child("guide"); guide != nil {
		for _, ref := range guide.childrenNamed("reference") {
			for doc := range removedDoc {
				if resolveRef(b.opfPath, ref.attr("href")) == doc {
					ed.setAttr(ref, "", "href", relRef(b.opfPath, kept.Doc))
				}
			}
		}
	}
	for _, img := range images {
		it := items[img]
		if it == nil || img == cover || !complete || used[img] || strings.Contains(cssText, path.Base(img)) ||
			strings.Contains(" "+it.attr("properties")+" ", " cover-image ") {
			continue
		}
		ed.remove(it)
		skip[img] = true
	}
	opf, err := ed.result()
	if err != nil {
		return nil, &SkipError{Reason: "OPF cannot be edited: " + err.Error()}
	}
	replace[b.opfPath] = zipEntry{Name: b.opfPath, Data: opf}
	pr, err := rewriteZipSkip(p, b.rc, replace, nil, skip)
	if err != nil {
		return nil, err
	}
	pr.Removed, pr.Total = ordinals, len(spine.children)
	return pr, nil
}

// PrepareEPUBPageRemoval writes a copy of the EPUB at p without the spine document doc (an archive path,
// possibly percent-encoded), which a person has seen to be a second cover. It must be a picture page among
// the first three linear documents and not the first of the spine. Links to it go to the document before.
// ErrDupChanged if the spine has no such document.
func PrepareEPUBPageRemoval(p, doc string) (*Prepared, error) {
	b, err := openEPUBBook(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable EPUB: " + err.Error()}
	}
	defer b.close()
	if why := epubProtected(b.a); why != "" {
		return nil, &SkipError{Reason: why}
	}
	docs := b.linearDocs(len(b.pkg.Spine))
	find := func(name string) int {
		return slices.IndexFunc(docs, func(d spineDoc) bool { return d.Path == name })
	}
	i := find(doc)
	if i < 0 {
		if u, err := url.PathUnescape(doc); err == nil {
			i = find(u)
		}
	}
	switch {
	case i < 0:
		return nil, ErrDupChanged
	case i >= dupPages:
		return nil, &SkipError{Reason: "only one of the first three pages can be removed"}
	case docs[i].ID == b.pkg.Spine[0].IDRef:
		return nil, &SkipError{Reason: "the first page of a book cannot be removed"}
	}
	target := docs[i]
	files, err := b.a.ReadFiles([]string{target.Path}, pageMaxBytes)
	if err != nil {
		return nil, err
	}
	image, ok := picturePage(files[target.Path], target.Path)
	if !ok {
		return nil, &SkipError{Reason: "the page is not a single picture; pages with text are never removed"}
	}
	var kept string
	if i > 0 {
		kept = docs[i-1].Path
	} else {
		for _, it := range b.pkg.Manifest {
			if it.ID == b.pkg.Spine[0].IDRef {
				kept = b.archivePath(it.Href)
				break
			}
		}
	}
	if kept == "" || kept == target.Path {
		return nil, &SkipError{Reason: "there is no page before this one"}
	}
	return b.removePages(p, &DupCover{Action: DupRemove, Pages: []DupPage{{Doc: kept}, {Name: image, Doc: target.Path}}}, 0)
}
