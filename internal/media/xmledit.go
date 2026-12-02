package media

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
)

// A small text-level XML editor. The OPF of an EPUB and a ComicInfo.xml are changed by cutting
// and inserting pieces of the original bytes, so everything we do not touch (comments, attribute
// order, namespaces, unknown elements, indentation) stays exactly as it was.

// xnode is an element with the byte range it occupies in the document.
type xnode struct {
	prefix, local string
	attrs         []xml.Attr // raw: Name.Space is the prefix
	start         int        // offset of '<'
	openEnd       int        // offset after the start tag
	closeStart    int        // offset of '</' (== openEnd for a self-closing element)
	end           int        // offset after the element
	lead          int        // start of the whitespace that precedes the element on its line(s)
	selfClose     bool
	text          string // character data directly inside the element
	children      []*xnode
	parent        *xnode
}

func (n *xnode) attr(local string) string {
	for _, a := range n.attrs {
		if a.Name.Local == local && a.Name.Space != "xmlns" {
			return a.Value
		}
	}
	return ""
}

func (n *xnode) child(local string) *xnode {
	for _, c := range n.children {
		if c.local == local {
			return c
		}
	}
	return nil
}

func (n *xnode) childrenNamed(local string) []*xnode {
	var out []*xnode
	for _, c := range n.children {
		if c.local == local {
			out = append(out, c)
		}
	}
	return out
}

// qname is the element's name as written in the document.
func (n *xnode) qname() string {
	if n.prefix != "" {
		return n.prefix + ":" + n.local
	}
	return n.local
}

// parseXML parses data into a tree with offsets. Prefixes are not resolved.
func parseXML(data []byte) (*xnode, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	var root *xnode
	var stack []*xnode
	pos := 0
	wsStart := -1 // start of the whitespace-only character data before the current token
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		end := int(d.InputOffset())
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{prefix: t.Name.Space, local: t.Name.Local, attrs: t.Attr, start: pos, openEnd: end, lead: pos}
			if wsStart >= 0 {
				n.lead = wsStart
			}
			n.selfClose = end >= 2 && data[end-2] == '/'
			if len(stack) > 0 {
				n.parent = stack[len(stack)-1]
				n.parent.children = append(n.parent.children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
			wsStart = -1
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected </%s>", t.Name.Local)
			}
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n.end = end
			if n.selfClose {
				n.closeStart = n.openEnd
			} else {
				n.closeStart = pos
			}
			wsStart = -1
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
			if len(bytes.TrimSpace(t)) == 0 {
				wsStart = pos
			} else {
				wsStart = -1
			}
		default:
			wsStart = -1
		}
		pos = end
	}
	if root == nil || len(stack) != 0 {
		return nil, fmt.Errorf("incomplete XML document")
	}
	return root, nil
}

// xedit replaces data[start:end] with text; start == end inserts.
type xedit struct {
	start, end int
	text       string
}

// editor collects edits to one document.
type editor struct {
	data    []byte
	edits   []xedit
	muts    map[*xnode]*nodeMut
	removed map[*xnode]bool
	indent  string
	nl      string
}

// nodeMut changes the attributes or text of an element; the element is rendered again once.
type nodeMut struct {
	attrs []xml.Attr
	text  *string // nil keeps the content
}

func newEditor(data []byte, container *xnode) *editor {
	e := &editor{data: data, muts: map[*xnode]*nodeMut{}, removed: map[*xnode]bool{}}
	// Indentation of the container's children, to format inserted elements alike.
	e.nl = ""
	if len(container.children) > 0 {
		c := container.children[0]
		ws := string(data[c.lead:c.start])
		if i := strings.LastIndexByte(ws, '\n'); i >= 0 {
			e.nl = "\n"
			e.indent = ws[i+1:]
		}
	}
	return e
}

func (e *editor) mut(n *xnode) *nodeMut {
	m := e.muts[n]
	if m == nil {
		m = &nodeMut{attrs: append([]xml.Attr(nil), n.attrs...)}
		e.muts[n] = m
	}
	return m
}

// setText replaces the content of n.
func (e *editor) setText(n *xnode, text string) { e.mut(n).text = &text }

// setAttr sets (or adds) the attribute with the given local name; space is the prefix for new ones.
func (e *editor) setAttr(n *xnode, space, local, value string) {
	m := e.mut(n)
	for i, a := range m.attrs {
		if a.Name.Local == local && a.Name.Space != "xmlns" {
			m.attrs[i].Value = value
			return
		}
	}
	m.attrs = append(m.attrs, xml.Attr{Name: xml.Name{Space: space, Local: local}, Value: value})
}

