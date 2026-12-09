// Package postag is a small part-of-speech tagger for German and English: an averaged perceptron in
// the style of Honnibal's / NLTK's PerceptronTagger. Tokens are tagged greedily from left to right,
// the features are the word, its suffixes and prefix, its shape, the neighbouring words and the two
// previous tags. The tags are Universal Dependencies UPOS tags.
//
// The models are trained offline by cmd/train-postag from UD German-GSD and UD English-EWT (both
// CC BY-SA 4.0, see models/NOTICE.md), committed as models/<lang>.bin.gz and embedded here, so the
// server needs no download. A model is loaded lazily, once.
package postag

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// UPOS tags (https://universaldependencies.org/u/pos/).
const (
	ADJ   = "ADJ"
	ADP   = "ADP"
	ADV   = "ADV"
	AUX   = "AUX"
	CCONJ = "CCONJ"
	DET   = "DET"
	INTJ  = "INTJ"
	NOUN  = "NOUN"
	NUM   = "NUM"
	PART  = "PART"
	PRON  = "PRON"
	PROPN = "PROPN"
	PUNCT = "PUNCT"
	SCONJ = "SCONJ"
	SYM   = "SYM"
	VERB  = "VERB"
	X     = "X"
)

// Tagger assigns a UPOS tag to each token of a sentence.
type Tagger struct {
	tags    []string           // class index -> tag
	weights map[string][]int16 // feature -> weight per class (quantised, see scale)
	scale   float32
	tagdict map[string]uint8 // lowercase word -> tag, for words that are (nearly) always tagged the same
}

// Tag returns the UPOS tag of every token. Tokens are the words and punctuation marks of one
// sentence in order, as a segmenter produces them (no whitespace tokens).
func (t *Tagger) Tag(tokens []string) []string {
	out := make([]string, len(tokens))
	if len(tokens) == 0 {
		return out
	}
	ctx := newContext(tokens)
	var prev, prev2 uint8 = startTag, startTag
	scores := make([]float32, len(t.tags))
	var feats []string
	for i := range tokens {
		var tag uint8
		if p, ok := t.fixed(tokens[i]); ok {
			tag = p
		} else if d, ok := t.tagdict[ctx.norm[i]]; ok {
			tag = d
		} else {
			feats = ctx.features(feats[:0], i, prev, prev2, t.tagName)
			tag = t.predict(feats, scores)
		}
		out[i] = t.tags[tag]
		prev2, prev = prev, tag
	}
	return out
}

const startTag = 255

func (t *Tagger) tagName(c uint8) string {
	if c == startTag {
		return "-S-"
	}
	return t.tags[c]
}

// fixed tags punctuation marks without looking at the model.
func (t *Tagger) fixed(tok string) (uint8, bool) {
	if isPunct(tok) {
		return t.index(PUNCT)
	}
	return 0, false
}

func (t *Tagger) index(tag string) (uint8, bool) {
	for i, x := range t.tags {
		if x == tag {
			return uint8(i), true
		}
	}
	return 0, false
}

func (t *Tagger) predict(feats []string, scores []float32) uint8 {
	for i := range scores {
		scores[i] = 0
	}
	for _, f := range feats {
		w := t.weights[f]
		for c, v := range w {
			scores[c] += float32(v)
		}
	}
	best := 0
	for c := 1; c < len(scores); c++ {
		if scores[c] > scores[best] {
			best = c
		}
	}
	return uint8(best)
}

// context is the per-sentence data the features are computed from.
type context struct {
	toks  []string
	norm  []string // normalised words (lowercase, digits collapsed)
	shape []string
}

func newContext(tokens []string) *context {
	c := &context{toks: tokens, norm: make([]string, len(tokens)), shape: make([]string, len(tokens))}
	for i, t := range tokens {
		c.norm[i] = normWord(t)
		c.shape[i] = wordShape(t)
	}
	return c
}

