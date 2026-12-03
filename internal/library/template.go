package library

import (
	"fmt"
	"regexp"
	"strings"
)

// A naming template says where a file of a managed library goes, relative to the library folder, and
// how it is called, without the extension:
//
//	{author}/{series}/{number:00} - {title}
//
// "/" separates folders. {token} is replaced by a value of the book; tokens are case-insensitive and
// stored in English (German names such as {Autor} are accepted and normalised by NormalizeTemplate).
//
//	{author} {author_sort} {series} {series_year} {number} {number:00} {number:000} {title} {year}
//	{publisher} {language} {isbn}
//
// {number:00} pads the integer part to that many digits and keeps a fraction (1.5 -> 01.5).
//
// Empty values collapse cleanly, so one template serves books with and without a year or number:
//
//   - A token that is empty disappears together with the literal text in front of it, so
//     "{number} - {title}" without a number is just "{title}" and "{series} v{number}" is "{series}".
//   - Separators left at the start of a name by an empty first token are dropped.
//   - A bracket group "( ... )" or "[ ... ]" that contains tokens disappears, brackets included, when
//     all its tokens are empty: "{title} ({year})" is "{title}" without a year.
//   - A folder that ends up empty is left out; an empty file name makes the book unplaceable.
//   - {author} is written as the library's author order says ("J. R. R. Tolkien" or "Tolkien, J. R. R.");
//     {author_sort} is always "Tolkien, J. R. R.".
//   - Every piece goes through SafeName, so values never add folders or reserved characters.

// Template token names (canonical, English).
const (
	TokAuthor     = "author"
	TokAuthorSort = "author_sort"
	TokSeries     = "series"
	TokSeriesYear = "series_year"
	TokNumber     = "number"
	TokTitle      = "title"
	TokYear       = "year"
	TokPublisher  = "publisher"
	TokLanguage   = "language"
	TokISBN       = "isbn"
)

// TemplateTokens lists the canonical tokens, in the order a UI shows them. {series_year} is the
// year the series started (series.year); comics without one use the year of the volume.
var TemplateTokens = []string{TokAuthor, TokAuthorSort, TokSeries, TokNumber, TokTitle, TokYear, TokPublisher, TokLanguage, TokISBN, TokSeriesYear}

// tokenAliases maps the lower-case, underscore-joined spelling of a token to its canonical name.
var tokenAliases = map[string]string{
	TokAuthor: TokAuthor, TokAuthorSort: TokAuthorSort, TokSeries: TokSeries, TokSeriesYear: TokSeriesYear,
	TokNumber: TokNumber, TokTitle: TokTitle, TokYear: TokYear, TokPublisher: TokPublisher,
	TokLanguage: TokLanguage, TokISBN: TokISBN,
	// German.
	"autor": TokAuthor, "autor_sortiert": TokAuthorSort, "serie": TokSeries, "serie_jahr": TokSeriesYear,
	"serienjahr": TokSeriesYear, "nummer": TokNumber, "titel": TokTitle, "jahr": TokYear,
	"verlag": TokPublisher, "sprache": TokLanguage,
}

// MaxNumberWidth is the widest zero padding of {number:00...}.
const MaxNumberWidth = 6

// TemplateError describes why a template is invalid. Code is stable (for translations), Token is the
// offending token if there is one.
type TemplateError struct {
	Code  string `json:"code"`
	Token string `json:"token,omitempty"`
	Msg   string `json:"message"`
}

func (e *TemplateError) Error() string { return e.Msg }

func tplErr(code, token, format string, a ...any) *TemplateError {
	return &TemplateError{Code: code, Token: token, Msg: fmt.Sprintf(format, a...)}
}

type nodeKind int

const (
	nodeLit nodeKind = iota
	nodeTok
	nodeGroup
)

type node struct {
	kind  nodeKind
	text  string // literal text
	tok   string // canonical token name
	width int    // zero padding of a number
	open  byte   // group brackets
	close byte
	inner []node
}

// Template is a parsed naming template. The zero value is not usable; get one from ParseTemplate.
type Template struct {
	segs [][]node
	toks map[string]bool
}

