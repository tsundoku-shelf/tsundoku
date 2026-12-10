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
	deForeignRe  = regexp.MustCompile(`\s*\^\([^)]*\)`)
	deParenRe    = regexp.MustCompile(`\s*\([^()]*\)`)
	deCompoundR  = regexp.MustCompile(`(?i)(?:kompositum|zusammensetzung|zusammengesetzt|gebildet|wortverbindung|zusammenrückung|zusammenbildung)\b(.*)`)
	deDerivR     = regexp.MustCompile(`^(?:\p{L}+:\s+)?(?:Ableitung|Derivation|Konversion|Substantivierung|Adjektivierung|Verbalisierung)\b(.*)`)
	deTokenRe    = regexp.MustCompile(`-?\p{L}[\p{L}]*-?`)
	deAffixTokRe = regexp.MustCompile(`(?:^|\s)(-\p{L}+|\p{L}+-)(?:[\s,.;]|$)`)
	deVerbzusatz = regexp.MustCompile(`(?:der|die|das)?\s*(?:Partikel|Präposition|Adverb)\s+(\p{L}+)\s+als\s+Verbzusatz`)
	deCompCutR   = regexp.MustCompile(`\s(?:mit|durch|wobei|plus|seit|ursprünglich|später|ersetzt|bzw|beziehungsweise|oder|und\s+zwar)\s|[;:]|\.(?:\s|$)`)
	deDerivCutR  = regexp.MustCompile(`\s(?:mit|durch|entlehnt|seit|von\s+lateinisch|zu\s+lateinisch)\s|[,;:]|\.(?:\s|$)`)
	deLangRe     = regexp.MustCompile(`(?i)\b(?:lateinisch|griechisch|französisch|englisch|italienisch|spanisch|niederländisch|arabisch|russisch|polnisch|tschechisch|schwedisch|dänisch|norwegisch|türkisch|persisch|hebräisch|japanisch|chinesisch|portugiesisch|mittelhochdeutsch|althochdeutsch|altgriechisch|altnordisch|jiddisch|romani|ungarisch|\w+(?:en|em|er|es)\s+(?:Lateinisch|Griechisch|Französisch|Englisch|Italienisch))\w*`)
)

var deSkip = map[string]bool{
	"und": true, "sowie": true, "den": true, "dem": true, "der": true, "die": true, "das": true, "des": true,
	"einem": true, "einer": true, "einen": true, "ein": true, "eine": true, "eines": true, "zum": true,
	"zur": true, "vom": true, "von": true, "aus": true, "mit": true, "ii": true, "i": true, "zu": true,
	"dessen": true, "deren": true, "sich": true, "als": true, "im": true, "in": true, "an": true, "auf": true,
	"verb": true, "verbs": true, "verben": true, "substantiv": true, "substantive": true, "substantiven": true,
	"substantivs": true, "adjektiv": true, "adjektive": true, "adjektiven": true, "adjektivs": true,
	"adverb": true, "adverbs": true, "stamm": true, "wortstamm": true, "wort": true, "wortes": true,
	"nomen": true, "partizip": true, "infinitiv": true, "verbstamm": true, "präsens": true, "perfekt": true,
	"präteritum": true, "ableitung": true, "derivation": true, "wortbildung": true, "bestimmungswort": true,
	"grundwort": true, "wörter": true, "wörtern": true, "zusammen": true, "oder": true, "femininum": true,
	"femininums": true, "maskulinum": true, "neutrum": true, "wurzel": true, "verbzusatz": true, "adjektivstamm": true,
	"substantivstamm": true, "nominalstamm": true, "präposition": true, "partikel": true, "pronomen": true,
	"zahlwort": true, "numerale": true, "personalpronomen": true, "ersten": true, "zweiten": true,
	"männlichen": true, "weiblichen": true, "form": true, "zusammengesetzt": true, "gebildet": true,
	"determinativkompositum": true, "kompositum": true, "zusammensetzung": true, "von,": true, "nach": true,
	"für": true, "bei": true, "auch": true, "wortgruppe": true, "lexem": true, "morphem": true, "stammes": true,
	"abgeleitet": true, "konversion": true, "substantivierung": true, "implizite": true, "explizite": true,
	"nominalisierung": true, "grundform": true, "gleichen": true, "gleichlautenden": true, "beiden": true,
	"zwei": true, "gebundenen": true, "umlaut": true, "gebundene": true, "drei": true, "ersatz": true, "dativ": true, "genitiv": true, "plural": true, "singular": true,
}

