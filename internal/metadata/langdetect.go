package metadata

import (
	"regexp"
	"strings"
	"unicode"
)

// publisherLanguages maps normalized publisher names (lower case, punctuation removed, company
// suffixes dropped) to the ISO 639-1 language of the editions they publish. Only publishers whose
// language is unambiguous are listed: "Panini" and "Tokyopop" (US and German branches) are left out.
var publisherLanguages = map[string]string{}

func init() {
	for lang, names := range map[string][]string{
		"en": {"viz media", "viz", "yen press", "kodansha usa", "kodansha comics", "dark horse", "dark horse comics",
			"seven seas", "seven seas entertainment", "vertical", "denpa", "square enix manga", "marvel", "marvel comics",
			"dc comics", "dc", "image", "image comics", "idw", "idw publishing", "boom studios", "boom", "dynamite",
			"dynamite entertainment", "oni press", "titan comics", "fantagraphics", "drawn quarterly", "tokyopop inc",
			"del rey", "del rey manga", "viz llc", "udon entertainment", "vault comics", "valiant", "archie comics", "abrams comicarts"},
		"de": {"carlsen", "carlsen comics", "carlsen manga", "egmont manga", "egmont ehapa", "egmont ehapa media",
			"ehapa", "tokyopop gmbh", "altraverse", "kazé deutschland", "kaze deutschland", "manga cult", "panini manga",
			"panini comics deutschland", "cross cult", "reprodukt", "splitter", "splitter verlag", "schreiber leser",
			"schwarzer turm", "paninicomics deutschland", "kaze manga", "hayabusa", "pika deutschland", "dani books", "manga sehnsucht"},
		"fr": {"glénat", "glenat", "kana", "pika", "pika édition", "pika edition", "kurokawa", "ki oon", "kioon", "delcourt",
			"delcourt manga", "dargaud", "casterman", "dupuis", "soleil", "soleil manga", "akata", "doki doki", "panini manga france",
			"le lombard", "vents d'ouest", "glénat manga", "glenat manga", "urban comics", "mangetsu", "meian", "nobi nobi"},
		"es": {"planeta", "planeta cómic", "planeta comic", "planeta deagostini", "planeta de agostini", "ivrea", "norma",
			"norma editorial", "panini manga españa", "milky way ediciones", "distrito manga", "ediciones glénat", "ecc ediciones"},
		"it": {"star comics", "edizioni bd", "bd edizioni", "j pop", "jpop", "planet manga", "magic press", "goen", "flashbook",
			"panini comics italia", "edizioni star comics", "rw lion", "sergio bonelli editore", "bao publishing"},
		"ja": {"shueisha", "kodansha", "shogakukan", "square enix", "hakusensha", "akita shoten", "kadokawa", "kadokawa shoten",
			"futabasha", "takeshobo", "shōnen gahōsha", "shonen gahosha", "mag garden", "ascii media works", "enterbrain", "fujimi shobo"},
		"nl": {"uitgeverij xtra", "xtra", "stripdagen", "silvester", "silvester strips", "dark dragon books", "uitgeverij de vliegende hollander"},
	} {
		for _, n := range names {
			publisherLanguages[n] = lang
		}
	}
}

var rePubSuffix = regexp.MustCompile(`\b(gmbh|ag|co|kg|inc|ltd|llc|sa|s a|sas|s a s|srl|s r l|s l|verlag|publishing group|group)\b`)

func normalizePublisher(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'':
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// PublisherLanguage returns the ISO 639-1 language of the editions a publisher puts out, or "" if
// the name is unknown or ambiguous. Known names win; for others a company form is a weak hint:
// GmbH/AG mean German, "Ediciones" or S.A. Spanish, "Éditions" or S.A.S. French, "Edizioni" or
// S.r.l. Italian.
func PublisherLanguage(name string) string {
	n := normalizePublisher(name)
	if n == "" {
		return ""
	}
	if l, ok := publisherLanguages[n]; ok {
		return l
	}
	// Known name with a company suffix ("Carlsen Verlag", "Planeta S.A.").
	if s := strings.Join(strings.Fields(rePubSuffix.ReplaceAllString(n, " ")), " "); s != n {
		if l, ok := publisherLanguages[s]; ok {
			return l
		}
	}
	padded := " " + n + " "
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(padded, " "+w+" ") {
				return true
			}
		}
		return false
	}
	// "Tokyopop GmbH" and the like: the legal form is the only hint for a name that is not listed.
	switch {
	case has("gmbh", "ag", "verlag"):
		return "de"
	case has("éditions", "editions", "sas", "s a s"):
		return "fr"
	case has("edizioni", "srl", "s r l"):
		return "it"
	case has("ediciones", "s a", "sa", "s l"):
		return "es"
	}
	return ""
}

