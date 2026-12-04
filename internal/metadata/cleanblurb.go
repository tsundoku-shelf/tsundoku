package metadata

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CleanBlurb removes the advertising from a blurb (the text a publisher or shop prints about a book)
// so that what is left describes the book: bestseller claims, "the book of the series", review quotes,
// "Dies ist der erste Band der ...", lists of the other volumes, prices and ISBNs. It works on plain
// text as PlainText makes it (paragraphs separated by a blank line) and knows German and English;
// lang (ISO 639-1, "" if unknown) only switches off the patterns of the other of the two.
//
// It is conservative: it cuts whole sentences and paragraphs that match a pattern, never anything
// else, and when it would remove more than 70% of the text (or all of it) it returns the text as it
// was. A summary that is a plot summary needs no cleaning; providers mark those with SummaryPlot and
// Common.fields skips them.
func CleanBlurb(text, lang string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	lang = strings.ToLower(lang)
	var out []string
	inList := false // after "Alle Bände der Serie:" the titles follow, one per paragraph
	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if matchesAny(listHeading, para, lang) {
			inList = true
			continue
		}
		if inList {
			if looksLikeProse(para) {
				inList = false
			} else {
				continue
			}
		}
		if matchesAny(dropParagraph, para, lang) || isReviewQuote(para) {
			continue
		}
		para = quoteSuffix.ReplaceAllString(para, "")
		var keep []string
		for _, s := range splitSentences(para) {
			if s = cleanSentence(s, lang); s != "" {
				keep = append(keep, s)
			}
		}
		if p := strings.Join(keep, " "); p != "" {
			out = append(out, p)
		}
	}
	res := strings.Join(out, "\n\n")
	if res == "" || utf8.RuneCountInString(res)*10 < utf8.RuneCountInString(text)*3 {
		return text
	}
	return res
}

// pattern is a regular expression for one language ("" = both).
type pattern struct {
	lang string
	re   *regexp.Regexp
}

func p(lang, re string) pattern { return pattern{lang, regexp.MustCompile(`(?i)` + re)} }

func matchesAny(ps []pattern, s, lang string) bool {
	for _, p := range ps {
		if (p.lang == "" || lang == "" || p.lang == lang || (lang != "de" && lang != "en")) && p.re.MatchString(s) {
			return true
		}
	}
	return false
}

// ordinals are the words for "first" ... "last" in both languages.
const (
	deOrd = `(?:erste[rn]?|zweite[rn]?|dritte[rn]?|vierte[rn]?|fünfte[rn]?|sechste[rn]?|siebte[rn]?|siebente[rn]?|achte[rn]?|neunte[rn]?|zehnte[rn]?|letzte[rn]?|\d+\.)`
	enOrd = `(?:first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|final|last|\d+(?:st|nd|rd|th))`
	// seriesWord is a series in either language.
	seriesWord = `(?:reihe|serie|saga|trilogie|zyklus|series|saga|trilogy|cycle)`
)

// listHeading starts the list of the other volumes; the heading and the titles after it go.
var listHeading = []pattern{
	p("de", `^(?:alle|weitere)\s+(?:bände|teile|titel|romane)\s+(?:der|dieser|aus der)\s+(?:serie|reihe|saga)\s*:?$`),
	p("de", `^die\s+(?:bände|teile)\s+(?:der|dieser)\s+(?:serie|reihe|saga)\s*:?$`),
	p("en", `^(?:all\s+(?:the\s+)?(?:books|titles|volumes)|other\s+(?:books|titles)|more\s+(?:books|titles)|books)\s+(?:in|of|from)\s+(?:the|this)\s+\S+(?:\s+\S+){0,4}\s*:?$`),
	p("en", `^also\s+in\s+this\s+(?:series|saga)\s*:?$`),
}

// dropParagraph are paragraphs that are advertising as a whole.
var dropParagraph = []pattern{
	p("de", `^die\s+[\w\säöüß-]{1,60}-?\s*(?:serie|reihe|saga|trilogie)\s+ist\s+(?:abgeschlossen|komplett|vollständig)\.?$`),
	p("", `^(?:isbn|preis|price)\b.{0,60}$`),
}

