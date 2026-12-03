package media

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// comicInfoOrder is the order of the elements in the ComicInfo schema (v2.1). New elements are
// inserted where the schema wants them.
var comicInfoOrder = []string{
	"Title", "Series", "Number", "Count", "Volume", "AlternateSeries", "AlternateNumber", "AlternateCount",
	"Summary", "Notes", "Year", "Month", "Day", "Writer", "Penciller", "Inker", "Colorist", "Letterer",
	"CoverArtist", "Editor", "Translator", "Publisher", "Imprint", "Genre", "Tags", "Web", "PageCount",
	"LanguageISO", "Format", "BlackAndWhite", "Manga", "Characters", "Teams", "Locations", "ScanInformation",
	"StoryArc", "StoryArcNumber", "SeriesGroup", "AgeRating", "Pages", "CommunityRating",
	"MainCharacterOrTeam", "Review", "GTIN",
}

func comicIndex(name string) int {
	for i, n := range comicInfoOrder {
		if n == name {
			return i
		}
	}
	return -1
}

// comicBucket maps a Tsundoku role to the ComicInfo element that lists it.
func comicBucket(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "author", "writer":
		return "Writer"
	case "penciller", "artist", "illustrator":
		return "Penciller"
	case "inker":
		return "Inker"
	case "colorist":
		return "Colorist"
	case "letterer":
		return "Letterer"
	case "cover", "coverartist", "cover_artist":
		return "CoverArtist"
	case "editor":
		return "Editor"
	case "translator":
		return "Translator"
	}
	return ""
}

func prepareCBZ(p string, e *Embed) (*Prepared, error) {
	if sniffArchive(p, CBZ) != CBZ {
		return nil, &SkipError{Reason: "the file is not a ZIP archive, so it cannot be rewritten"}
	}
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable ZIP archive: " + err.Error()}
	}
	defer rc.Close()
	a := newZipArchive(rc)
	var infoName string
	for _, n := range a.Names() {
		if strings.EqualFold(path.Base(n), "ComicInfo.xml") {
			infoName = n
			break
		}
	}
	var data []byte
	if infoName != "" {
		files, err := a.ReadFiles([]string{infoName}, 4<<20)
		if err != nil {
			return nil, err
		}
		var ok bool
		if data, ok = files[infoName]; !ok {
			return nil, &SkipError{Reason: "ComicInfo.xml is too large"}
		}
	}
	out, changed, err := editComicInfo(data, e)
	if err != nil {
		return nil, &SkipError{Reason: "ComicInfo.xml cannot be edited: " + err.Error()}
	}
	if !changed {
		return nil, nil
	}
	if infoName == "" {
		return rewriteZip(p, rc, nil, []zipEntry{{Name: "ComicInfo.xml", Data: out}})
	}
	return rewriteZip(p, rc, map[string]zipEntry{infoName: {Name: infoName, Data: out}}, nil)
}

type comicEdit struct {
	e    *Embed
	root *xnode
	ed   *editor
	add  map[string]string // new elements by name
	del  []*xnode
}

func (c *comicEdit) node(name string) *xnode {
	for _, n := range c.root.children {
		if n.local == name {
			return n
		}
	}
	for _, n := range c.root.children {
		if strings.EqualFold(n.local, name) {
			return n
		}
	}
	return nil
}

func (c *comicEdit) text(name string) string {
	if n := c.node(name); n != nil {
		return strings.TrimSpace(n.text)
	}
	return ""
}

// set makes the element say want unless ok(current) already accepts the current text.
func (c *comicEdit) set(name, want string, ok func(cur string) bool) {
	if want == "" {
		return
	}
	n := c.node(name)
	switch {
	case n == nil:
		c.add[name] = want
	case !ok(strings.TrimSpace(n.text)):
		c.ed.setText(n, want)
	}
}