var languageNamesForText = map[string]string{
	"english": "en", "german": "de", "french": "fr", "spanish": "es", "italian": "it", "dutch": "nl",
	"japanese": "ja", "portuguese": "pt", "polish": "pl", "russian": "ru", "korean": "ko", "chinese": "zh",
	"swedish": "sv", "danish": "da", "finnish": "fi", "norwegian": "no", "czech": "cs", "turkish": "tr",
}

var (
	reLangEdition  = regexp.MustCompile(`(?i)\b(english|german|french|spanish|italian|dutch|japanese|portuguese|polish|russian|korean|chinese|swedish|danish|finnish|norwegian|czech|turkish)[ -](?:language[ -])?(?:edition|version|translation|release|printing)\b`)
	reLangEditionB = regexp.MustCompile(`(?i)\b(english|german|french|spanish|italian|dutch|japanese|portuguese|polish|russian|korean|chinese|swedish|danish|finnish|norwegian|czech|turkish)[ -]language\b`)
	reTranslated   = regexp.MustCompile(`(?i)\btranslated (?:in)?to (english|german|french|spanish|italian|dutch|japanese|portuguese|polish|russian|korean|chinese|swedish|danish|finnish|norwegian|czech|turkish)\b`)
)

// LanguageFromText finds an explicit statement of the edition's language in a description: "German
// language edition of ...", "(French version)", "translated into Spanish". "" if there is none.
func LanguageFromText(s string) string {
	for _, re := range []*regexp.Regexp{reLangEdition, reLangEditionB, reTranslated} {
		if m := re.FindStringSubmatch(s); m != nil {
			return languageNamesForText[strings.ToLower(m[1])]
		}
	}
	return ""
}

var stopwords = map[string][]string{
	"de": {"der", "die", "das", "und", "ist", "nicht", "ein", "eine", "mit", "von", "zu", "den", "dem", "des", "auf", "für", "sich", "auch", "es", "er", "sie", "wird", "wurde", "im", "als", "bei", "nach", "aus", "wie", "wenn", "aber", "über", "gute", "nacht"},
	"en": {"the", "and", "of", "to", "in", "is", "a", "that", "it", "for", "with", "as", "was", "on", "his", "her", "he", "she", "are", "by", "this", "from", "an", "at", "be", "who", "their", "but", "has", "after"},
	"fr": {"le", "la", "les", "de", "des", "du", "et", "un", "une", "est", "que", "qui", "dans", "pour", "pas", "sur", "au", "avec", "son", "sa", "ses", "il", "elle", "en", "ce", "plus", "mais", "par"},
	"es": {"el", "la", "los", "las", "de", "del", "y", "en", "un", "una", "que", "es", "por", "con", "para", "su", "se", "al", "lo", "como", "más", "pero", "sus"},
	"it": {"il", "lo", "la", "gli", "le", "di", "del", "della", "e", "un", "una", "che", "è", "per", "con", "non", "si", "su", "nel", "alla", "come", "ma", "sono", "suo"},
	"nl": {"de", "het", "een", "en", "van", "in", "is", "dat", "op", "te", "zijn", "met", "voor", "niet", "aan", "er", "ook", "als", "maar", "bij", "naar", "wordt", "hij"},
}

// GuessLanguage guesses the language (de, en, fr, es, it, nl) of a text from its stopwords. It needs
// at least 8 words and a clear lead of the best language, otherwise it returns "": short or mixed
// texts (titles in romaji, names) stay unknown.
func GuessLanguage(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' })
	if len(words) < 8 {
		return ""
	}
	sets := map[string]map[string]bool{}
	for l, ws := range stopwords {
		m := map[string]bool{}
		for _, w := range ws {
			m[w] = true
		}
		sets[l] = m
	}
	score := map[string]int{}
	for _, w := range words {
		for l, m := range sets {
			if m[w] {
				score[l]++
			}
		}
	}
	best, second, bl := 0, 0, ""
	for l, n := range score {
		if n > best || (n == best && l < bl) {
			second, best, bl = best, n, l
		} else if n > second {
			second = n
		}
	}
	// At least one stopword in five, and a clear lead.
	if best*5 < len(words) || best < 3 || best*3 < second*4 {
		return ""
	}
	return bl
}

// DetectLanguage derives the language of an edition without a language field: an explicit statement
// in the description, else the publisher, else a guess from the texts (titles and description
// together). "" means unknown; there is no default.
func DetectLanguage(publisher string, texts ...string) string {
	joined := strings.Join(texts, "\n")
	if l := LanguageFromText(joined); l != "" {
		return l
	}
	if l := PublisherLanguage(publisher); l != "" {
		return l
	}
	return GuessLanguage(strings.Join(texts, ". "))
}