// dropSentence are sentences that are advertising.
var dropSentence = []pattern{
	p("", `best-?sell`),
	p("", `\b(?:der|die|das)\s+nr\.?\s?1\b|\bnr\.?\s?1[\s-]+(?:bestseller|spiegel)|#\s?1\b|\bnumber\s+(?:one|1)\b`),
	p("de", `\bmillionen\s+(?:von\s+)?(?:lese|fan|buch)`),
	p("en", `\bmillions\s+of\s+(?:readers|copies|fans)\b`),
	p("de", `\b(?:buch|roman|vorlage|bestseller)\s+(?:zu|zur|zum)\s+(?:der\s+|dem\s+)?(?:serie|film|erfolgsserie|erfolgsfilm|netflix|hbo|sky|amazon|kino)`),
	p("de", `^das\s+(?:buch|original)\s+(?:zu|zur|zum)\b`),
	p("en", `\b(?:the\s+)?(?:book|novel)\s+(?:behind|that\s+inspired)\s+the\s+(?:hit\s+)?(?:tv|netflix|hbo|movie|film|series)`),
	p("en", `\bnow\s+an?\s+(?:major\s+|hit\s+|new\s+)?(?:motion\s+picture|netflix|hbo|tv|television|film|movie|amazon|apple)`),
	p("en", `\bsoon\s+to\s+be\s+an?\s+(?:major\s+)?(?:motion\s+picture|netflix|hbo|tv|television|film|movie)`),
	p("de", `^jetzt\s+(?:als|neu|endlich|auch|im|in|mit)\b`),
	p("en", `^now\s+(?:available\s+)?(?:as|in|with)\b`),
	p("de", `^dies\s+ist\s+(?:der|die|das)\s+`+deOrd+`\s+(?:band|teil|buch)\b`),
	p("en", `^(?:this|here)\s+is\s+(?:the\s+)?`+enOrd+`\s+(?:book|volume|novel|installment|instalment|title|part)\b`),
	p("de", `\b(?:band|teil|buch)\s+\d+\s+(?:der|von|aus der)\b[^.!?]{0,80}\b`+seriesWord),
	p("en", `\b(?:book|volume|part)\s+(?:\d+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(?:of|in)\s+the\b[^.!?]{0,80}\b`+seriesWord),
	p("de", `^(?:perfekt\s+|ideal\s+)?für\s+(?:alle\s+)?(?:fans|leser(?:innen)?|liebhaber)\s+(?:von|der)\b`),
	p("de", `\bfür\s+fans\s+von\b`),
	p("en", `^(?:perfect\s+|great\s+|ideal\s+)?for\s+(?:fans|readers|lovers)\s+of\b|\bfans\s+of\b[^.!?]{0,80}\bwill\s+(?:love|enjoy|devour)\b`),
	p("en", `^includes?\b[^.!?]*\b(?:bonus|excerpt|preview|discussion\s+guide|reading\s+group)`),
	p("de", `^enthält\b[^.!?]*\b(?:bonus|leseprobe|extra)`),
	p("", `\bisbn(?:-1[03])?\s*:?\s*[\d-]{10,17}\b`),
	p("", `^[^.!?]{0,60}\d+[.,]\d{2}\s?(?:€|eur\b|euro\b|\$|£)`),
	p("de", `^die\s+[\w\säöüß-]{1,60}-?\s*(?:serie|reihe|saga|trilogie)\s+ist\s+(?:abgeschlossen|komplett|vollständig)\b`),
}

