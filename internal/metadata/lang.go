package metadata

import (
	"context"
	"strings"
)

// languages maps ISO 639-2 codes (bibliographic and terminological, as MARC and Open Library use
// them) and English names to ISO 639-1.
var languages = map[string]string{
	"ara": "ar", "arabic": "ar", "bul": "bg", "bulgarian": "bg", "cat": "ca", "catalan": "ca",
	"chi": "zh", "zho": "zh", "chinese": "zh", "cze": "cs", "ces": "cs", "czech": "cs",
	"dan": "da", "danish": "da", "dut": "nl", "nld": "nl", "dutch": "nl", "eng": "en", "english": "en",
	"fin": "fi", "finnish": "fi", "fre": "fr", "fra": "fr", "french": "fr", "ger": "de", "deu": "de",
	"german": "de", "gre": "el", "ell": "el", "greek": "el", "heb": "he", "hebrew": "he", "hin": "hi",
	"hindi": "hi", "hun": "hu", "hungarian": "hu", "ita": "it", "italian": "it", "jpn": "ja",
	"japanese": "ja", "kor": "ko", "korean": "ko", "lat": "la", "latin": "la", "nor": "no",
	"norwegian": "no", "pol": "pl", "polish": "pl", "por": "pt", "portuguese": "pt", "rum": "ro",
	"ron": "ro", "romanian": "ro", "rus": "ru", "russian": "ru", "slo": "sk", "slk": "sk",
	"slovak": "sk", "slv": "sl", "slovenian": "sl", "spa": "es", "spanish": "es", "swe": "sv",
	"swedish": "sv", "tur": "tr", "turkish": "tr", "ukr": "uk", "ukrainian": "uk",
}

// LanguageCode returns the ISO 639-1 code for an ISO 639-1 or 639-2 code, a region variant such as
// "de-DE", a path such as "/languages/ger" or an English language name; "" if it is unknown, or not
// a single language ("mul", "und", "zxx").
func LanguageCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexAny(s, "-_"); i == 2 {
		s = s[:2]
	}
	if len(s) == 2 {
		for _, v := range languages {
			if v == s {
				return s
			}
		}
		return ""
	}
	return languages[s]
}

type langKey struct{}

// WithLanguage returns a context that carries the preferred language (ISO 639-1 after
// normalization) for providers whose answers depend on it, e.g. the volume titles of a series.
func WithLanguage(ctx context.Context, lang string) context.Context {
	if c := LanguageCode(lang); c != "" {
		return context.WithValue(ctx, langKey{}, c)
	}
	return ctx
}

// LanguageFrom returns the preferred language set by WithLanguage, or "".
func LanguageFrom(ctx context.Context) string {
	s, _ := ctx.Value(langKey{}).(string)
	return s
}
