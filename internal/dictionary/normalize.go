package dictionary

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normalize turns a word as written in a book into the key used in the dictionaries: NFC,
// without soft hyphens, zero-width characters, surrounding punctuation and quotes („“ ‚‘ « » and
// the like), typographic apostrophes replaced by ', lowercase.
func Normalize(s string) string {
	s = norm.NFC.String(s)
	s = strings.Map(func(r rune) rune {
		switch r {
		case 0x00ad, 0x200b, 0x200c, 0x200d, 0x2060, 0xfeff:
			return -1
		case 0x2019, 0x2018, 0x201b, 0x02bc, '`', 0x00b4:
			return '\''
		}
		return r
	}, s)
	s = strings.TrimFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	return strings.ToLower(s)
}
