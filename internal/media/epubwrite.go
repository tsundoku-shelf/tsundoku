package media

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/xml"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	nsOPF = "http://www.idpf.org/2007/opf"
	nsDC  = "http://purl.org/dc/elements/1.1/"
)

var encAlgorithm = regexp.MustCompile(`Algorithm\s*=\s*["']([^"']+)["']`)

// epubProtected returns why an EPUB must not be rewritten ("" if it may be): DRM that encrypts the
// content, or a digital signature that a change would invalidate. Font obfuscation is harmless.
func epubProtected(a *zipArchive) string {
	for _, n := range []string{"META-INF/rights.xml", "META-INF/signatures.xml"} {
		if _, ok := a.files[n]; ok {
			if strings.HasSuffix(n, "rights.xml") {
				return "the EPUB is DRM protected (rights.xml)"
			}
			return "the EPUB is digitally signed"
		}
	}
	if _, ok := a.files["META-INF/encryption.xml"]; ok {
		files, err := a.ReadFiles([]string{"META-INF/encryption.xml"}, 4<<20)
		if err != nil {
			return "META-INF/encryption.xml is unreadable"
		}
		for _, m := range encAlgorithm.FindAllSubmatch(files["META-INF/encryption.xml"], -1) {
			switch string(m[1]) {
			case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
			default:
				return "the EPUB is DRM protected (encrypted content)"
			}
		}
	}
	return ""
}

func prepareEPUB(p string, e *Embed) (*Prepared, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, &SkipError{Reason: "not a readable EPUB: " + err.Error()}
	}
	defer rc.Close()
	a := newZipArchive(rc)
	if why := epubProtected(a); why != "" {
		return nil, &SkipError{Reason: why}
	}
	files, err := a.ReadFiles([]string{"META-INF/container.xml"}, 1<<20)
	if err != nil {
		return nil, err
	}
	var c epubContainer
	if err := xml.Unmarshal(files["META-INF/container.xml"], &c); err != nil || len(c.Rootfiles) == 0 {
		return nil, &SkipError{Reason: "not a valid EPUB (container.xml)"}
	}
	opfPath := c.Rootfiles[0].FullPath
	files, err = a.ReadFiles([]string{opfPath}, 16<<20)
	if err != nil {
		return nil, err
	}
	data, ok := files[opfPath]
	if !ok {
		return nil, &SkipError{Reason: "not a valid EPUB (" + opfPath + " is missing)"}
	}
	res, err := editOPF(data, path.Dir(opfPath), e, a)
	if err != nil {
		return nil, &SkipError{Reason: "OPF cannot be edited: " + err.Error()}
	}
	if !res.changed {
		return nil, nil
	}
	replace := map[string]zipEntry{}
	var add []zipEntry
	if res.opf != nil {
		replace[opfPath] = zipEntry{Name: opfPath, Data: res.opf}
	}
	for _, x := range res.extra {
		replace[x.Name] = x
	}
	if res.cover != nil {
		if _, exists := a.files[res.cover.Name]; exists {
			replace[res.cover.Name] = *res.cover
		} else {
			add = append(add, *res.cover)
		}
	}
	return rewriteZip(p, rc, replace, add)
}

type opfResult struct {
	changed bool
	opf     []byte // nil if only the cover changed
	cover   *zipEntry
	extra   []zipEntry // other documents that change with the cover (cover page references)
}

// opfEdit brings one OPF in line with an Embed.
type opfEdit struct {
	e        *Embed
	ed       *editor
	md       *xnode
	manifest *xnode
	v3       bool
	dcP      string
	opfP     string
	metaP    string
	decls    []string
	refines  map[string][]*xnode
	inserts  []string
	extra    []zipEntry
}

