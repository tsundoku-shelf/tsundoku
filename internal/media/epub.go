package media

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
)

type epubContainer struct {
	Rootfiles []struct {
		FullPath  string `xml:"full-path,attr"`
		MediaType string `xml:"media-type,attr"`
	} `xml:"rootfiles>rootfile"`
}

// opfPackage covers OPF 2 and 3. Element names are matched without namespace,
// so dc:title and opf:meta both work.
type opfPackage struct {
	Metadata struct {
		Titles []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:",chardata"`
		} `xml:"title"`
		Creators []struct {
			ID     string `xml:"id,attr"`
			Role   string `xml:"role,attr"` // OPF 2: opf:role
			FileAs string `xml:"file-as,attr"`
			Value  string `xml:",chardata"`
		} `xml:"creator"`
		Description string   `xml:"description"`
		Publisher   string   `xml:"publisher"`
		Dates       []string `xml:"date"`
		Languages   []string `xml:"language"`
		Subjects    []string `xml:"subject"`
		Identifiers []struct {
			Scheme string `xml:"scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"identifier"`
		Metas []struct {
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Property string `xml:"property,attr"`
			Refines  string `xml:"refines,attr"`
			ID       string `xml:"id,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine []struct {
		IDRef  string `xml:"idref,attr"`
		Linear string `xml:"linear,attr"`
	} `xml:"spine>itemref"`
	Guide []struct {
		Type string `xml:"type,attr"`
		Href string `xml:"href,attr"`
	} `xml:"guide>reference"`
}

// ReadEPUB reads the OPF metadata, the cover image and the page count of an EPUB.
func ReadEPUB(p string) (*Meta, error) { return readEPUB(p, true) }

// readEPUB is ReadEPUB; without full only the page count is read.
func readEPUB(p string, full bool) (*Meta, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	a := newZipArchive(rc)

	files, err := a.ReadFiles([]string{"META-INF/container.xml"}, 1<<20)
	if err != nil {
		return nil, err
	}
	var c epubContainer
	if err := xml.Unmarshal(files["META-INF/container.xml"], &c); err != nil || len(c.Rootfiles) == 0 {
		return nil, fmt.Errorf("invalid EPUB: missing META-INF/container.xml")
	}
	opfPath := c.Rootfiles[0].FullPath
	files, err = a.ReadFiles([]string{opfPath}, 16<<20)
	if err != nil {
		return nil, err
	}
	data, ok := files[opfPath]
	if !ok {
		return nil, fmt.Errorf("invalid EPUB: %s not found", opfPath)
	}
	var pkg opfPackage
	if err := xml.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("invalid OPF: %w", err)
	}

	if !full {
		m := &Meta{}
		countEPUBPages(a, &pkg, opfPath, m)
		return m, nil
	}
	m := metaFromOPF(&pkg)
	countEPUBPages(a, &pkg, opfPath, m)
	if cover := opfCoverHref(&pkg); cover != "" {
		if u, err := url.PathUnescape(cover); err == nil {
			cover = u
		}
		name := path.Join(path.Dir(opfPath), cover)
		if files, err := a.ReadFiles([]string{name}, maxCoverBytes); err == nil {
			m.Cover = files[name]
		}
	}
	return m, nil
}

func metaFromOPF(pkg *opfPackage) *Meta {
	md := &pkg.Metadata
	m := &Meta{
		Summary:   strings.TrimSpace(stripTags(md.Description)),
		Publisher: strings.TrimSpace(md.Publisher),
	}

	// EPUB 3 attaches roles, title types and sort keys through <meta refines="#id">.
	refines := map[string]map[string]string{}
	for _, mt := range md.Metas {
		if mt.Refines != "" && mt.Property != "" {
			id := strings.TrimPrefix(mt.Refines, "#")
			if refines[id] == nil {
				refines[id] = map[string]string{}
			}
			refines[id][mt.Property] = strings.TrimSpace(mt.Value)
		}
	}

	for _, t := range md.Titles {
		if tt := refines[t.ID]["title-type"]; tt != "" && tt != "main" {
			continue
		}
		if v := strings.TrimSpace(t.Value); v != "" {
			m.Title = v
			break
		}
	}
	for _, c := range md.Creators {
		name := strings.TrimSpace(c.Value)
		if name == "" {
			continue
		}
		role := c.Role
		if r := refines[c.ID]["role"]; r != "" {
			role = r
		}
		m.Authors = append(m.Authors, Person{Name: name, Role: marcRole(role)})
	}
	if len(md.Languages) > 0 {
		m.Language = strings.TrimSpace(md.Languages[0])
	}
	if len(md.Dates) > 0 {
		m.ReleaseDate, m.Year = normalizeDate(md.Dates[0])
	}
	for _, s := range md.Subjects {
		if s = strings.TrimSpace(s); s != "" {
			m.Genres = append(m.Genres, s)
		}
	}
	for _, id := range md.Identifiers {
		v := strings.TrimSpace(id.Value)
		lv := strings.ToLower(v)
		if strings.EqualFold(id.Scheme, "isbn") || strings.HasPrefix(lv, "urn:isbn:") || strings.HasPrefix(lv, "isbn:") {
			m.ISBN = strings.TrimPrefix(strings.TrimPrefix(lv, "urn:isbn:"), "isbn:")
			break
		}
	}

	// Series: calibre's meta (OPF 2) or EPUB 3 belongs-to-collection.
	for _, mt := range md.Metas {
		switch {
		case mt.Name == "calibre:series":
			m.Series = strings.TrimSpace(mt.Content)
		case mt.Name == "calibre:series_index":
			if n, err := strconv.ParseFloat(strings.TrimSpace(mt.Content), 64); err == nil {
				m.Number = &n
			}
		case mt.Property == "belongs-to-collection" && m.Series == "":
			r := refines[mt.ID]
			if ct := r["collection-type"]; ct == "" || ct == "series" {
				m.Series = strings.TrimSpace(mt.Value)
				if n, err := strconv.ParseFloat(r["group-position"], 64); err == nil {
					m.Number = &n
				}
			}
		}
	}
	return m
}

// opfCoverHref finds the cover image: EPUB 3 cover-image property, the OPF 2 <meta name="cover">,
// a manifest item called "cover", or the guide's cover reference if it points to an image.
func opfCoverHref(pkg *opfPackage) string {
	isImage := func(mt string) bool { return strings.HasPrefix(mt, "image/") }
	for _, it := range pkg.Manifest {
		if strings.Contains(" "+it.Properties+" ", " cover-image ") {
			return it.Href
		}
	}
	for _, mt := range pkg.Metadata.Metas {
		if mt.Name == "cover" {
			for _, it := range pkg.Manifest {
				if it.ID == mt.Content && isImage(it.MediaType) {
					return it.Href
				}
			}
		}
	}
	for _, it := range pkg.Manifest {
		if isImage(it.MediaType) && strings.Contains(strings.ToLower(it.ID+" "+it.Href), "cover") {
			return it.Href
		}
	}
	for _, g := range pkg.Guide {
		if strings.EqualFold(g.Type, "cover") && IsImageName(g.Href) {
			return g.Href
		}
	}
	return ""
}

// marcRole maps MARC relator codes to Tsundoku roles.
func marcRole(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "aut", "cre":
		return "author"
	case "trl":
		return "translator"
	case "ill":
		return "illustrator"
	case "edt":
		return "editor"
	case "nrt":
		return "narrator"
	case "art":
		return "artist"
	default:
		return strings.ToLower(code)
	}
}

// normalizeDate turns "2003-06-01T00:00:00+00:00" or "2003" into ("2003-06-01", 2003).
func normalizeDate(s string) (string, int) {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, 'T'); i > 0 {
		s = s[:i]
	}
	if len(s) < 4 {
		return "", 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y <= 0 {
		return "", 0
	}
	if y == 101 || y == 1 { // calibre writes 0101-01-01 for "unknown"
		return "", 0
	}
	return s, y
}

// stripTags removes HTML markup from descriptions (calibre stores them as HTML).
func stripTags(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
			b.WriteByte(' ')
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// EPUBSpineCount returns the number of reading-order items (spine itemrefs that point to a manifest
// entry) of the EPUB at p. It is what a conversion checks to see that its output has content.
func EPUBSpineCount(p string) (int, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	a := newZipArchive(rc)
	files, err := a.ReadFiles([]string{"META-INF/container.xml"}, 1<<20)
	if err != nil {
		return 0, err
	}
	var c epubContainer
	if err := xml.Unmarshal(files["META-INF/container.xml"], &c); err != nil || len(c.Rootfiles) == 0 {
		return 0, fmt.Errorf("invalid EPUB: missing META-INF/container.xml")
	}
	opfPath := c.Rootfiles[0].FullPath
	files, err = a.ReadFiles([]string{opfPath}, 16<<20)
	if err != nil {
		return 0, err
	}
	data, ok := files[opfPath]
	if !ok {
		return 0, fmt.Errorf("invalid EPUB: %s not found", opfPath)
	}
	var pkg opfPackage
	if err := xml.Unmarshal(data, &pkg); err != nil {
		return 0, fmt.Errorf("invalid OPF: %w", err)
	}
	manifest := make(map[string]bool, len(pkg.Manifest))
	for _, it := range pkg.Manifest {
		manifest[it.ID] = true
	}
	n := 0
	for _, it := range pkg.Spine {
		if manifest[it.IDRef] {
			n++
		}
	}
	return n, nil
}