// delAttr removes the attribute with the given local name.
func (e *editor) delAttr(n *xnode, local string) {
	m := e.mut(n)
	keep := m.attrs[:0:0]
	for _, a := range m.attrs {
		if !(a.Name.Local == local && a.Name.Space != "xmlns") {
			keep = append(keep, a)
		}
	}
	m.attrs = keep
}

func (e *editor) remove(n *xnode) {
	if e.removed[n] {
		return
	}
	e.removed[n] = true
	e.edits = append(e.edits, xedit{n.lead, n.end, ""})
}

// replace swaps the element for new text (used when a block is rebuilt).
func (e *editor) replace(n *xnode, text string) {
	e.removed[n] = true
	e.edits = append(e.edits, xedit{n.start, n.end, text})
}

func (e *editor) insertAt(pos int, elems ...string) {
	if len(elems) == 0 {
		return
	}
	var b strings.Builder
	for _, s := range elems {
		b.WriteString(e.nl + e.indent + s)
	}
	e.edits = append(e.edits, xedit{pos, pos, b.String()})
}

// appendTo adds elements after the last child of container.
func (e *editor) appendTo(container *xnode, elems ...string) {
	pos := container.closeStart
	if k := len(container.children); k > 0 {
		pos = container.children[k-1].end
	}
	empty := len(container.children) == 0
	e.insertAt(pos, elems...)
	if empty && e.nl != "" && len(e.edits) > 0 {
		e.edits[len(e.edits)-1].text += "\n"
	}
}

// insertAfter adds elements behind n.
func (e *editor) insertAfter(n *xnode, elems ...string) { e.insertAt(n.end, elems...) }

// insertBeforeFirst adds elements in front of the first child of container.
func (e *editor) insertBeforeFirst(container *xnode, elems ...string) {
	if len(container.children) == 0 {
		e.appendTo(container, elems...)
		return
	}
	e.insertAt(container.children[0].lead, elems...)
}

func (e *editor) changed() bool { return len(e.edits) > 0 || len(e.muts) > 0 }

// result applies all edits.
func (e *editor) result() ([]byte, error) {
	edits := append([]xedit(nil), e.edits...)
	for n, m := range e.muts {
		if e.removed[n] {
			continue
		}
		inner := string(e.data[n.openEnd:n.closeStart])
		if m.text != nil {
			inner = escapeText(*m.text)
		}
		var b strings.Builder
		b.WriteString("<" + n.qname())
		for _, a := range m.attrs {
			name := a.Name.Local
			if a.Name.Space != "" {
				name = a.Name.Space + ":" + name
			}
			b.WriteString(" " + name + `="` + escapeAttr(a.Value) + `"`)
		}
		if n.selfClose && m.text == nil {
			b.WriteString("/>")
		} else {
			b.WriteString(">" + inner + "</" + n.qname() + ">")
		}
		edits = append(edits, xedit{n.start, n.end, b.String()})
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start < edits[j].start
		}
		// insertions go before a replaced range that starts at the same offset
		return edits[i].end == edits[i].start && edits[j].end != edits[j].start
	})
	var out bytes.Buffer
	pos := 0
	for _, ed := range edits {
		if ed.start < pos {
			return nil, fmt.Errorf("overlapping edits at %d", ed.start)
		}
		out.Write(e.data[pos:ed.start])
		out.WriteString(ed.text)
		pos = ed.end
	}
	out.Write(e.data[pos:])
	return out.Bytes(), nil
}

var (
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")
	attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", "&#xA;", "\r", "&#xD;", "\t", "&#x9;")
)

func escapeText(s string) string { return textEscaper.Replace(s) }
func escapeAttr(s string) string { return attrEscaper.Replace(s) }

// elem renders <qname attrs>text</qname>, or <qname attrs/> if text is nil.
func elem(qname string, attrs [][2]string, text *string) string {
	var b strings.Builder
	b.WriteString("<" + qname)
	for _, a := range attrs {
		b.WriteString(" " + a[0] + `="` + escapeAttr(a[1]) + `"`)
	}
	if text == nil {
		b.WriteString("/>")
	} else {
		b.WriteString(">" + escapeText(*text) + "</" + qname + ">")
	}
	return b.String()
}

func strp(s string) *string { return &s }