// dropPhrase are marketing phrases that stand in the middle of the text; only the phrase goes. Shops
// glue headings to the text ("Neugestaltung aller sieben Bände Bis zu seinem ..."), so a sentence
// cannot just be cut out.
var dropPhrase = []pattern{
	p("de", `^(?:[\wäöüß-]+\s+){0,4}neugestaltung\s+aller\s+[\wäöüß]+\s+bände\b[:.!]?\s*`),
	p("de", `^(?:ein(?:e|en)?\s+)?generationen\p{Cf}*übergreifende[rsmn]?\s+(?:[\wäöüß]+\s+)?[\wäöüß-]*(?:klassiker|phänomen|epos|meisterwerk)\b[:.!]?\s*`),
	p("de", `^(?:ein(?:e|en)?\s+)?(?:zeitlose[rsmn]?|weltberühmte[rsmn]?|preisgekrönte[rsmn]?)\s+(?:[\wäöüß]+\s+)?[\wäöüß-]*klassiker\b[:.!]?\s*`),
}

// quoteSuffix is a review quote with its source at the end of a paragraph: “..." – The Times.
var quoteSuffix = regexp.MustCompile(`(?s)\s*[„“"«‹][^„“"»”‹›]{5,500}[”“"»›]\s*[–—-]+\s*[^.!?\n]{2,60}$`)

var reQuoteOnly = regexp.MustCompile(`(?s)^[„“"«‹][^„“"»”‹›]{5,500}[”“"»›]\s*[–—-]+\s*[^.!?\n]{2,60}$`)

// isReviewQuote reports whether the whole paragraph is a quote with its source.
func isReviewQuote(para string) bool { return reQuoteOnly.MatchString(para) }

func cleanSentence(s, lang string) string {
	s = strings.TrimSpace(s)
	for _, d := range dropPhrase {
		if (d.lang == "" || lang == "" || d.lang == lang || (lang != "de" && lang != "en")) && d.re.MatchString(s) {
			s = strings.TrimSpace(d.re.ReplaceAllString(s, ""))
		}
	}
	if s == "" || matchesAny(dropSentence, s, lang) {
		return ""
	}
	return s
}

// looksLikeProse tells a sentence from a title in a list: long, or with several words and a full stop.
func looksLikeProse(para string) bool {
	return utf8.RuneCountInString(para) > 120 || (strings.HasSuffix(para, ".") && len(strings.Fields(para)) > 8)
}

// abbreviations do not end a sentence.
var abbreviations = map[string]bool{
	"nr": true, "dr": true, "prof": true, "mr": true, "mrs": true, "ms": true, "st": true, "bd": true, "bde": true,
	"vol": true, "no": true, "ca": true, "vgl": true, "usw": true, "bzw": true, "etc": true, "inc": true, "jr": true,
	"sr": true, "u": true, "z": true, "b": true, "d": true, "h": true, "o": true, "ä": true, "s": true, "v": true,
}

// splitSentences cuts a paragraph after . ! ? followed by a space and a capital letter, a digit or a
// quote, except after abbreviations and initials ("J. K. Rowling", "Nr. 1").
func splitSentences(para string) []string {
	var out []string
	r := []rune(para)
	start := 0
	for i := 0; i < len(r); i++ {
		if r[i] != '.' && r[i] != '!' && r[i] != '?' {
			continue
		}
		j := i + 1
		for j < len(r) && strings.ContainsRune(`"”“»’')`, r[j]) {
			j++
		}
		if j >= len(r) || r[j] != ' ' {
			continue
		}
		k := j
		for k < len(r) && r[k] == ' ' {
			k++
		}
		if k >= len(r) {
			continue
		}
		if next := r[k]; !(unicode.IsUpper(next) || unicode.IsDigit(next) || strings.ContainsRune(`"„“«‚‘'(`, next)) {
			continue
		}
		if r[i] == '.' {
			w := i
			for w > start && (unicode.IsLetter(r[w-1]) || r[w-1] == 'ä') {
				w--
			}
			word := strings.ToLower(string(r[w:i]))
			if abbreviations[word] || (utf8.RuneCountInString(word) == 1 && unicode.IsUpper(r[w])) {
				continue
			}
		}
		out = append(out, string(r[start:j]))
		start = k
		i = k - 1
	}
	if start < len(r) {
		out = append(out, string(r[start:]))
	}
	return out
}