func editOPF(data []byte, opfDir string, e *Embed, a *zipArchive) (*opfResult, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	if root.local != "package" {
		return nil, fmt.Errorf("root element is %q", root.local)
	}
	md := root.child("metadata")
	if md == nil || md.selfClose {
		return nil, fmt.Errorf("no metadata element")
	}
	o := &opfEdit{e: e, ed: newEditor(data, md), md: md, manifest: root.child("manifest"),
		v3: strings.HasPrefix(strings.TrimSpace(root.attr("version")), "3"), metaP: md.prefix,
		refines: map[string][]*xnode{}}
	o.prefixes(root)
	for _, c := range md.children {
		if c.local == "meta" {
			if r := strings.TrimPrefix(c.attr("refines"), "#"); r != "" && c.attr("refines") != "" {
				o.refines[r] = append(o.refines[r], c)
			}
		}
	}

	o.title()
	o.creators()
	o.simple("description", e.Summary, func(cur string) bool {
		cur = strings.TrimSpace(cur)
		return cur == e.Summary || strings.TrimSpace(stripTags(cur)) == e.Summary
	})
	o.simple("publisher", e.Publisher, func(cur string) bool { return strings.TrimSpace(cur) == e.Publisher })
	o.date()
	o.simple("language", e.Language, func(cur string) bool { return strings.EqualFold(strings.TrimSpace(cur), e.Language) })
	o.isbn()
	o.providerIDs()
	o.subjects()
	o.series()
	var cover *zipEntry
	if len(e.Cover) > 0 {
		cover, err = o.coverEdit(data, opfDir, a)
		if err != nil {
			return nil, err
		}
	}

	res := &opfResult{cover: cover, extra: o.extra}
	if len(o.inserts) > 0 {
		o.ed.appendTo(md, o.inserts...)
	}
	if len(o.decls) > 0 {
		o.ed.edits = append(o.ed.edits, xedit{md.openEnd - 1, md.openEnd - 1, " " + strings.Join(o.decls, " ")})
	}
	if o.ed.changed() {
		out, err := o.ed.result()
		if err != nil {
			return nil, err
		}
		res.opf = out
	}
	res.changed = res.opf != nil || res.cover != nil || len(res.extra) > 0
	return res, nil
}

// prefixes finds the prefixes bound to the Dublin Core and OPF namespaces, and declares them on
// <metadata> if the document does not.
func (o *opfEdit) prefixes(root *xnode) {
	find := func(ns string) string {
		for _, n := range []*xnode{o.md, root} {
			for _, at := range n.attrs {
				if at.Name.Space == "xmlns" && at.Value == ns {
					return at.Name.Local
				}
			}
		}
		return ""
	}
	if t := o.md.child("title"); t != nil && t.prefix != "" {
		o.dcP = t.prefix
	} else if o.dcP = find(nsDC); o.dcP == "" {
		o.dcP = "dc"
		o.decls = append(o.decls, `xmlns:dc="`+nsDC+`"`)
	}
	if o.opfP = find(nsOPF); o.opfP == "" {
		o.opfP = "opf"
		if !o.v3 { // OPF 3 documents do not use opf: attributes
			o.decls = append(o.decls, `xmlns:opf="`+nsOPF+`"`)
		}
	}
}

func (o *opfEdit) dc(local string) string { return o.dcP + ":" + local }

func (o *opfEdit) meta() string {
	if o.metaP != "" {
		return o.metaP + ":meta"
	}
	return "meta"
}

func (o *opfEdit) refined(id, prop string) string {
	if id == "" {
		return ""
	}
	for _, m := range o.refines[id] {
		if m.attr("property") == prop {
			return strings.TrimSpace(m.text)
		}
	}
	return ""
}

func (o *opfEdit) add(s string) { o.inserts = append(o.inserts, s) }

// simple keeps a single-valued dc element up to date: the first one is changed, or one is added.
func (o *opfEdit) simple(local, want string, ok func(cur string) bool) {
	if want == "" {
		return
	}
	n := o.md.child(local)
	switch {
	case n == nil:
		o.add(elem(o.dc(local), nil, &want))
	case !ok(n.text):
		o.ed.setText(n, want)
	}
}

