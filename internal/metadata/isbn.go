package metadata

import "strconv"

// ISBN hints. An ISBN-13 starts with a prefix (978 or 979), then the registration group, then the
// registrant (the publisher) and the title number. The group says in which language area or country
// the book was registered, which is a strong hint for the language of an edition. It is only a hint:
// group 3 covers Germany, Austria and Switzerland, group 0 and 1 the English-speaking countries, and
// a publisher may register books in a foreign language. The tables are embedded and small; nothing
// is looked up online.

// isbnGroup returns the registration group of a normalized ISBN-13 ("3", "84", "90", "979-10" as
// "97910"), or "" for anything else. Lengths follow the published group ranges, simplified: groups
// 80-94 have two digits, 600-649 and 950-989 three, the single digits 0-5 and 7 one.
func isbnGroup(isbn string) string {
	if len(isbn) != 13 {
		return ""
	}
	switch isbn[:3] {
	case "978":
		r := isbn[3:]
		switch r[0] {
		case '0', '1', '2', '3', '4', '5', '7':
			return r[:1]
		case '6':
			return r[:3]
		case '8':
			return r[:2]
		case '9':
			if r[1] <= '4' {
				return r[:2]
			}
			return r[:3]
		}
	case "979":
		switch r := isbn[3:]; {
		case r[0] == '8':
			return "9798"
		case r[:2] == "10", r[:2] == "11", r[:2] == "12":
			return "979" + r[:2]
		}
	}
	return ""
}

// isbnGroupLanguage maps registration groups to ISO 639-1 codes.
var isbnGroupLanguage = map[string]string{
	"0": "en", "1": "en", "2": "fr", "3": "de", "4": "ja", "5": "ru", "7": "zh",
	"84": "es", "85": "pt", "88": "it", "90": "nl", "94": "nl",
	"9798": "en", "97910": "fr", "97911": "ko", "97912": "it",
}

// ISBNLanguage returns the language a normalized ISBN-13 hints at (ISO 639-1), or "" if the group
// is not known. 978-3 covers Germany, Austria and Switzerland, and all of them are "de". Take it as
// a hint, never as proof.
func ISBNLanguage(isbn string) string {
	return isbnGroupLanguage[isbnGroup(NormalizeISBN(isbn))]
}

// ISBNsLanguage is the language of a list of ISBNs if they all hint at the same one, else "".
func ISBNsLanguage(isbns []string) string {
	lang := ""
	for _, i := range isbns {
		l := ISBNLanguage(i)
		switch {
		case l == "":
		case lang == "":
			lang = l
		case lang != l:
			return ""
		}
	}
	return lang
}

// germanRegistrant gives the length of the registrant element for the first seven digits after the
// group in 978-3 (German-speaking area), as published in the ISBN range table. Ranges are inclusive
// and cover 0000000-9999999 without gaps.
var germanRegistrant = []struct{ lo, hi, length int }{
	{0, 299999, 2}, {300000, 339999, 3}, {340000, 369999, 4}, {370000, 399999, 5},
	{400000, 1999999, 2}, {2000000, 6999999, 3}, {7000000, 8499999, 4}, {8500000, 8999999, 5},
	{9000000, 9499999, 6}, {9500000, 9539999, 7}, {9540000, 9699999, 5}, {9700000, 9899999, 7},
	{9900000, 9999999, 5},
}

// ISBNPublisherPrefix returns the part of a normalized ISBN-13 that identifies the publisher
// (prefix, group and registrant, e.g. "9783551" for Carlsen), or "" if that cannot be told offline.
// Only group 3 has a table; for every other group the registrant length is not known and the result
// is empty, so that two such ISBNs are never claimed to share a publisher.
func ISBNPublisherPrefix(isbn string) string {
	isbn = NormalizeISBN(isbn)
	if isbnGroup(isbn) != "3" {
		return ""
	}
	n, err := strconv.Atoi(isbn[4:11])
	if err != nil {
		return ""
	}
	for _, r := range germanRegistrant {
		if n >= r.lo && n <= r.hi {
			return isbn[:4+r.length]
		}
	}
	return ""
}

// sharesPublisherPrefix reports whether any ISBN of a equals in publisher prefix any ISBN of b.
func sharesPublisherPrefix(a, b []string) bool {
	for _, x := range a {
		px := ISBNPublisherPrefix(x)
		if px == "" {
			continue
		}
		for _, y := range b {
			if ISBNPublisherPrefix(y) == px {
				return true
			}
		}
	}
	return false
}
