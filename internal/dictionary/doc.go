// Package dictionary provides offline dictionaries for the reader's tap-to-look-up feature.
//
// Every language has its own SQLite file under <data dir>/dictionaries/<lang>.db, built from a
// Wiktextract (kaikki.org) JSONL dump of Wiktionary. Installing, looking up and removing a
// dictionary is done through Service.
package dictionary

import (
	"errors"
	"net/url"
)

// Source dump of every supported language. The English dump contains all languages of the English
// Wiktionary and is filtered while importing; the German one is the German Wiktionary.
// Override them with TSUNDOKU_DICTIONARY_URL_<LANG> (see internal/config).
const (
	SourceURLDE = "https://kaikki.org/dewiktionary/raw-wiktextract-data.jsonl.gz"
	SourceURLEN = "https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz"
)

// Word frequency lists of wordfreq (https://github.com/rspeer/wordfreq, data licence CC BY-SA 4.0,
// Robyn Speer), used to decide which words get a hint. Override them with
// TSUNDOKU_WORDFREQ_URL_<LANG>.
const (
	FreqURLDE = "https://raw.githubusercontent.com/rspeer/wordfreq/master/wordfreq/data/large_de.msgpack.gz"
	FreqURLEN = "https://raw.githubusercontent.com/rspeer/wordfreq/master/wordfreq/data/large_en.msgpack.gz"
)

// Word hint annotations (level and hint per Wiktionary sense, data licence CC BY-SA 4.0), see
// annotations.go. Override them with TSUNDOKU_HINTS_URL_<LANG>.
const (
	AnnotationsURLDE = "https://github.com/tsundoku-shelf/tsundoku-dictionaries/releases/download/v1/hints-de.jsonl.gz"
	AnnotationsURLEN = "https://github.com/tsundoku-shelf/tsundoku-dictionaries/releases/download/v1/hints-en.jsonl.gz"
)

// Language is a supported dictionary language.
type Language struct {
	Code string // "de"
	Name string // English name
	URL  string // default source
	Freq string // default wordfreq list

	Annotations string // default word hint annotations
}

// Languages lists the supported languages in display order.
var Languages = []Language{
	{Code: "de", Name: "German", URL: SourceURLDE, Freq: FreqURLDE, Annotations: AnnotationsURLDE},
	{Code: "en", Name: "English", URL: SourceURLEN, Freq: FreqURLEN, Annotations: AnnotationsURLEN},
}

// Supported reports whether code is a supported language.
func Supported(code string) bool {
	for _, l := range Languages {
		if l.Code == code {
			return true
		}
	}
	return false
}

var (
	ErrUnsupported  = errors.New("unsupported dictionary language")
	ErrNotInstalled = errors.New("dictionary not installed")
	ErrBusy         = errors.New("dictionary is being installed")
	ErrNotRunning   = errors.New("no installation is running")
	ErrNoHints      = errors.New("dictionary was installed without word hints")

	ErrTargetNotInstalled = errors.New("dictionary of the target language not installed")
	ErrNoTranslations     = errors.New("dictionary was installed without translations")
	ErrSameLanguage       = errors.New("target language is the language of the word")
)

// Attribution is what Wiktionary's licence asks us to show next to its content.
type Attribution struct {
	Source  string `json:"source"`
	License string `json:"license"`
	URL     string `json:"url"`
}

const licenseName = "CC BY-SA 4.0"

// PageURL is the Wiktionary page of a word in the Wiktionary of the language.
func PageURL(lang, word string) string {
	return "https://" + lang + ".wiktionary.org/wiki/" + url.PathEscape(word)
}

func attribution(lang, word string) Attribution {
	return Attribution{Source: "Wiktionary", License: licenseName, URL: PageURL(lang, word)}
}