func (o *opfEdit) title() {
	e := o.e
	if e.Title == "" {
		return
	}
	var main *xnode
	for _, t := range o.md.childrenNamed("title") {
		if tt := o.refined(t.attr("id"), "title-type"); tt != "" && tt != "main" {
			continue
		}
		if strings.TrimSpace(t.text) != "" {
			main = t
			break
		}
	}
	if main == nil {
		var attrs [][2]string
		var extra []string
		if e.SortTitle != "" {
			if o.v3 {
				attrs = append(attrs, [2]string{"id", "tsundoku-title"})
				extra = append(extra, o.refinesMeta("tsundoku-title", "file-as", "", e.SortTitle))
			} else {
				attrs = append(attrs, [2]string{o.opfP + ":file-as", e.SortTitle})
			}
		}
		o.add(elem(o.dc("title"), attrs, &e.Title))
		for _, x := range extra {
			o.add(x)
		}
		return
	}
	if strings.TrimSpace(main.text) == e.Title {
		return // a missing sort title alone is no reason to rewrite a file
	}
	o.ed.setText(main, e.Title)
	// The title changed, so a sort title of the old one is wrong.
	sortWant := e.SortTitle
	if sortWant == "" {
		sortWant = e.Title
	}
	if main.attr("file-as") != "" {
		o.ed.setAttr(main, o.opfP, "file-as", sortWant)
		return
	}
	if id := main.attr("id"); id != "" {
		for _, m := range o.refines[id] {
			if m.attr("property") == "file-as" {
				o.ed.setText(m, sortWant)
				return
			}
		}
	}
	if e.SortTitle == "" {
		return
	}
	if !o.v3 {
		o.ed.setAttr(main, o.opfP, "file-as", e.SortTitle)
		return
	}
	id := main.attr("id")
	if id == "" {
		id = "tsundoku-title"
		o.ed.setAttr(main, "", "id", id)
	}
	o.add(o.refinesMeta(id, "file-as", "", e.SortTitle))
}

func (o *opfEdit) refinesMeta(id, prop, scheme, value string) string {
	attrs := [][2]string{{"refines", "#" + id}, {"property", prop}}
	if scheme != "" {
		attrs = append(attrs, [2]string{"scheme", scheme})
	}
	return elem(o.meta(), attrs, &value)
}

// epubRole is the role code written for a Tsundoku role: MARC relator codes where there is one.
func epubRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "author", "writer":
		return "aut"
	case "translator":
		return "trl"
	case "illustrator":
		return "ill"
	case "editor":
		return "edt"
	case "narrator":
		return "nrt"
	case "artist":
		return "art"
	}
	return strings.ToLower(strings.TrimSpace(role))
}

func isMarc(code string) bool {
	switch code {
	case "aut", "trl", "ill", "edt", "nrt", "art":
		return true
	}
	return false
}

func (o *opfEdit) creators() {
	var want []EmbedPerson
	for _, p := range o.e.Authors {
		if strings.TrimSpace(p.Name) != "" {
			want = append(want, p)
		}
	}
	if len(want) == 0 {
		return
	}
	old := o.md.childrenNamed("creator")
	type have struct{ name, role, fileAs string }
	var cur []have
	byName := map[string]string{} // existing sort names survive a rewrite
	for _, c := range old {
		role := c.attr("role")
		if r := o.refined(c.attr("id"), "role"); r != "" {
			role = r
		}
		fa := c.attr("file-as")
		if fa == "" {
			fa = o.refined(c.attr("id"), "file-as")
		}
		h := have{strings.TrimSpace(c.text), marcRole(role), fa}
		cur = append(cur, h)
		if fa != "" {
			byName[strings.ToLower(h.name)] = fa
		}
	}
	same := len(cur) == len(want)
	for i := 0; same && i < len(want); i++ {
		// A missing sort name alone is no reason to rewrite a file; it is added when anything else changes.
		same = cur[i].name == strings.TrimSpace(want[i].Name) &&
			cur[i].role == marcRole(epubRole(want[i].Role))
	}
	if same {
		return
	}

	var block []string
	for i, p := range want {
		name := strings.TrimSpace(p.Name)
		sortName := byName[strings.ToLower(name)]
		if sortName == "" {
			sortName = p.Sort
		}
		code := epubRole(p.Role)
		if !o.v3 {
			attrs := [][2]string{{o.opfP + ":role", code}}
			if sortName != "" {
				attrs = append(attrs, [2]string{o.opfP + ":file-as", sortName})
			}
			block = append(block, elem(o.dc("creator"), attrs, &name))
			continue
		}
		id := "tsundoku-creator-" + strconv.Itoa(i+1)
		block = append(block, elem(o.dc("creator"), [][2]string{{"id", id}}, &name))
		scheme := ""
		if isMarc(code) {
			scheme = "marc:relators"
		}
		block = append(block, o.refinesMeta(id, "role", scheme, code))
		if sortName != "" {
			block = append(block, o.refinesMeta(id, "file-as", "", sortName))
		}
	}
	for _, c := range old {
		for _, m := range o.refines[c.attr("id")] {
			if c.attr("id") != "" {
				o.ed.remove(m)
			}
		}
	}
	if len(old) == 0 {
		o.inserts = append(o.inserts, block...)
		return
	}
	o.ed.replace(old[0], strings.Join(block, o.ed.nl+o.ed.indent))
	for _, c := range old[1:] {
		o.ed.remove(c)
	}
}

