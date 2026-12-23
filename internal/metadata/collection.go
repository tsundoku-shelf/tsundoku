package metadata

import (
	"regexp"
	"strconv"
	"strings"
)

// Collected editions (omnibus, box set, "Gesamtausgabe" ...) hold several volumes at once. A request for
// a series wants the single volumes, so the search ranks them down and volume lists leave them out.

// reCollection matches titles that always name a collected edition. "Deluxe", "edition", "collection" on
// its own and "trilogy" are no signs: they are used for single volumes and whole works as well.
var reCollection = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\bomnibus`, `\bbox(ed)?[ -]?sets?\b`, `schuber`, `gesamtausgabe`, `gesamtb(a|ä|Ä)nd`, `doppelb(a|ä|Ä)nd`,
	`\bcompendium\b`, `\b\d+[ -]?in[ -]?1\b`, `\b(complete|ultimate)( series)? collection\b`, `\bbundle`,
}, "|"))

// reRange matches a range of volumes ("Bände 1-3", "Books 1-4", "#1-3"). With spaces around the dash
// only the end of the title or punctuation may follow, so "Vol. 3 - 100 Days" is one volume.
var reRange = regexp.MustCompile(`(?i)(?:\bb(?:a|ä|Ä)nd(?:e|en)?\b|\bbd\.|\bbooks?\b|\bvol(?:\.|ume)?s?|\bteile?\b|\btomes?\b|#)\s*` +
	`(\d+)(?:[-–—](\d+)\b|\s+[-–—]\s+(\d+)\s*(?:$|[^\p{L}\p{N}\s]))`)

// reSammelband: a "Sammelband" with a number is one volume of a series of such books.
var reSammelband = regexp.MustCompile(`(?i)sammelb(?:a|ä|Ä)nde?\s*(?:(?:nr\.?|#)?\s*(\d+)(\s*[-–—]\s*\d+)?)?`)

// IsCollection reports whether the title names a collected edition rather than a single volume.
func IsCollection(title string) bool {
	if reCollection.MatchString(title) {
		return true
	}
	for _, m := range reRange.FindAllStringSubmatch(title, -1) {
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2] + m[3])
		if to > from && to-from < 100 { // "Band 2 - 1984" is volume 2 with a title
			return true
		}
	}
	m := reSammelband.FindStringSubmatch(title)
	return m != nil && (m[1] == "" || m[2] != "")
}