func (c *comicEdit) setEq(name, want string) {
	c.set(name, want, func(cur string) bool { return cur == want })
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func editComicInfo(data []byte, e *Embed) ([]byte, bool, error) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	hasBOM := bytes.HasPrefix(data, bom)
	data = bytes.TrimPrefix(data, bom)
	if len(bytes.TrimSpace(data)) == 0 {
		return newComicInfo(e)
	}
	root, err := parseXML(data)
	if err != nil {
		return nil, false, err
	}
	if root.local != "ComicInfo" || root.selfClose {
		return nil, false, fmt.Errorf("root element is %q", root.local)
	}
	c := &comicEdit{e: e, root: root, ed: newEditor(data, root), add: map[string]string{}}
	if len(root.children) == 0 {
		c.ed.nl, c.ed.indent = "\n", "  "
	}
	c.fields()

	if len(c.add) > 0 {
		c.insertNew()
	}
	if !c.ed.changed() {
		return nil, false, nil
	}
	out, err := c.ed.result()
	if err != nil {
		return nil, false, err
	}
	if hasBOM {
		out = append(append([]byte(nil), bom...), out...)
	}
	return out, true, nil
}

// insertNew puts the new elements in schema order: behind the last existing element that the schema
// places before them.
func (c *comicEdit) insertNew() {
	names := make([]string, 0, len(c.add))
	for n := range c.add {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return comicIndex(names[i]) < comicIndex(names[j]) })
	for _, name := range names {
		idx := comicIndex(name)
		var anchor *xnode
		for _, n := range c.root.children {
			if i := comicIndex(n.local); i >= 0 && i < idx && !c.ed.removed[n] {
				anchor = n
			}
		}
		el := elem(name, nil, strp(c.add[name]))
		if anchor != nil {
			c.ed.insertAfter(anchor, el)
		} else {
			c.ed.insertBeforeFirst(c.root, el)
		}
	}
}

func (c *comicEdit) fields() {
	e := c.e
	c.setEq("Title", strings.TrimSpace(e.Title))
	c.setEq("Series", strings.TrimSpace(e.Series))
	if e.Series != "" || e.Number != nil {
		if e.Number != nil {
			c.set("Number", formatNumber(*e.Number), func(cur string) bool {
				n, ok := parseNumber(cur)
				return ok && sameNumber(n, *e.Number)
			})
		}
	}
	if e.Count > 0 {
		c.set("Count", strconv.Itoa(e.Count), func(cur string) bool { return atoi(cur) == e.Count })
	}
	if e.MangaVolume && e.Number != nil && *e.Number == float64(int(*e.Number)) {
		c.set("Volume", formatNumber(*e.Number), func(cur string) bool {
			n, ok := parseNumber(cur)
			return (ok && n >= 1000) || (ok && sameNumber(n, *e.Number))
		})
	}
	c.setEq("Summary", strings.TrimSpace(e.Summary))
	c.date()
	c.people()
	c.setEq("Publisher", strings.TrimSpace(e.Publisher))
	c.list("Genre", e.Genres)
	c.list("Tags", e.Tags)
	if e.Web != "" && c.text("Web") == "" {
		c.set("Web", e.Web, func(string) bool { return false })
	}
	if e.PageCount > 0 && c.text("PageCount") == "" {
		c.set("PageCount", strconv.Itoa(e.PageCount), func(string) bool { return false })
	}
	c.set("LanguageISO", strings.TrimSpace(e.Language), func(cur string) bool { return strings.EqualFold(cur, e.Language) })
	switch e.ReadingDirection {
	case "rtl":
		c.set("Manga", "YesAndRightToLeft", func(cur string) bool { return strings.EqualFold(cur, "YesAndRightToLeft") })
	case "ltr":
		if strings.EqualFold(c.text("Manga"), "YesAndRightToLeft") {
			c.ed.setText(c.node("Manga"), "Yes")
		}
	}
	c.setEq("AgeRating", strings.TrimSpace(e.AgeRating))
	if digitsOnly(e.ISBN) != "" {
		c.set("GTIN", e.ISBN, func(cur string) bool { return digitsOnly(cur) == digitsOnly(e.ISBN) })
	}
}

