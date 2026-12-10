package dictionary

import (
	"strings"
	"unicode"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

// Context-aware reading choice: the part-of-speech tagger (package postag) says what a word is in its
// sentence, and the readings of the dictionary (headwords and lemmas of forms) of that part of speech
// win. This file maps the tags to the parts of speech of the dictionaries and cuts sentences into tokens.

// uposToPos maps a UPOS tag to the names Wiktionary dumps use for parts of speech: the English
// wiktextract names ("noun", "adj", "prep"...) and the German ones the German Wiktionary may use.
var uposToPos = map[string][]string{
	postag.VERB:  {"verb"},
	postag.AUX:   {"verb"},
	postag.ADJ:   {"adj", "adjective", "adjektiv"},
	postag.NOUN:  {"noun", "substantiv"},
	postag.PROPN: {"name", "proper noun", "proper-noun", "eigenname", "noun", "substantiv"},
	postag.PRON:  {"pron", "pronoun", "pronomen"},
	postag.DET:   {"det", "determiner", "article", "artikel", "pron", "pronoun", "pronomen"},
	postag.ADV:   {"adv", "adverb"},
	postag.ADP:   {"prep", "preposition", "präposition", "postp", "postposition", "contraction"},
	postag.CCONJ: {"conj", "conjunction", "konjunktion"},
	postag.SCONJ: {"conj", "conjunction", "konjunktion"},
	postag.NUM:   {"num", "numeral", "numerale"},
	postag.PART:  {"particle", "partikel"},
	postag.INTJ:  {"intj", "interjection", "interjektion"},
}

// posFits reports whether one of the parts of speech of a lemma's entries is what the tag says.
func posFits(upos string, poses []string) bool {
	names := uposToPos[upos]
	if len(names) == 0 {
		return false
	}
	for _, p := range poses {
		p = strings.ToLower(strings.TrimSpace(p))
		for _, n := range names {
			if p == n {
				return true
			}
		}
	}
	return false
}

// sentenceToken is a word or punctuation mark of a sentence; Start is its position in characters
// (Unicode code points), End the position after it.
type sentenceToken struct {
	Text       string
	Start, End int
}

// tokenizeSentence cuts a sentence the way a text segmenter (Intl.Segmenter, ICU) does for the
// purpose of tagging: runs of letters and digits are words, an apostrophe between letters stays inside
// ("don't"), and every other non-space character is a token of its own.
func tokenizeSentence(s string) []sentenceToken {
	rs := []rune(s)
	var out []sentenceToken
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) }
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case isWord(r):
			j := i + 1
			for j < len(rs) {
				if isWord(rs[j]) {
					j++
				} else if (rs[j] == '\'' || rs[j] == '’') && j+1 < len(rs) && isWord(rs[j+1]) {
					j += 2
				} else if (rs[j] == '.' || rs[j] == ',') && unicode.IsDigit(rs[j-1]) && j+1 < len(rs) && unicode.IsDigit(rs[j+1]) {
					j += 2
				} else {
					break
				}
			}
			out = append(out, sentenceToken{string(rs[i:j]), i, j})
			i = j
		default:
			out = append(out, sentenceToken{string(r), i, i + 1})
			i++
		}
	}
	return out
}

// taggedSentence is a sentence cut into tokens and tagged.
type taggedSentence struct {
	toks []sentenceToken
	tags []string // nil without a tagger for the language
}

func (s *Store) tagSentence(sentence string) *taggedSentence {
	if strings.TrimSpace(sentence) == "" {
		return nil
	}
	ts := &taggedSentence{toks: tokenizeSentence(sentence)}
	if t, err := postag.Load(s.lang); err == nil && t != nil {
		words := make([]string, len(ts.toks))
		for i, tk := range ts.toks {
			words[i] = tk.Text
		}
		ts.tags = t.Tag(words)
	}
	return ts
}

// indexOf finds the token of the word asked for: the one at the character offset (if it is the word),
// otherwise the first token that normalises to the same key. -1 if there is none.
func (ts *taggedSentence) indexOf(norm string, offset int) int {
	if offset >= 0 {
		for i, tk := range ts.toks {
			if offset >= tk.Start && offset < tk.End && Normalize(tk.Text) == norm {
				return i
			}
		}
	}
	for i, tk := range ts.toks {
		if Normalize(tk.Text) == norm {
			return i
		}
	}
	return -1
}
