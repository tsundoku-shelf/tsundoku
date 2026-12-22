package media

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// PrepareDuplicateCoverRemoval writes a copy of the file at p without the duplicate cover that want
// describes, keeping the candidate keep (an index into want.Pages). The file is read again first: if it
// no longer shows exactly want, ErrDupChanged is returned. Only CBZ and EPUB can be rewritten; others
// give a SkipError. Everything else in the archive is copied as it is. Like Prepare, the file at p is
// replaced only by Commit.
func PrepareDuplicateCoverRemoval(p string, f Format, want *DupCover, keep int) (*Prepared, error) {
	if want == nil || keep < 0 || keep >= len(want.Pages) {
		return nil, fmt.Errorf("no such cover to keep")
	}
	switch f {
	case EPUB:
		return prepareEPUBDup(p, want, keep)
	case CBZ:
		if sniffArchive(p, CBZ) != CBZ {
			return nil, &SkipError{Reason: "the file is not a ZIP archive, so it cannot be rewritten"}
		}
		return prepareComicDup(p, want, keep)
	}
	return nil, &SkipError{Reason: "files of this format are not modified"}
}

func prepareComicDup(p string, want *DupCover, keep int) (*Prepared, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable ZIP archive: " + err.Error()}
	}
	defer rc.Close()
	a := newZipArchive(rc)
	got, err := detectComicArchive(a)
	if err != nil {
		return nil, err
	}
	if !got.Same(want) {
		return nil, ErrDupChanged
	}
	pages := PageNames(a)
	index := map[string]int{}
	for i, n := range pages {
		index[n] = i
	}
	skip := map[string]bool{}
	var removed []int
	for i, pg := range want.Pages {
		if i == keep {
			continue
		}
		idx, ok := index[pg.Name]
		if !ok {
			return nil, ErrDupChanged
		}
		skip[pg.Name] = true
		removed = append(removed, idx)
	}
	return rewriteComicWithout(p, rc, a, len(pages), skip, removed)
}

// PrepareComicPageRemoval writes a copy of the CBZ at p without page 2, which a person has seen to be a
// second cover. page is the 1-based page to remove (only 2), pages the page count that person saw: if the
// file has another one, ErrDupChanged is returned. A file needs at least three pages.
func PrepareComicPageRemoval(p string, page, pages int) (*Prepared, error) {
	if page != 2 {
		return nil, &SkipError{Reason: "only page 2 can be removed"}
	}
	if sniffArchive(p, CBZ) != CBZ {
		return nil, &SkipError{Reason: "the file is not a ZIP archive, so it cannot be rewritten"}
	}
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable ZIP archive: " + err.Error()}
	}
	defer rc.Close()
	a := newZipArchive(rc)
	names := PageNames(a)
	if len(names) != pages {
		return nil, ErrDupChanged
	}
	if len(names) < 3 {
		return nil, &SkipError{Reason: "a file needs at least three pages for one to be removed"}
	}
	return rewriteComicWithout(p, rc, a, len(names), map[string]bool{names[page-1]: true}, []int{page - 1})
}

// rewriteComicWithout leaves out the entries in skip, the pages at the 0-based indices removed of total.
func rewriteComicWithout(p string, rc *zip.ReadCloser, a *zipArchive, total int, skip map[string]bool, removed []int) (*Prepared, error) {
	replace := map[string]zipEntry{}
	for _, n := range a.Names() {
		if !strings.EqualFold(path.Base(n), "ComicInfo.xml") {
			continue
		}
		files, err := a.ReadFiles([]string{n}, 4<<20)
		if err != nil || files[n] == nil {
			return nil, &SkipError{Reason: "ComicInfo.xml is unreadable"}
		}
		out, changed, err := editComicInfoPages(files[n], removed, total)
		if err != nil {
			return nil, &SkipError{Reason: "ComicInfo.xml cannot be edited: " + err.Error()}
		}
		if changed {
			replace[n] = zipEntry{Name: n, Data: out}
		}
		break
	}
	pr, err := rewriteZipSkip(p, rc, replace, nil, skip)
	if err != nil {
		return nil, err
	}
	for _, i := range removed {
		pr.Removed = append(pr.Removed, i+1)
	}
	slices.Sort(pr.Removed)
	pr.Total = total
	return pr, nil
}

// editComicInfoPages updates a ComicInfo.xml for pages that were removed (0-based indices into the
// reading order of total pages): their <Page Image="n"> entries go, the other indices move up, and
// PageCount follows. Everything else stays byte for byte.
func editComicInfoPages(data []byte, removed []int, total int) ([]byte, bool, error) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	hasBOM := bytes.HasPrefix(data, bom)
	data = bytes.TrimPrefix(data, bom)
	root, err := parseXML(data)
	if err != nil {
		return nil, false, err
	}
	if root.local != "ComicInfo" || root.selfClose {
		return nil, false, fmt.Errorf("root element is %q", root.local)
	}
	gone := map[int]bool{}
	for _, r := range removed {
		gone[r] = true
	}
	ed := newEditor(data, root)
	if pc := root.child("PageCount"); pc != nil && !pc.selfClose {
		if n, err := strconv.Atoi(strings.TrimSpace(pc.text)); err == nil && n > 0 {
			ed.setText(pc, strconv.Itoa(max(n-len(gone), 0)))
		}
	}
	if pages := root.child("Pages"); pages != nil {
		for _, pg := range pages.childrenNamed("Page") {
			v := pg.attr("Image")
			idx, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				continue
			}
			if gone[idx] {
				ed.remove(pg)
				continue
			}
			shift := 0
			for r := range gone {
				if r < idx {
					shift++
				}
			}
			if shift > 0 {
				ed.setAttr(pg, "", "Image", strconv.Itoa(idx-shift))
			}
		}
	}
	if !ed.changed() {
		return nil, false, nil
	}
	out, err := ed.result()
	if err != nil {
		return nil, false, err
	}
	if hasBOM {
		out = append(append([]byte(nil), bom...), out...)
	}
	return out, true, nil
}
