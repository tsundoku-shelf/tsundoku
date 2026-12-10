package dictionary

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Word formation: which parts a headword is made of, taken from the etymology data of Wiktionary
// (English: etymology_templates; German: the "Herkunft" text). Stored in parts(word_norm, part_norm,
// kind, grp): kind is "part" (member of a compound, base of a derivation or conversion, verb of a
// participle) or "affix" (prefix, suffix, linking element); grp numbers the analyses of a word, so that
// alternative analyses stay apart. effective.go uses them to tell transparent words from opaque ones.

const (
	kindPart  = "part"
	kindAffix = "affix"
)

// formation is one analysis of a word: its parts and affixes.
type formation struct {
	parts, affixes []string
}

// recTemplate is an item of etymology_templates of an English record.
type recTemplate struct {
	Name string                     `json:"name"`
	Args map[string]json.RawMessage `json:"args"`
}

func (t recTemplate) arg(k string) string {
	var s string
	if raw, ok := t.Args[k]; ok && json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

// cleanPart removes inline modifiers and hyphens of an affix; affix reports if it was one.
func cleanPart(p string) (word string, affix bool) {
	if i := strings.IndexAny(p, "<"); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "-") || strings.HasSuffix(p, "-") {
		affix = true
	}
	return strings.Trim(p, "-"), affix
}

// englishFormations reads the word-formation templates of an English entry.
func englishFormations(ts []recTemplate, lang string) []formation {
	var out []formation
	for _, t := range ts {
		var first, last string // which end is an affix by position
		switch strings.ToLower(t.Name) {
		case "compound", "com", "surf", "surface analysis", "blend", "affix", "af":
		case "prefix", "pre":
			first = "affix"
		case "suffix", "suf":
			last = "affix"
		case "confix", "con":
			first, last = "affix", "affix"
		default:
			continue
		}
		if l := t.arg("1"); l != "" && l != lang {
			continue
		}
		var raw []string
		for i := 2; i < 12; i++ {
			a := t.arg(fmt.Sprint(i))
			if a == "" {
				break
			}
			raw = append(raw, a)
		}
		if len(raw) < 2 {
			continue
		}
		var f formation
		valid := true
		for i, r := range raw {
			w, affix := cleanPart(r)
			if (i == 0 && first != "") || (i == len(raw)-1 && last != "") {
				affix = true
			}
			if w == "" || strings.ContainsAny(w, ": \t") {
				valid = false
				break
			}
			if affix {
				f.affixes = append(f.affixes, w)
			} else {
				f.parts = append(f.parts, w)
			}
		}
		if valid && len(f.parts) > 0 {
			out = append(out, f)
		}
	}
	return out
}

var (
	deWordRe    = `\p{L}[\p{L}\-]*`
	deKinds     = `(?:Verb|Verbs|Verben|Substantiv|Substantivs|Substantive|Substantiven|Adjektiv|Adjektivs|Adjektive|Adjektiven|Adverb|Adverbs|Nomen|Wort|Wortes|Stamm|Wortstamm|Verbstamm|Partizip|Infinitiv)`
	deCompoundR = regexp.MustCompile(`(?i)(?:kompositum|zusammensetzung|zusammengesetzt|zusammenrückung|zusammenbildung)[^.;]*?\baus\b\s*(.*)`)
	deBaseR     = regexp.MustCompile(`\b` + deKinds + `\s+(?:(?:II|I|2|1)\s+)?(` + deWordRe + `)`)
	deAffixR    = regexp.MustCompile(`(?:^|[\s(,])(-\p{L}+|\p{L}+-)(?:[\s),.;]|$)`)
	deTriggerR  = regexp.MustCompile(`(?i)\b(?:ableitung|derivation|abgeleitet|konversion|substantivierung|substantiviert|partizip|adjektivierung)`)
	deFugenR    = regexp.MustCompile(`(?i)fugen`)
	deCutR      = regexp.MustCompile(`\s(?:mit|unter|durch|wobei|plus|von)\s|[(;]|\.(?:\s|$)`)
)

