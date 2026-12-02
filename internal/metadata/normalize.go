package metadata

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ParsedTitle is a title split into the part that names the work and what was attached to it.
type ParsedTitle struct {
	Title  string   // without volume suffix and bracketed parts, original case
	Volume *float64 // "v01", "Vol. 1", "Band 1", "#3", ...
	Year   int      // "(2019)"
}

var (
	reBracketed   = regexp.MustCompile(`\s*[\[{][^\]}]*[\]}]`)
	reParenYear   = regexp.MustCompile(`\s*\(\s*((?:1[89]|20|21)\d{2})\s*\)`)
	reParens      = regexp.MustCompile(`\s*\([^)]*\)`)
	reVolumeSufx  = regexp.MustCompile(`(?i)[\s_,.:-]*(?:\b(?:v|vol|volume|band|bd|tome|t|no|nr|issue)\b\.?\s*|#\s*)0*(\d+(?:\.\d+)?)\s*$`)
	reVolumeInner = regexp.MustCompile(`(?i)(?:^|[\s_.-])(?:v|vol|volume|band|bd|tome)\.?\s*0*(\d+(?:\.\d+)?)(?:\s|$)`)
	reTrailArt    = regexp.MustCompile(`(?i)^(.+?),\s*(the|a|an|der|die|das|le|la|les|el|il)$`)
	reSpaces      = regexp.MustCompile(`\s+`)
)

// ParseTitle removes volume suffixes like "v01", "Vol. 1", "Band 1", "#3" and parts in brackets or
// parentheses such as "(2019)" or "[Digital]" from a title and reports what it found.
func ParseTitle(s string) ParsedTitle {
	p := ParsedTitle{}
	s = strings.TrimSpace(s)
	if m := reParenYear.FindStringSubmatch(s); m != nil {
		p.Year, _ = strconv.Atoi(m[1])
	}
	s = reBracketed.ReplaceAllString(s, "")
	s = reParens.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if m := reVolumeSufx.FindStringSubmatchIndex(s); m != nil && m[0] > 0 {
		if n, err := strconv.ParseFloat(s[m[2]:m[3]], 64); err == nil {
			p.Volume = &n
		}
		s = s[:m[0]]
	} else if m := reVolumeInner.FindStringSubmatchIndex(s); m != nil && m[0] > 0 {
		// "Berserk v03 Deluxe": the volume marker is in the middle.
		if n, err := strconv.ParseFloat(s[m[2]:m[3]], 64); err == nil {
			p.Volume = &n
		}
		s = s[:m[0]]
	}
	p.Title = strings.TrimRight(strings.TrimSpace(s), " -_.,:")
	return p
}

// germanFold transliterates what Unicode decomposition cannot or should not do: German umlauts
// become ae/oe/ue (so "Müller" and "Mueller" meet), "ß" becomes "ss", plus a few letters without
// decomposition.
var germanFold = strings.NewReplacer(
	"ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ẞ", "SS", "ß", "ss",
	"æ", "ae", "Æ", "Ae", "œ", "oe", "Œ", "Oe", "ø", "o", "Ø", "O", "ł", "l", "Ł", "L", "đ", "d", "Đ", "D",
	"ð", "d", "þ", "th",
)

var articles = map[string]bool{
	"the": true, "a": true, "an": true, "der": true, "die": true, "das": true, "ein": true, "eine": true,
	"le": true, "la": true, "les": true, "el": true, "los": true, "las": true, "il": true, "lo": true, "l": true,
}

// NormalizeTitle returns the comparison form of a title: lower case, without diacritics (umlauts
// become ae/oe/ue, macrons are dropped), volume suffixes, bracketed parts, punctuation and a leading
// or trailing article ("The Hobbit" = "Hobbit, The" = "hobbit"). Do not show the result to anyone.
func NormalizeTitle(s string) string {
	s = ParseTitle(s).Title
	s = strings.TrimSpace(s)
	if m := reTrailArt.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	s = fold(s)
	toks := strings.Fields(s)
	if len(toks) > 1 && articles[toks[0]] {
		toks = toks[1:]
	}
	return strings.Join(toks, " ")
}

// fold lower-cases, strips diacritics and turns everything that is not a letter or digit into a
// space; apostrophes vanish ("don't" -> "dont"), "&" becomes "and".
func fold(s string) string {
	s = germanFold.Replace(s)
	s = norm.NFKD.String(s)
	var b strings.Builder
	var prev rune
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
			// Accents and macrons on Latin letters go; the dakuten of kana (が = か + ゛) stays.
			if !unicode.Is(unicode.Latin, prev) {
				b.WriteRune(r)
			}
			continue
		case r == '\'' || r == '’' || r == '`' || r == '´':
		case r == '&':
			b.WriteString(" and ")
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
		prev = r
	}
	return reSpaces.ReplaceAllString(strings.TrimSpace(b.String()), " ")
}

// romajiKey additionally folds the variants of romanized Japanese, so "Yūsha", "Yuusha" and "Yusha"
// or "Ōoku" and "Ooku" compare as equal. It is lossy and only used for comparing.
func romajiKey(norm string) string {
	r := strings.NewReplacer("ou", "o", "oo", "o", "uu", "u", "oh", "o", "wo", "o", "ji", "zi", "tsu", "tu", "shi", "si", "chi", "ti", "fu", "hu")
	return r.Replace(norm)
}

// NormalizeISBN returns the ISBN-13 without hyphens for a valid ISBN-10 or ISBN-13, else "".
func NormalizeISBN(s string) string {
	var d []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', (c == 'x' || c == 'X') && len(d) == 9:
			if c == 'x' {
				c = 'X'
			}
			d = append(d, c)
		case c == '-' || c == ' ':
		default:
			if len(d) == 0 && (c == 'i' || c == 'I' || c == 's' || c == 'S' || c == 'b' || c == 'B' || c == 'n' || c == 'N' || c == ':') {
				continue // "ISBN: 978..."
			}
			return ""
		}
	}
	switch len(d) {
	case 13:
		sum := 0
		for i, c := range d {
			if c == 'X' {
				return ""
			}
			w := 1
			if i%2 == 1 {
				w = 3
			}
			sum += int(c-'0') * w
		}
		if sum%10 != 0 {
			return ""
		}
		return string(d)
	case 10:
		sum := 0
		for i, c := range d {
			v := int(c - '0')
			if c == 'X' {
				v = 10
			}
			sum += v * (10 - i)
		}
		if sum%11 != 0 {
			return ""
		}
		core := "978" + string(d[:9])
		sum = 0
		for i := range 12 {
			w := 1
			if i%2 == 1 {
				w = 3
			}
			sum += int(core[i]-'0') * w
		}
		return core + strconv.Itoa((10-sum%10)%10)
	}
	return ""
}