// normWord lowercases a word; numbers become "!NUM", other punctuation keeps a coarse form.
func normWord(w string) string {
	if isPunct(w) {
		switch w {
		case "„", "“", "”", "«", "»", "‚", "‘", "’", "'", "`", "\"":
			return "!QUOTE"
		}
		return w
	}
	if isNumber(w) {
		return "!NUM"
	}
	w = strings.ReplaceAll(w, "’", "'")
	return strings.ToLower(w)
}

func isPunct(w string) bool {
	if w == "" {
		return false
	}
	for _, r := range w {
		if !unicode.IsPunct(r) {
			return false
		}
	}
	return true
}

func isNumber(w string) bool {
	digits := false
	for _, r := range w {
		switch {
		case unicode.IsDigit(r):
			digits = true
		case r == '.' || r == ',' || r == '-' || r == '/' || r == ':' || r == '%':
		default:
			return false
		}
	}
	return digits
}

// wordShape is a coarse description: Xx (capitalised), x (lower), X (upper), d (digits), mixed, - other.
func wordShape(w string) string {
	if w == "" {
		return "-"
	}
	var up, low, dig int
	first, _ := utf8.DecodeRuneInString(w)
	for _, r := range w {
		switch {
		case unicode.IsUpper(r):
			up++
		case unicode.IsLower(r):
			low++
		case unicode.IsDigit(r):
			dig++
		}
	}
	switch {
	case dig > 0 && up+low == 0:
		return "d"
	case dig > 0:
		return "alnum"
	case up == 0 && low == 0:
		return "-"
	case up == 0:
		return "x"
	case low == 0 && up > 1:
		return "X"
	case unicode.IsUpper(first) && up == 1:
		return "Xx"
	default:
		return "mixed"
	}
}

func suffix(w string, n int) string {
	r := []rune(w)
	if len(r) <= n {
		return w
	}
	return string(r[len(r)-n:])
}

func prefix(w string, n int) string {
	r := []rune(w)
	if len(r) <= n {
		return w
	}
	return string(r[:n])
}

// features returns the feature strings of token i given the two previous tags.
func (c *context) features(dst []string, i int, prev, prev2 uint8, name func(uint8) string) []string {
	w := c.norm[i]
	add := func(parts ...string) {
		dst = append(dst, strings.Join(parts, "|"))
	}
	p1, p2 := name(prev), name(prev2)
	prevW, prev2W, nextW, next2W := "-S-", "-S2-", "-E-", "-E2-"
	prevShape, nextShape := "-S-", "-E-"
	if i > 0 {
		prevW, prevShape = c.norm[i-1], c.shape[i-1]
	}
	if i > 1 {
		prev2W = c.norm[i-2]
	}
	if i+1 < len(c.toks) {
		nextW, nextShape = c.norm[i+1], c.shape[i+1]
	}
	if i+2 < len(c.toks) {
		next2W = c.norm[i+2]
	}
	sh := c.shape[i]
	add("bias")
	add("w", w)
	add("s1", suffix(w, 1))
	add("s2", suffix(w, 2))
	add("s3", suffix(w, 3))
	add("s4", suffix(w, 4))
	add("p1", prefix(w, 1))
	add("p3", prefix(w, 3))
	add("sh", sh)
	add("sh+start", sh, boolStr(i == 0))
	add("sh+s3", sh, suffix(w, 3))
	add("t-1", p1)
	add("t-2", p2)
	add("t-1,t-2", p1, p2)
	add("t-1,w", p1, w)
	add("t-1,sh", p1, sh)
	add("t-1,sh,s3", p1, sh, suffix(w, 3))
	add("t-1,t-2,w", p1, p2, w)
	add("w-1", prevW)
	add("w-1,w", prevW, w)
	add("w-1,s3", prevW, suffix(w, 3))
	add("s3-1", suffix(prevW, 3))
	add("w-2", prev2W)
	add("w+1", nextW)
	add("w,w+1", w, nextW)
	add("s3+1", suffix(nextW, 3))
	add("w+2", next2W)
	add("sh-1", prevShape)
	add("sh+1", nextShape)
	add("sh,sh+1", sh, nextShape)
	add("sh-1,sh", prevShape, sh)
	return dst
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