func (c *comicEdit) date() {
	e := c.e
	y, m, d := 0, 0, 0
	if len(e.ReleaseDate) >= 4 {
		parts := strings.Split(e.ReleaseDate, "-")
		y = atoi(parts[0])
		if len(parts) > 1 {
			m = atoi(parts[1])
		}
		if len(parts) > 2 {
			d = atoi(parts[2])
		}
	}
	if y == 0 {
		y = e.Year
	}
	if y <= 0 {
		return
	}
	sameYear := atoi(c.text("Year")) == y
	c.set("Year", strconv.Itoa(y), func(cur string) bool { return atoi(cur) == y })
	if m > 0 {
		c.set("Month", strconv.Itoa(m), func(cur string) bool { return atoi(cur) == m })
		if d > 0 {
			c.set("Day", strconv.Itoa(d), func(cur string) bool { return atoi(cur) == d })
		}
	}
	if !sameYear && c.node("Year") != nil {
		// A different year makes the old month and day wrong.
		if m == 0 {
			if n := c.node("Month"); n != nil {
				c.ed.remove(n)
			}
		}
		if d == 0 {
			if n := c.node("Day"); n != nil {
				c.ed.remove(n)
			}
		}
	}
}

func (c *comicEdit) people() {
	buckets := map[string][]string{}
	for _, p := range c.e.Authors {
		name := strings.TrimSpace(p.Name)
		b := comicBucket(p.Role)
		if name == "" || b == "" || containsFold(buckets[b], name) {
			continue
		}
		buckets[b] = append(buckets[b], name)
	}
	for _, b := range []string{"Writer", "Penciller", "Inker", "Colorist", "Letterer", "CoverArtist", "Editor", "Translator"} {
		want := buckets[b]
		if len(want) == 0 {
			continue
		}
		c.set(b, strings.Join(want, ", "), func(cur string) bool {
			have := splitList(cur)
			if len(have) != len(want) {
				return false
			}
			for i := range have {
				if !strings.EqualFold(have[i], want[i]) {
					return false
				}
			}
			return true
		})
	}
}

// list adds missing values to a comma separated element; nothing is removed.
func (c *comicEdit) list(name string, values []string) {
	have := splitList(c.text(name))
	var missing []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && !containsFold(have, v) && !containsFold(missing, v) {
			missing = append(missing, v)
		}
	}
	if len(missing) == 0 {
		return
	}
	c.set(name, strings.Join(append(have, missing...), ", "), func(string) bool { return false })
}

// newComicInfo builds a ComicInfo.xml for a file that has none.
func newComicInfo(e *Embed) ([]byte, bool, error) {
	root, err := parseXML([]byte("<ComicInfo>\n</ComicInfo>"))
	if err != nil {
		return nil, false, err
	}
	c := &comicEdit{e: e, root: root, add: map[string]string{}}
	c.ed = newEditor(nil, root)
	c.ed.data = []byte("<ComicInfo>\n</ComicInfo>")
	c.ed.nl, c.ed.indent = "\n", "  "
	c.fields()
	if len(c.add) == 0 {
		return nil, false, nil
	}
	names := make([]string, 0, len(c.add))
	for n := range c.add {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return comicIndex(names[i]) < comicIndex(names[j]) })
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<ComicInfo xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\" xmlns:xsd=\"http://www.w3.org/2001/XMLSchema\">\n")
	for _, n := range names {
		b.WriteString("  " + elem(n, nil, strp(c.add[n])) + "\n")
	}
	b.WriteString("</ComicInfo>\n")
	return []byte(b.String()), true, nil
}

// NewComicInfoXML builds a ComicInfo.xml from e for an archive that has none. It returns nil if e
// holds nothing worth writing.
func NewComicInfoXML(e *Embed) ([]byte, error) {
	data, ok, err := newComicInfo(e)
	if err != nil || !ok {
		return nil, err
	}
	return data, nil
}