var reDrive = regexp.MustCompile(`^[A-Za-z]:`)

// ParseTemplate parses and validates a template: only known tokens, a {title} or a {series} with a
// {number}, no absolute paths and no "..".
func ParseTemplate(s string) (*Template, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return nil, tplErr("empty", "", "the template is empty")
	case strings.Contains(s, `\`) || strings.HasPrefix(s, "/") || reDrive.MatchString(s):
		return nil, tplErr("absolute_path", "", "the template must be a relative path with / between folders")
	}
	t := &Template{toks: map[string]bool{}}
	for _, seg := range strings.Split(s, "/") {
		if strings.TrimSpace(seg) == "" {
			return nil, tplErr("empty_segment", "", "the template has an empty folder name")
		}
		nodes, err := t.parseNodes(seg)
		if err != nil {
			return nil, err
		}
		t.segs = append(t.segs, nodes)
	}
	if !t.toks[TokTitle] && !(t.toks[TokSeries] && t.toks[TokNumber]) {
		return nil, tplErr("missing_title", "", "the template needs {title}, or {series} and {number}")
	}
	return t, nil
}

func (t *Template) parseNodes(s string) ([]node, error) {
	var out []node
	var lit strings.Builder
	flush := func() error {
		if lit.Len() == 0 {
			return nil
		}
		text := lit.String()
		lit.Reset()
		if strings.Contains(text, "..") {
			return tplErr("parent_path", "", `the template must not contain ".."`)
		}
		out = append(out, node{kind: nodeLit, text: text})
		return nil
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '{':
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return nil, tplErr("unclosed_brace", "", "a { has no closing }")
			}
			name := s[i+1 : i+end]
			if strings.ContainsAny(name, "{") {
				return nil, tplErr("unclosed_brace", "", "a { has no closing }")
			}
			n, err := parseToken(name)
			if err != nil {
				return nil, err
			}
			if err := flush(); err != nil {
				return nil, err
			}
			t.toks[n.tok] = true
			out = append(out, n)
			i += end + 1
		case c == '}':
			return nil, tplErr("unclosed_brace", "", "a } has no opening {")
		case c == '(' || c == '[':
			closeCh := byte(')')
			if c == '[' {
				closeCh = ']'
			}
			if end := matchBracket(s, i, c, closeCh); end > 0 && strings.Contains(s[i:end], "{") {
				inner, err := t.parseNodes(s[i+1 : end])
				if err != nil {
					return nil, err
				}
				if err := flush(); err != nil {
					return nil, err
				}
				out = append(out, node{kind: nodeGroup, open: c, close: closeCh, inner: inner})
				i = end + 1
				continue
			}
			lit.WriteByte(c)
			i++
		default:
			lit.WriteByte(c)
			i++
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return out, nil
}

// matchBracket returns the index of the bracket closing the one at i, or -1.
func matchBracket(s string, i int, open, closeCh byte) int {
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case open:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func parseToken(raw string) (node, error) {
	name, pad, hasPad := strings.Cut(raw, ":")
	key := strings.ToLower(strings.Join(strings.Fields(name), "_"))
	tok, ok := tokenAliases[key]
	if !ok {
		return node{}, tplErr("unknown_token", strings.TrimSpace(raw), "unknown token {%s}", strings.TrimSpace(raw))
	}
	n := node{kind: nodeTok, tok: tok, width: 1}
	if hasPad {
		pad = strings.TrimSpace(pad)
		if tok != TokNumber || pad == "" || strings.Trim(pad, "0") != "" || len(pad) > MaxNumberWidth {
			return node{}, tplErr("unknown_token", strings.TrimSpace(raw), "unknown token {%s}", strings.TrimSpace(raw))
		}
		n.width = len(pad)
	}
	return n, nil
}

// String returns the canonical form of the template, with English token names.
func (t *Template) String() string {
	segs := make([]string, len(t.segs))
	for i, s := range t.segs {
		segs[i] = nodesString(s)
	}
	return strings.Join(segs, "/")
}

func nodesString(nodes []node) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.kind {
		case nodeLit:
			b.WriteString(n.text)
		case nodeTok:
			b.WriteByte('{')
			b.WriteString(n.tok)
			if n.tok == TokNumber && n.width > 1 {
				b.WriteByte(':')
				b.WriteString(strings.Repeat("0", n.width))
			}
			b.WriteByte('}')
		case nodeGroup:
			b.WriteByte(n.open)
			b.WriteString(nodesString(n.inner))
			b.WriteByte(n.close)
		}
	}
	return b.String()
}

// NormalizeTemplate validates s and returns its canonical form (English tokens, lower case). An empty
// or blank s means "standard" and is returned as "".
func NormalizeTemplate(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	t, err := ParseTemplate(s)
	if err != nil {
		return "", err
	}
	return t.String(), nil
}

// NormalizeNoSeriesTemplate is NormalizeTemplate for the template of books without a series, which
// must not contain {number} or {series_year}: without a series there is neither.
func NormalizeNoSeriesTemplate(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	t, err := ParseTemplate(s)
	if err != nil {
		return "", err
	}
	if t.toks[TokNumber] {
		return "", tplErr("number_without_series", TokNumber, "the template for books without a series must not use {number}")
	}
	if t.toks[TokSeriesYear] {
		return "", tplErr("series_year_without_series", TokSeriesYear, "the template for books without a series must not use {series_year}")
	}
	return t.String(), nil
}

// Render names a volume. Dir is "" for the library root. ok is false if the file name comes out empty
// (folders alone do not name a file).
func (t *Template) Render(v Volume) (p Placement, ok bool) {
	var parts []string
	lastEmpty := false
	for _, seg := range t.segs {
		s, _ := renderNodes(seg, v)
		s = cleanSegment(s)
		lastEmpty = s == ""
		if s != "" {
			parts = append(parts, s)
		}
	}
	if lastEmpty || len(parts) == 0 {
		return Placement{}, false
	}
	return Placement{Dir: strings.Join(parts[:len(parts)-1], "/"), Name: parts[len(parts)-1]}, true
}

const (
	maxSegmentRunes = 200
	maxSegmentBytes = 230 // file systems allow 255 bytes per name, and the extension comes on top
)

// cleanSegment makes a rendered segment usable as a file or folder name.
func cleanSegment(s string) string {
	// Not SafeName's 120 characters: the values are already limited to that one by one, and a long
	// series name must not push the number and the title out of the file name.
	s = safeName(strings.NewReplacer("/", " ").Replace(s), maxSegmentRunes)
	for len(s) > maxSegmentBytes {
		r := []rune(s)
		s = strings.Trim(string(r[:len(r)-1]), ". ")
	}
	return s
}

const separators = " -–—_.,:;|"

// renderNodes renders a run of nodes. hasValue says whether any token had a value.
func renderNodes(nodes []node, v Volume) (string, bool) {
	var out strings.Builder
	var pending string
	emitted, skipped, lastEmpty, anyValue := 0, false, false, false
	for _, n := range nodes {
		if n.kind == nodeLit {
			pending += n.text
			continue
		}
		var val string
		if n.kind == nodeGroup {
			if s, ok := renderNodes(n.inner, v); ok {
				val = string(n.open) + s + string(n.close)
			}
		} else {
			val = tokenValue(n, v)
		}
		if val == "" {
			pending, lastEmpty = "", true
			skipped = true
			continue
		}
		prefix := pending
		pending, lastEmpty, anyValue = "", false, true
		if emitted == 0 && skipped {
			prefix = strings.TrimLeft(prefix, separators)
		}
		out.WriteString(prefix)
		out.WriteString(val)
		emitted++
	}
	if pending != "" && !lastEmpty {
		out.WriteString(pending)
	}
	if emitted == 0 && !skipped { // only literals
		return out.String(), true
	}
	return out.String(), anyValue
}

func tokenValue(n node, v Volume) string {
	switch n.tok {
	case TokAuthor:
		return SafeName(v.Author)
	case TokAuthorSort:
		if v.AuthorSort != "" {
			return SafeName(v.AuthorSort)
		}
		return SafeName(sortName(v.Author))
	case TokSeries:
		return SafeName(v.Series)
	case TokSeriesYear:
		if y := v.seriesYear(); y > 0 {
			return fmt.Sprint(y)
		}
	case TokNumber:
		if v.Number != nil {
			return FormatNumber(*v.Number, n.width)
		}
	case TokTitle:
		return SafeName(v.Title)
	case TokYear:
		if v.Year > 0 {
			return fmt.Sprint(v.Year)
		}
	case TokPublisher:
		return SafeName(v.Publisher)
	case TokLanguage:
		return SafeName(v.Language)
	case TokISBN:
		return SafeName(v.ISBN)
	}
	return ""
}

// DefaultTemplates returns the templates "standard" stands for, as editable text. For books with an
// author, and for manga and comics, they name files exactly like Place.
func DefaultTemplates(kind Kind) (with, without string) {
	switch kind {
	case KindManga:
		return "{series}/{series} v{number:00}", "{title}/{title}"
	case KindComic:
		return "{series} ({series_year})/{series} #{number:000} ({year})", "{title} ({year})/{title} ({year})"
	}
	return "{author}/{series}/{number:00} - {title}", "{author}/{title} ({year})"
}

// Namer names files of one library: its two templates, or Place where one is not set.
type Namer struct {
	Kind    Kind
	With    *Template // for books of a series
	Without *Template // for books without one
	// AuthorOrder is AuthorNatural (default) or AuthorSorted: how {author} and the Standard author
	// folder are written. {author_sort} is always sorted.
	AuthorOrder string
}

// NewNamer parses the stored templates of a library; "" means standard.
func NewNamer(kind Kind, with, without, authorOrder string) (Namer, error) {
	if !ValidAuthorOrder(authorOrder) {
		return Namer{}, fmt.Errorf("naming_author: unknown order %q", authorOrder)
	}
	n := Namer{Kind: kind, AuthorOrder: authorOrder}
	var err error
	if strings.TrimSpace(with) != "" {
		if n.With, err = ParseTemplate(with); err != nil {
			return n, fmt.Errorf("naming_template: %w", err)
		}
	}
	if strings.TrimSpace(without) != "" {
		if n.Without, err = ParseTemplate(without); err != nil {
			return n, fmt.Errorf("naming_template_noseries: %w", err)
		}
	}
	return n, nil
}

// Place names a volume: with the library's template if it has one for this case, else like Place.
// It returns Name == "" if the volume cannot be named.
func (n Namer) Place(v Volume) Placement {
	if n.Kind != KindBook && strings.TrimSpace(v.Series) != "" {
		// "One Piece 108: Title" is "Title" in a file of the series One Piece; a title that is the
		// series name is no title.
		orig := v.Title
		if v.oneShot() {
			v.Number = nil // the only book of a finished series: a one-shot, it has no volume number
		}
		v.Title = CleanVolumeTitle(v.Series, v.Title, v.Number)
		p := n.place(v)
		if p.Name == "" && v.Title != orig {
			// A template that only has {title} would leave the book without a name.
			v.Title = orig
			p = n.place(v)
		}
		return p
	}
	return n.place(v)
}

func (n Namer) place(v Volume) Placement {
	noSeries := false
	if strings.TrimSpace(v.Series) == "" {
		v.Number = nil // without a series there is no volume number, whatever a stored template says
		noSeries = true
	}
	if n.Kind == KindBook {
		// {author_sort} stays sorted whatever the order of {author}.
		v.AuthorSort = AuthorName(v.Author, v.AuthorSort, AuthorSorted)
		v.Author = AuthorName(v.Author, v.AuthorSort, n.AuthorOrder)
	}
	t := n.Without
	if strings.TrimSpace(v.Series) != "" {
		t = n.With
	}
	if t == nil {
		return Place(n.Kind, v)
	}
	// {series_year} is the year the series started: only comics fall back to the year of the volume
	// (like Place), and without a series there is none.
	if noSeries || (n.Kind != KindComic && v.SeriesYear == 0) {
		v.SeriesYear = -1
	}
	p, _ := t.Render(v)
	return p
}

// IsDefault reports whether the namer is plain Place.
func (n Namer) IsDefault() bool { return n.With == nil && n.Without == nil }