func (o *opfEdit) date() {
	want := o.e.ReleaseDate
	if want == "" && o.e.Year > 0 {
		want = fmt.Sprintf("%04d", o.e.Year)
	}
	if want == "" {
		return
	}
	n := o.md.child("date")
	if n == nil {
		o.add(elem(o.dc("date"), nil, &want))
		return
	}
	if cur, _ := normalizeDate(n.text); cur == want || (cur != "" && strings.HasPrefix(cur, want)) {
		return
	}
	o.ed.setText(n, want)
}

func isISBNIdentifier(n *xnode) bool {
	v := strings.ToLower(strings.TrimSpace(n.text))
	return strings.EqualFold(n.attr("scheme"), "isbn") || strings.HasPrefix(v, "urn:isbn:") || strings.HasPrefix(v, "isbn:")
}

func (o *opfEdit) isbn() {
	want := o.e.ISBN
	if digitsOnly(want) == "" {
		return
	}
	for _, n := range o.md.childrenNamed("identifier") {
		if !isISBNIdentifier(n) {
			continue
		}
		if digitsOnly(n.text) == digitsOnly(want) {
			return
		}
		val := want
		if low := strings.ToLower(strings.TrimSpace(n.text)); strings.HasPrefix(low, "urn:isbn:") {
			val = "urn:isbn:" + want
		}
		o.ed.setText(n, val)
		return
	}
	if o.v3 {
		o.add(elem(o.dc("identifier"), nil, strp("urn:isbn:"+want)))
		return
	}
	o.add(elem(o.dc("identifier"), [][2]string{{o.opfP + ":scheme", "ISBN"}}, &want))
}

// providerIDs records the IDs of metadata providers: calibre style identifiers with a scheme, and in
// EPUB 3 a dcterms:identifier property ("provider:id") for new ones.
func (o *opfEdit) providerIDs() {
	keys := make([]string, 0, len(o.e.IDs))
	for k, v := range o.e.IDs {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		id := strings.TrimSpace(o.e.IDs[k])
		done := false
		for _, n := range o.md.childrenNamed("identifier") {
			if strings.EqualFold(n.attr("scheme"), k) {
				if strings.TrimSpace(n.text) != id {
					o.ed.setText(n, id)
				}
				done = true
				break
			}
		}
		if !done {
			for _, n := range o.md.childrenNamed("meta") {
				if n.attr("property") != "dcterms:identifier" {
					continue
				}
				if v := strings.TrimSpace(n.text); strings.HasPrefix(strings.ToLower(v), strings.ToLower(k)+":") {
					if v != k+":"+id {
						o.ed.setText(n, k+":"+id)
					}
					done = true
					break
				}
			}
		}
		if done {
			continue
		}
		if o.v3 {
			o.add(elem(o.meta(), [][2]string{{"property", "dcterms:identifier"}}, strp(k+":"+id)))
		} else {
			o.add(elem(o.dc("identifier"), [][2]string{{o.opfP + ":scheme", strings.ToUpper(k)}}, &id))
		}
	}
}

func (o *opfEdit) subjects() {
	var have []string
	for _, n := range o.md.childrenNamed("subject") {
		have = append(have, n.text)
	}
	for _, list := range [][]string{o.e.Genres, o.e.Tags} {
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" || containsFold(have, s) {
				continue
			}
			have = append(have, s)
			o.add(elem(o.dc("subject"), nil, &s))
		}
	}
}

