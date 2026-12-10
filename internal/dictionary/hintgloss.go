package dictionary

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

// Shortening a gloss to a hint. A hint is a complete, meaningful phrase or there is none: a gloss is
// never cut at the first comma ("An unspecified, absurdly large number" must not become "An
// unspecified"). The part-of-speech tagger decides what a complete phrase is.

type headKind int

const (
	kindOther headKind = iota
	kindNoun
	kindVerb
	kindAdj
	kindAdv
)

func kindOfPos(pos string) headKind {
	switch strings.ToLower(strings.TrimSpace(pos)) {
	case "noun", "substantiv", "n":
		return kindNoun
	case "verb", "v":
		return kindVerb
	case "adj", "adjective", "adjektiv":
		return kindAdj
	case "adv", "adverb":
		return kindAdv
	}
	return kindOther
}

var leadingArticles = map[string]map[string]bool{
	"en": {"a": true, "an": true, "the": true},
	"de": {"ein": true, "eine": true, "einer": true, "einem": true, "einen": true, "eines": true,
		"der": true, "die": true, "das": true, "dem": true, "den": true, "des": true},
}

// stripParens removes "(...)" and "[...]" wherever they stand (an unclosed bracket cuts the rest off),
// and cuts at the first ";" or ":".
func stripParens(g string) string {
	var b strings.Builder
	depth := 0
	for _, r := range g {
		switch {
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case r == ';' || r == ':':
			return strings.Join(strings.Fields(b.String()), " ")
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func trimGloss(g string) string { return strings.Trim(strings.TrimSpace(g), ".!?\"'„“«»,;: ") }

// hintFromGloss shortens a gloss to a hint (at most maxHintLen bytes and maxHintWords words), or returns ""
// if no complete phrase is left. pos is the part of speech of the entry and lang its language (both may
// be unknown).
//
//  1. Clean: parentheticals and leading "[1]" markers are removed, the gloss is cut at the first ";" or
//     ":", trailing punctuation and a leading article (followed by more words) are dropped.
//  2. The German "jemand, der X" becomes "wer X", "etwas, das X" "was X". Other glosses with a relative
//     clause are used whole if they fit, or not at all.
//  3. Otherwise the whole text is used if it fits and is a complete phrase. Else the leading
//     comma-separated items that are complete phrases of their own (a list of alternatives).
//  4. Else it is compressed: the longest complete phrase that fits, starting at the beginning or (for
//     nouns) after leading modifiers that are dropped, and not ending before a "and"/"or".
//
// A phrase is complete if it has a head word fitting the part of speech and does not end with a
// determiner, preposition, conjunction, pronoun or auxiliary (nor, for nouns, with an adjective).
func hintFromGloss(gloss, wordNorm, pos, lang string) string {
	g := strings.TrimSpace(gloss)
	low := strings.ToLower(g)
	for _, p := range badGlossPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	g = trimGloss(stripParens(g))
	if g == "" {
		return ""
	}
	var out string
	if hasRelativeComma(g) {
		if w, ok := rewriteWer(g); ok {
			g = w
		}
		g = trimGloss(g)
		if len(g) <= maxHintLen && len(strings.Fields(g)) <= maxHintWords {
			out = g
		}
	} else {
		if f := strings.Fields(g); len(f) > 1 && leadingArticles[lang][strings.ToLower(f[0])] {
			g = strings.TrimSpace(g[len(f[0]):])
		}
		out = compactGloss(g, kindOfPos(pos), lang)
	}
	out = trimGloss(out)
	if out == "" || utf8.RuneCountInString(out) < 2 || len(out) > maxHintLen || len(strings.Fields(out)) > maxHintWords {
		return ""
	}
	low = strings.ToLower(out)
	for _, p := range badGlossPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	if strings.Contains(low, wordNorm) && len(wordNorm) >= 4 {
		return ""
	}
	if isWeakHint(out) {
		return ""
	}
	return out
}

type glossText struct {
	rs   []rune
	toks []sentenceToken
	tags []string
	kind headKind
	lang string
}

// germanNoun: the gloss of a German noun is a noun phrase whose head noun is its last word.
func (g *glossText) germanNoun() bool { return g.lang == "de" && g.kind == kindNoun }

func (g *glossText) isWord(k int) bool {
	for _, r := range g.toks[k].Text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

func (g *glossText) isComma(k int) bool { return g.toks[k].Text == "," }

func (g *glossText) text(i, j int) string { return string(g.rs[g.toks[i].Start:g.toks[j].End]) }

// startOK: a phrase may start at word i (not in the middle of "slow-moving" or "don't").
func (g *glossText) startOK(i int) bool {
	return i == 0 || g.toks[i].Start > g.toks[i-1].End || g.isComma(i-1)
}

// endOK: a phrase may end at word j, and the next word does not continue a coordination ("and", "or").
func (g *glossText) endOK(j int) bool {
	if j+1 >= len(g.toks) {
		return true
	}
	if g.toks[j+1].Start == g.toks[j].End && !g.isComma(j+1) {
		return false
	}
	for k := j + 1; k < len(g.toks); k++ {
		if g.isWord(k) {
			return g.tags[k] != postag.CCONJ
		}
	}
	return true
}

func (g *glossText) fits(i, j int) bool {
	s := g.text(i, j)
	return len(s) <= maxHintLen && len(strings.Fields(s)) <= maxHintWords
}

func (g *glossText) heads() []string {
	switch g.kind {
	case kindNoun:
		return []string{postag.NOUN, postag.PROPN}
	case kindVerb:
		return []string{postag.VERB, postag.AUX}
	case kindAdj:
		return []string{postag.ADJ, postag.VERB, postag.NOUN, postag.PROPN}
	case kindAdv:
		return []string{postag.ADV, postag.ADJ, postag.VERB, postag.NOUN, postag.PROPN}
	}
	return []string{postag.NOUN, postag.PROPN, postag.VERB, postag.ADJ, postag.ADV}
}

// complete reports whether tokens i..j (words at both ends) are a complete phrase.
func (g *glossText) complete(i, j int) bool {
	heads := g.heads()
	head := false
	first, last, prev, lastK := "", "", "", -1
	for k := i; k <= j; k++ {
		if !g.isWord(k) {
			continue
		}
		t := g.tags[k]
		if first == "" {
			first = t
		}
		prev, last, lastK = last, t, k
		for _, h := range heads {
			if t == h {
				head = true
			}
		}
	}
	if !head || first == postag.CCONJ || first == postag.PUNCT {
		return false
	}
	if g.germanNoun() {
		// The head noun ends the phrase (capitalised nominalisations count: "zum Schneiden").
		first0, _ := utf8.DecodeRuneInString(g.text(lastK, lastK))
		if last != postag.NOUN && last != postag.PROPN && !unicode.IsUpper(first0) {
			return false
		}
	}
	if first == postag.ADP {
		// A bare prepositional phrase is no definition. A German noun phrase may open with one if a
		// modifier directly precedes its head noun: "von einer Lichtquelle ausgehender Strahl".
		if !(g.lang == "de" && (g.kind == kindNoun || g.kind == kindOther)) || (prev != postag.ADJ && prev != postag.VERB) {
			return false
		}
	}
	switch last {
	case postag.DET, postag.ADP, postag.CCONJ, postag.SCONJ, postag.PRON, postag.AUX, postag.PART, postag.PUNCT, postag.SYM:
		return false
	case postag.ADJ, postag.ADV:
		return g.kind != kindNoun
	}
	return true
}

// canDrop reports whether the words before word i may be dropped as leading modifiers.
func (g *glossText) canDrop(i int) bool {
	for k := 0; k < i; k++ {
		if !g.isWord(k) {
			continue
		}
		switch g.tags[k] {
		case postag.ADJ, postag.ADV, postag.DET, postag.CCONJ:
			if g.kind != kindNoun {
				return false
			}
		case postag.PART:
			if g.kind != kindVerb {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// compactGloss returns the complete phrase for a cleaned gloss, or "" (see hintFromGloss).
func compactGloss(s string, kind headKind, lang string) string {
	if s == "" {
		return ""
	}
	tagger, err := postag.Load(lang)
	if err != nil || tagger == nil {
		// Without a tagger there is no telling a phrase from a fragment: only a short gloss is safe.
		if len(s) <= maxHintLen && len(strings.Fields(s)) <= maxHintWords {
			return s
		}
		return ""
	}
	// A gloss is a phrase, not a sentence: "To delay" starts in lower case unless it is a name.
	rs := []rune(s)
	lowered := false
	if lang == "en" && len(rs) > 1 && unicode.IsUpper(rs[0]) && unicode.IsLower(rs[1]) {
		rs[0] = unicode.ToLower(rs[0])
		lowered = true
	}
	toks := tokenizeSentence(string(rs))
	words := make([]string, len(toks))
	for i, t := range toks {
		words[i] = t.Text
	}
	g := &glossText{rs: rs, toks: toks, tags: tagger.Tag(words), kind: kind, lang: lang}
	if len(toks) == 0 || !g.isWord(0) {
		return ""
	}
	if lowered && g.tags[0] == postag.PROPN {
		rs[0] = unicode.ToUpper(rs[0])
	}
	var w []int // word tokens
	for k := range toks {
		if g.isWord(k) {
			w = append(w, k)
		}
	}
	// Comma-separated items.
	var pieces [][2]int
	for _, k := range w {
		if n := len(pieces); n > 0 && !g.hasCommaBetween(pieces[n-1][1], k) {
			pieces[n-1][1] = k
		} else {
			pieces = append(pieces, [2]int{k, k})
		}
	}
	i0 := pieces[0][0]
	for n := len(pieces); n >= 1; n-- {
		j := pieces[n-1][1]
		if !g.fits(i0, j) {
			continue
		}
		ok := false
		if n == len(pieces) {
			ok = g.complete(i0, j)
		} else {
			ok = true
			for p := 0; p < n && ok; p++ {
				ok = g.complete(pieces[p][0], pieces[p][1])
				if p > 0 {
					switch g.tags[pieces[p][0]] {
					case postag.NOUN, postag.PROPN, postag.ADJ, postag.VERB:
					default:
						ok = false
					}
				}
			}
		}
		if ok {
			return g.text(i0, j)
		}
	}
	// Compress: keep the most from the start, dropping leading modifiers only if that is needed.
	for _, i := range w {
		if !g.startOK(i) || !g.canDrop(i) {
			continue
		}
		for x := len(w) - 1; x >= 0; x-- {
			j := w[x]
			if j < i || !g.endOK(j) || !g.fits(i, j) || !g.complete(i, j) {
				continue
			}
			return g.text(i, j)
		}
	}
	// German noun phrases end in their head noun: keep the longest complete suffix that starts at a
	// comma-separated item ("in Afrika lebendes, hundeähnliches Raubtier" gives "hundeähnliches Raubtier").
	if g.germanNoun() && len(pieces) > 1 {
		j := pieces[len(pieces)-1][1]
		for p := 1; p < len(pieces); p++ {
			if i := pieces[p][0]; g.fits(i, j) && g.complete(i, j) {
				return g.text(i, j)
			}
		}
	}
	return ""
}

func (g *glossText) hasCommaBetween(a, b int) bool {
	for k := a + 1; k < b; k++ {
		if g.isComma(k) {
			return true
		}
	}
	return false
}