var deSkip = map[string]bool{
	"und": true, "sowie": true, "den": true, "dem": true, "der": true, "die": true, "das": true, "des": true,
	"einem": true, "einer": true, "einen": true, "ein": true, "eine": true, "eines": true, "zum": true,
	"zur": true, "vom": true, "von": true, "aus": true, "mit": true, "dem,": true, "ii": true, "i": true,
	"dessen": true, "deren": true, "sich": true, "als": true, "zu": true, "im": true, "in": true,
	"verb": true, "verbs": true, "verben": true, "substantiv": true, "substantive": true, "substantiven": true,
	"substantivs": true, "adjektiv": true, "adjektive": true, "adjektiven": true, "adjektivs": true,
	"adverb": true, "adverbs": true, "stamm": true, "wortstamm": true, "wort": true, "wortes": true,
	"nomen": true, "partizip": true, "infinitiv": true, "verbstamm": true, "präsens": true, "perfekt": true,
	"präteritum": true, "ableitung": true, "derivation": true, "wortbildung": true, "bestimmungswort": true,
	"grundwort": true, "wörtern": true, "wörter": true, "wörtern,": true, "zusammen": true, "oder": true,
}

// germanFormations reads the "Herkunft" text of a German entry.
func germanFormations(text string) []formation {
	text = strings.NewReplacer("‚", "", "’", "", "„", "", "“", "", "'", "", " ", " ", "\n", " ").Replace(text)
	text = strings.Join(strings.Fields(text), " ")
	var out []formation
	for _, sent := range splitSentences(text) {
		if f, ok := germanCompound(sent); ok {
			out = append(out, f)
			continue
		}
		if f, ok := germanDerivation(sent); ok {
			out = append(out, f)
		}
	}
	return out
}

func splitSentences(t string) []string {
	var out []string
	for _, s := range regexp.MustCompile(`\.\s+(?:\p{Lu})`).Split(t, -1) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// germanCompound: "Determinativkompositum aus den Substantiven Spirale und Arm", "... aus dem
// Adjektiv klein und dem Substantiv Od mit dem Fugenelement -s".
func germanCompound(s string) (formation, bool) {
	m := deCompoundR.FindStringSubmatch(s)
	if m == nil {
		return formation{}, false
	}
	rest := m[1]
	if loc := deCutR.FindStringIndex(" " + rest); loc != nil && loc[0] > 0 {
		rest = (" " + rest)[1:loc[0]]
	}
	if loc := deFugenR.FindStringIndex(rest); loc != nil {
		rest = rest[:loc[0]]
	}
	var f formation
	for _, tok := range regexp.MustCompile(deWordRe).FindAllString(rest, -1) {
		if deSkip[strings.ToLower(tok)] {
			continue
		}
		w, affix := cleanPart(tok)
		if w == "" {
			continue
		}
		if affix || strings.HasSuffix(tok, "-") || strings.HasPrefix(tok, "-") {
			f.affixes = append(f.affixes, w)
		} else {
			f.parts = append(f.parts, w)
		}
	}
	// A compound has at least two members; one single token is something else.
	return f, len(f.parts) >= 2
}

// germanDerivation: "Ableitung zum Verb erforschen mit dem Derivatem un-", "Ableitung (Derivation) zum
// Substantiv Nagel", "Partizip II von erforschen", "Konversion des Verbs ...".
func germanDerivation(s string) (formation, bool) {
	loc := deTriggerR.FindStringIndex(s)
	if loc == nil {
		return formation{}, false
	}
	s = s[loc[0]:]
	var f formation
	// "Partizip II/Perfekt von X", "Partizip Präsens des Verbs X"
	if pm := regexp.MustCompile(`(?i)^partizip(?:\s+(?:II|I|1|2|Perfekt|Präsens|Präteritum|Partizip))?\s+(?:des\s+Verbs\s+|vom\s+Verb\s+|von\s+|des\s+)(\p{L}+)`).FindStringSubmatch(s); pm != nil && !deSkip[strings.ToLower(pm[1])] {
		f.parts = append(f.parts, pm[1])
		return f, true
	}
	for _, m := range deBaseR.FindAllStringSubmatch(s, -1) {
		w := m[1]
		if deSkip[strings.ToLower(w)] || strings.HasSuffix(w, "-") || strings.HasPrefix(w, "-") {
			continue
		}
		f.parts = append(f.parts, w)
		break
	}
	if len(f.parts) == 0 {
		return f, false
	}
	for _, m := range deAffixR.FindAllStringSubmatch(s, -1) {
		if w, _ := cleanPart(m[1]); w != "" {
			f.affixes = append(f.affixes, w)
		}
	}
	return f, true
}

// formationsOf collects the analyses of a record.
func formationsOf(rc *rec, lang string) []formation {
	switch lang {
	case "en":
		return englishFormations(rc.EtymologyTemplates, lang)
	case "de":
		var out []formation
		texts := rc.EtymologyTexts
		if rc.EtymologyText != "" {
			texts = append([]string{rc.EtymologyText}, texts...)
		}
		for _, t := range texts {
			out = append(out, germanFormations(t)...)
		}
		return out
	}
	return nil
}