func (o *opfEdit) series() {
	e := o.e
	if strings.TrimSpace(e.Series) == "" {
		return
	}
	name := strings.TrimSpace(e.Series)
	var cs, ci *xnode
	var coll *xnode
	for _, m := range o.md.childrenNamed("meta") {
		switch {
		case m.attr("name") == "calibre:series" && cs == nil:
			cs = m
		case m.attr("name") == "calibre:series_index" && ci == nil:
			ci = m
		case m.attr("property") == "belongs-to-collection" && coll == nil:
			if ct := o.refined(m.attr("id"), "collection-type"); ct == "" || ct == "series" {
				coll = m
			}
		}
	}
	// Either notation that already says it is enough; a file with only one of them is not rewritten
	// just to get the other. When something has to change, both are brought up to date.
	numberIs := func(n *xnode, get func(*xnode) string) bool {
		if e.Number == nil {
			return true
		}
		if n == nil {
			return false
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(get(n)), 64)
		return err == nil && sameNumber(v, *e.Number)
	}
	if cs != nil && strings.TrimSpace(cs.attr("content")) == name && numberIs(ci, func(n *xnode) string { return n.attr("content") }) {
		return
	}
	if o.v3 && coll != nil && strings.TrimSpace(coll.text) == name {
		var gp *xnode
		for _, m := range o.refines[coll.attr("id")] {
			if m.attr("property") == "group-position" && coll.attr("id") != "" {
				gp = m
			}
		}
		if numberIs(gp, func(n *xnode) string { return n.text }) {
			return
		}
	}
	// calibre
	if cs == nil {
		o.add(elem(o.meta(), [][2]string{{"name", "calibre:series"}, {"content", name}}, nil))
	} else if strings.TrimSpace(cs.attr("content")) != name {
		o.ed.setAttr(cs, "", "content", name)
	}
	if e.Number != nil {
		want := *e.Number
		if ci == nil {
			o.add(elem(o.meta(), [][2]string{{"name", "calibre:series_index"}, {"content", formatNumber(want)}}, nil))
		} else if n, err := strconv.ParseFloat(strings.TrimSpace(ci.attr("content")), 64); err != nil || !sameNumber(n, want) {
			o.ed.setAttr(ci, "", "content", formatNumber(want))
		}
	}
	if !o.v3 {
		return
	}
	// EPUB 3 collection
	if coll == nil {
		id := "tsundoku-series"
		o.add(elem(o.meta(), [][2]string{{"property", "belongs-to-collection"}, {"id", id}}, &name))
		o.add(o.refinesMeta(id, "collection-type", "", "series"))
		if e.Number != nil {
			o.add(o.refinesMeta(id, "group-position", "", formatNumber(*e.Number)))
		}
		return
	}
	if strings.TrimSpace(coll.text) != name {
		o.ed.setText(coll, name)
	}
	if e.Number == nil {
		return
	}
	id := coll.attr("id")
	if id == "" {
		id = "tsundoku-series"
		o.ed.setAttr(coll, "", "id", id)
	}
	for _, m := range o.refines[id] {
		if m.attr("property") == "group-position" {
			if n, err := strconv.ParseFloat(strings.TrimSpace(m.text), 64); err != nil || !sameNumber(n, *e.Number) {
				o.ed.setText(m, formatNumber(*e.Number))
			}
			return
		}
	}
	o.add(o.refinesMeta(id, "group-position", "", formatNumber(*e.Number)))
}