// germanFormations reads the "Herkunft" text of a German entry.
func germanFormations(text string) []formation {
	text = strings.NewReplacer("‚", "", "’", "", "„", "", "“", "", "'", "", "\u00a0", " ", "\n", " ").Replace(text)
	var out []formation
	for _, sent := range splitSentences(text) {
		foreign := deForeignRe.MatchString(sent) // a word of another language: no analysis
		sent = deForeignRe.ReplaceAllString(sent, "")
		for deParenRe.MatchString(sent) {
			sent = deParenRe.ReplaceAllString(sent, "")
		}
		sent = strings.TrimSpace(strings.Join(strings.Fields(sent), " "))
		sent = strings.TrimPrefix(sent, "strukturell: ")
		if sent == "" || foreign {
			continue
		}
		if f, ok := germanCompound(sent); ok {
			out = append(out, f)
		} else if f, ok := germanDerivation(sent); ok {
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

// germanCompound: "Determinativkompositum aus den Substantiven Spirale und Arm", "Determinativkompositum
// (Zusammensetzung) von Substantiv Straße, Fugenelement -n und Substantiv Bahn", "gebildet aus der
// Partikel ab als Verbzusatz und dem Verb brechen". The trigger must stand at the start.
func germanCompound(s string) (formation, bool) {
	loc := deCompoundR.FindStringSubmatchIndex(s)
	if loc == nil || loc[0] > 20 {
		return formation{}, false
	}
	rest := s[loc[2]:]
	if l := deCompCutR.FindStringIndex(" " + rest); l != nil && l[0] > 0 {
		rest = (" " + rest)[1:l[0]]
	}
	if deLangRe.MatchString(rest) {
		return formation{}, false
	}
	var f formation
	rest = deVerbzusatz.ReplaceAllString(rest, " -$1- ")
	toks := deTokenRe.FindAllString(rest, -1)
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		low := strings.ToLower(strings.Trim(tok, "-"))
		if strings.HasPrefix(low, "fugen") {
			if i+1 < len(toks) && (strings.HasPrefix(toks[i+1], "-") || len([]rune(toks[i+1])) <= 3) && !deSkip[strings.ToLower(toks[i+1])] {
				i++
			}
			continue
		}
		if deSkip[low] {
			continue
		}
		w, affix := cleanPart(tok)
		if w == "" {
			continue
		}
		if affix {
			f.affixes = append(f.affixes, w)
		} else {
			f.parts = append(f.parts, w)
		}
	}
	return f, len(f.parts) >= 2 || (len(f.parts) == 1 && len(f.affixes) >= 1)
}

// germanDerivation: "Ableitung zum Verb erforschen mit dem Derivatem un-", "Ableitung (Derivation) zum
// Substantiv Nagel", "Ableitung zu brechen mit dem Derivatem zer-", "Substantivierung des Grußworts hallo".
// The base is the last word before "mit" (or the end), affixes are the hyphenated words after it.
func germanDerivation(s string) (formation, bool) {
	m := deDerivR.FindStringSubmatch(s)
	if m == nil {
		return formation{}, false
	}
	rest := m[1]
	region := rest
	if l := deDerivCutR.FindStringIndex(" " + rest); l != nil && l[0] > 0 {
		region = (" " + rest)[1:l[0]]
	}
	if deLangRe.MatchString(region) {
		return formation{}, false
	}
	var f formation
	for _, tok := range deTokenRe.FindAllString(region, -1) {
		if strings.HasPrefix(tok, "-") || strings.HasSuffix(tok, "-") || deSkip[strings.ToLower(tok)] {
			continue
		}
		f.parts = []string{tok} // the last one counts
	}
	if len(f.parts) == 0 || len([]rune(f.parts[0])) < 3 {
		return formation{}, false
	}
	for _, am := range deAffixTokRe.FindAllStringSubmatch(rest, -1) {
		if w, _ := cleanPart(am[1]); w != "" {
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
