package scrape

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// months maps English and German month names and abbreviations (lower case, without the dot) to
// the month number.
var months = map[string]int{
	"january": 1, "jan": 1, "januar": 1, "jän": 1,
	"february": 2, "feb": 2, "februar": 2,
	"march": 3, "mar": 3, "märz": 3, "mär": 3, "mrz": 3,
	"april": 4, "apr": 4,
	"may": 5, "mai": 5,
	"june": 6, "jun": 6, "juni": 6,
	"july": 7, "jul": 7, "juli": 7,
	"august": 8, "aug": 8,
	"september": 9, "sep": 9, "sept": 9,
	"october": 10, "oct": 10, "oktober": 10, "okt": 10,
	"november": 11, "nov": 11,
	"december": 12, "dec": 12, "dezember": 12, "dez": 12,
}

var (
	reDayMonthYear = regexp.MustCompile(`(?i)(?:^|\D)(\d{1,2})\.?\s+(\p{L}+)\.?,?\s+(\d{4})(?:\D|$)`)
	reMonthDayYear = regexp.MustCompile(`(?i)(\p{L}+)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})(?:\D|$)`)
	reMonthYear    = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(\p{L}+)\.?,?\s+(\d{4})(?:\D|$)`)
)

// Date turns a date as web pages print it into YYYY, YYYY-MM or YYYY-MM-DD: "21. Juli 1998",
// "8. Dez. 2015", "July 21, 1998", "Jul 21, 1998", "June 2020". Anything else goes through
// metadata.NormalizeDate, which keeps at least a plausible year.
func Date(s string) string {
	s = Clean(s)
	if m := reDayMonthYear.FindStringSubmatch(s); m != nil {
		if mo, ok := months[strings.ToLower(m[2])]; ok {
			d, _ := strconv.Atoi(m[1])
			if d >= 1 && d <= 31 {
				return fmt.Sprintf("%s-%02d-%02d", m[3], mo, d)
			}
		}
	}
	if m := reMonthDayYear.FindStringSubmatch(s); m != nil {
		if mo, ok := months[strings.ToLower(m[1])]; ok {
			d, _ := strconv.Atoi(m[2])
			if d >= 1 && d <= 31 {
				return fmt.Sprintf("%s-%02d-%02d", m[3], mo, d)
			}
		}
	}
	if m := reMonthYear.FindStringSubmatch(s); m != nil {
		if mo, ok := months[strings.ToLower(m[1])]; ok {
			return fmt.Sprintf("%s-%02d", m[2], mo)
		}
	}
	return metadata.NormalizeDate(s)
}

// YearOf returns the year of a normalized date, 0 if there is none.
func YearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

// languageNames are the names of languages in German, French, Spanish and Italian that Amazon and Kobo
// print in the language of the store; English names are known to metadata.LanguageCode.
var languageNames = map[string]string{
	"deutsch": "de", "englisch": "en", "französisch": "fr", "spanisch": "es", "italienisch": "it",
	"japanisch": "ja", "niederländisch": "nl", "portugiesisch": "pt", "russisch": "ru", "polnisch": "pl",
	"türkisch": "tr", "chinesisch": "zh", "koreanisch": "ko", "schwedisch": "sv", "dänisch": "da",
	"français": "fr", "español": "es", "italiano": "it", "nederlands": "nl", "日本語": "ja",
}

// Language returns the ISO 639-1 code of a language as a store prints it ("Deutsch", "German", "de").
func Language(s string) string {
	s = Clean(s)
	if c := metadata.LanguageCode(s); c != "" {
		return c
	}
	return languageNames[strings.ToLower(s)]
}