// coverEdit replaces the cover image if it differs. The cover keeps its entry, so the book's own
// cover page keeps showing it: a cover of the same type is replaced as it is, one of another type is
// re-encoded into the type of the existing entry (PNG, JPEG, GIF; JPEG at quality 92). Only if that
// is not possible (WebP, SVG, ...), or there is no cover, a new entry becomes the cover in the
// manifest, and the first spine documents that showed the old image are pointed to it. An entry added
// by an earlier version (tsundoku-cover*) whose cover page still shows another picture is repaired.
func (o *opfEdit) coverEdit(opf []byte, opfDir string, a *zipArchive) (*zipEntry, error) {
	var pkg opfPackage
	if err := xml.Unmarshal(opf, &pkg); err != nil {
		return nil, err
	}
	want := sha1.Sum(o.e.Cover)
	ext, mime := coverType(o.e.Cover)
	if ext == "" {
		return nil, nil // not an image we can describe; leave the cover alone
	}
	oldName := "" // an existing cover entry that cannot be replaced in place
	if href := opfCoverHref(&pkg); href != "" {
		raw := href
		if u, err := url.PathUnescape(href); err == nil {
			href = u
		}
		name := path.Join(opfDir, href)
		if _, ok := a.files[name]; ok {
			if strings.HasPrefix(path.Base(name), "tsundoku-cover") {
				o.repairCoverPage(&pkg, opfDir, a, name)
			}
			var curData []byte
			files, err := a.ReadFiles([]string{name}, maxCoverBytes)
			if err == nil {
				if cur, ok := files[name]; ok {
					curData = cur
					if sha1.Sum(cur) == want {
						return nil, nil
					}
				}
			}
			mt := ""
			for _, it := range pkg.Manifest {
				if it.Href == raw {
					mt = it.MediaType
				}
			}
			cur := strings.ToLower(path.Ext(name))
			if mt == mime || (mt == "" && cur == ext) || (mime == "image/jpeg" && mt == "" && cur == ".jpeg") {
				return &zipEntry{Name: name, Data: o.e.Cover, Store: true}, nil
			}
			if kind := imageKind(mt, name); kind != "" {
				if enc, ok := reencodeCover(o.e.Cover, kind); ok {
					if bytes.Equal(enc, curData) {
						return nil, nil // written this way before
					}
					return &zipEntry{Name: name, Data: enc, Store: true}, nil
				}
			}
			oldName = name
		}
	}
	if o.manifest == nil {
		return nil, fmt.Errorf("no manifest")
	}
	// A new entry next to the OPF.
	base := "tsundoku-cover"
	name := path.Join(opfDir, base+ext)
	href := base + ext
	for i := 2; ; i++ {
		if _, taken := a.files[name]; !taken {
			break
		}
		href = fmt.Sprintf("%s-%d%s", base, i, ext)
		name = path.Join(opfDir, href)
	}
	id := base
	ids := map[string]bool{}
	for _, it := range pkg.Manifest {
		ids[it.ID] = true
	}
	for i := 2; ids[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	attrs := [][2]string{{"id", id}, {"href", href}, {"media-type", mime}}
	if o.v3 {
		attrs = append(attrs, [2]string{"properties", "cover-image"})
	}
	q := "item"
	if o.manifest.prefix != "" {
		q = o.manifest.prefix + ":item"
	}
	o.ed.appendTo(o.manifest, elem(q, attrs, nil))
	// Old cover-image properties give way to the new one.
	for _, it := range o.manifest.childrenNamed("item") {
		props := strings.Fields(it.attr("properties"))
		keep := props[:0:0]
		for _, p := range props {
			if p != "cover-image" {
				keep = append(keep, p)
			}
		}
		if len(keep) != len(props) {
			if len(keep) == 0 {
				o.ed.delAttr(it, "properties")
			} else {
				o.ed.setAttr(it, "", "properties", strings.Join(keep, " "))
			}
		}
	}
	var cm *xnode
	for _, m := range o.md.childrenNamed("meta") {
		if m.attr("name") == "cover" {
			cm = m
			break
		}
	}
	if cm != nil {
		o.ed.setAttr(cm, "", "content", id)
	} else {
		o.add(elem(o.meta(), [][2]string{{"name", "cover"}, {"content", id}}, nil))
	}
	if oldName != "" {
		o.redirectCoverRefs(&pkg, opfDir, a, oldName, name)
	}
	return &zipEntry{Name: name, Data: o.e.Cover, Store: true}, nil
}

// coverType names the image type of a cover by its content: file extension and media type.
func coverType(data []byte) (ext, mime string) {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return ".jpg", "image/jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return ".png", "image/png"
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp", "image/webp"
	case bytes.HasPrefix(data, []byte("GIF8")):
		return ".gif", "image/gif"
	}
	return "", ""
}
