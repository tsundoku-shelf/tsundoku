package metadata

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Helpers for the free-form strings providers hand out: dates, series statements, personal names.

var (
	reISODate   = regexp.MustCompile(`^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?(?:\D|$)`)
	reYear      = regexp.MustCompile(`(?:^|\D)(1[4-9]\d\d|20\d\d)(?:\D|$)`)
	dateLayouts = []struct {
		layout string
		day    bool
	}{{"January 2, 2006", true}, {"Jan 2, 2006", true}, {"Jan. 2, 2006", true}, {"2 January 2006", true},
		{"2 Jan 2006", true}, {"2. January 2006", true}, {"2006/01/02", true}, {"2006.01.02", true},
		{"02.01.2006", true}, {"January 2006", false}, {"Jan 2006", false}, {"Jan. 2006", false}}
)

// NormalizeDate turns the date of a provider into YYYY, YYYY-MM or YYYY-MM-DD. It understands ISO
// dates and timestamps, English and German month names ("June 26, 1997", "26. Juni 1997") and the
// decorations of library records ("[2019]", "©2019", "c2019"); of anything else it keeps a plausible
// four-digit year. "" if there is none.
func NormalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if m := reISODate.FindStringSubmatch(s); m != nil {
		return validDate(m[1], m[2], m[3])
	}
	s = germanMonths.Replace(s)
	for _, l := range dateLayouts {
		if d, err := time.Parse(l.layout, s); err == nil {
			if l.day {
				return d.Format("2006-01-02")
			}
			return d.Format("2006-01")
		}
	}
	if m := reYear.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

var germanMonths = strings.NewReplacer("Januar", "January", "Februar", "February", "März", "March", "Mai", "May", "Juni", "June",
	"Juli", "July", "Oktober", "October", "Dezember", "December")

func validDate(y, m, d string) string {
	if m == "" {
		return y
	}
	mo, _ := strconv.Atoi(m)
	if mo < 1 || mo > 12 {
		return y
	}
	if d == "" {
		return y + "-" + m
	}
	day, _ := strconv.Atoi(d)
	if day < 1 || day > 31 {
		return y + "-" + m
	}
	return y + "-" + m + "-" + d
}

var (
	reSeriesSep = regexp.MustCompile(`(?i)^(.+?)\s*(?:[;,:(\[#]|\s-)\s*(?:(?:book|vol|volume|band|bd|no|nr|tome|part|teil)\b\.?\s*)?(\d+(?:\.\d+)?)\s*[)\]]?\s*$`)
	reSeriesKey = regexp.MustCompile(`(?i)^(.+?)\s+(?:book|vol|volume|band|bd|no|nr|tome|part|teil)\b\.?\s*(\d+(?:\.\d+)?)\s*$`)
	reNumber    = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

// ParseSeriesStatement splits "Harry Potter ; 1", "The Expanse, Book 3", "Discworld (4)" or
// "Die Känguru-Chroniken Band 2" into the series name and the number. A trailing number without a
// separator or keyword is part of the name ("Fahrenheit 451"). The index is nil if there is none.
func ParseSeriesStatement(s string) (string, *float64) {
	s = strings.TrimSpace(s)
	for _, re := range []*regexp.Regexp{reSeriesSep, reSeriesKey} {
		if m := re.FindStringSubmatch(s); m != nil {
			if n, err := strconv.ParseFloat(m[2], 64); err == nil {
				return strings.TrimRight(strings.TrimSpace(m[1]), " ;,:"), &n
			}
		}
	}
	return strings.TrimRight(s, " ;,:"), nil
}

// ParseVolume returns the first number in a volume designation ("Bd. 3", "2", "Vol. 1.5").
func ParseVolume(s string) *float64 {
	if m := reNumber.FindString(s); m != "" {
		if n, err := strconv.ParseFloat(m, 64); err == nil {
			return &n
		}
	}
	return nil
}

// InvertName turns "Tolkien, J. R. R." into "J. R. R. Tolkien". Names without exactly one comma, and
// suffixes such as "Jr.", stay as they are.
func InvertName(s string) string {
	s = strings.TrimSpace(s)
	last, first, ok := strings.Cut(s, ",")
	if !ok || strings.Contains(first, ",") {
		return s
	}
	last, first = strings.TrimSpace(last), strings.TrimSpace(first)
	if last == "" || first == "" {
		return strings.Trim(s, ", ")
	}
	switch strings.ToLower(strings.TrimRight(first, ".")) {
	case "jr", "sr", "ph.d", "phd", "md", "ii", "iii":
		return s
	}
	return first + " " + last
}

var reStrictNumber = regexp.MustCompile(`^#?\s*(\d{1,6}(?:\.\d{1,3})?)$`)

// ParseNumber reads a volume or issue number as providers write it: "1", "01", "001", "#12", "1.5".
// Anything else ("1AU", "Annual 1", "½", "") is not a position in the series and gives false, so it
// cannot be mistaken for another volume. The result is the number Tsundoku stores for "v01" and
// "#001" files, so volumes are matched by plain equality.
func ParseNumber(s string) (float64, bool) {
	m := reStrictNumber.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	return n, err == nil
}
