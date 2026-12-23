package metadata

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// providerVolumes is the volume list one provider delivered for a series.
type providerVolumes struct {
	provider string
	series   string // the series title as that provider names it; may be empty
	list     []VolumeMetadata
}

// saveKnownVolumes replaces the volumes providers know of for a series (table series_known_volumes)
// and notes the time. Each list first goes through filterVolumes (the junk and language filter of CleanVolumes) with the language of the series (lang,
// ISO 639-1, may be ""): no box sets, no volumes of other languages while others remain. The lists are in provider priority order: the first provider that knows a number wins, but a
// later one may add the release date or the title the first did not have, and a volume in the language
// of the series replaces one that is not. Numbers of zero or below are not volumes. Titles are cleaned
// by CleanVolumeTitle; a volume without a meaningful one gets none. Providers that list no volumes
// (AniList, MangaUpdates) only set series.total_volumes.
func saveKnownVolumes(ctx context.Context, tx db.Queryer, seriesID int64, lists []providerVolumes, lang string) error {
	known, err := mergeKnownVolumes(ctx, tx, seriesID, lists, lang)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM series_known_volumes WHERE series_id = ?`, seriesID); err != nil {
		return err
	}
	for _, k := range known {
		if _, err := tx.ExecContext(ctx, `INSERT INTO series_known_volumes (series_id, number, release_date, provider, title, language, author) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			seriesID, k.number, k.date, k.provider, k.title, k.lang, k.author); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE series SET volumes_checked_at = datetime('now') WHERE id = ?`, seriesID)
	return err
}

// knownVolume is one volume of a series as saveKnownVolumes stores it.
type knownVolume struct {
	number                      float64
	date, provider, title, lang string
	// author is the volume's authors joined with ", " (empty if no provider named any).
	author string
}

// mergeKnownVolumes merges the volume lists of the providers into one entry per number (see
// saveKnownVolumes for the rules), in the order the numbers first appeared.
func mergeKnownVolumes(ctx context.Context, tx db.Queryer, seriesID int64, lists []providerVolumes, lang string) ([]knownVolume, error) {
	var ownTitle string
	if err := tx.QueryRowContext(ctx, `SELECT title FROM series WHERE id = ?`, seriesID).Scan(&ownTitle); err != nil {
		return nil, err
	}
	return mergeVolumeLists(ownTitle, lists, lang), nil
}

// mergeVolumeLists is mergeKnownVolumes for a series with the title ownTitle, stored or not.
func mergeVolumeLists(ownTitle string, lists []providerVolumes, lang string) []knownVolume {
	lang = LanguageCode(lang)
	seen := map[float64]knownVolume{}
	var order []float64
	for _, l := range lists {
		for _, v := range filterVolumes(l.list, lang, ownTitle, l.series) {
			if v.Number <= 0 {
				continue
			}
			title := CleanVolumeTitle(v.Title, v.Number, ownTitle, l.series)
			vl := LanguageCode(v.Language)
			if vl == "" && lang != "" {
				// A provider of another language lists its volumes in that language.
				for pl, names := range languageProviders {
					if pl != lang && slices.Contains(names, l.provider) {
						vl = pl
						break
					}
				}
			}
			if lang != "" && vl != "" && vl != lang {
				// Number and date stay, the title is in the wrong language; a later provider may give one.
				title = ""
			}
			author := strings.Join(cleanNames(v.Authors), ", ")
			cur, ok := seen[v.Number]
			switch {
			case !ok:
				seen[v.Number] = knownVolume{v.Number, v.ReleaseDate, l.provider, title, vl, author}
				order = append(order, v.Number)
			default:
				if lang != "" && vl == lang && cur.lang != lang && title != "" {
					// The same volume in the language of the series: its title and date are the better ones.
					date := v.ReleaseDate
					if date == "" {
						date = cur.date
					}
					if author == "" {
						author = cur.author
					}
					cur = knownVolume{v.Number, date, l.provider, title, vl, author}
				}
				if cur.author == "" && author != "" {
					cur.author = author
				}
				if cur.date == "" && v.ReleaseDate != "" {
					cur.date = v.ReleaseDate
				}
				if cur.title == "" && title != "" {
					cur.title = title
				}
				seen[v.Number] = cur
			}
		}
	}
	out := make([]knownVolume, 0, len(order))
	for _, n := range order {
		out = append(out, seen[n])
	}
	return out
}

var (
	// "Vol. 3", "Volume 3", "Band 3", "Tome 3", "Book 3", "#3" and the like, at the start.
	volMarker = regexp.MustCompile(`(?i)^(?:volume|vol\.?|band|bd\.?|tome|book|buch|teil|part|issue|no\.?|nr\.?|#)\s*(\d+(?:[.,]\d+)?)`)
	volNumber = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)`)
	// A trailing "(Series, #3)" or "(Series 3)" that Goodreads and Hardcover add to book titles.
	volTrailing = regexp.MustCompile(`\s*\([^()]*#\s*\d+(?:[.,]\d+)?\)\s*$`)
	volSpaces   = regexp.MustCompile(`\s+`)
)

const volSeps = " \t,:;.-–—|/"

// CleanVolumeTitle reduces the title a provider gives a volume to the part that tells volumes apart. A title
// that is only the series name, "Volume 3", "Band 3", "#3" or the number is dropped (result ""); a series name
// and a volume marker in front are cut off: "Series, Vol. 3: Real Title" and "Series 3 - Real Title" give
// "Real Title". series names are the titles the series goes by; a title that merely starts with the
// series name ("Harry Potter and the Chamber of Secrets") is left alone.
func CleanVolumeTitle(title string, number float64, series ...string) string {
	s := strings.TrimSpace(volSpaces.ReplaceAllString(title, " "))
	s = strings.TrimSpace(volTrailing.ReplaceAllString(s, ""))
	if s == "" {
		return ""
	}
	// Cut the series name in front: only if a separator, a volume marker or the number follows.
	for _, name := range series {
		name = strings.TrimSpace(name)
		rest, ok := trimPrefixFold(s, name)
		if name == "" || !ok {
			continue
		}
		trimmed := strings.TrimLeft(rest, " \t")
		switch {
		case strings.Trim(rest, volSeps) == "":
			return ""
		case trimmed == rest && !startsWithSep(rest):
			continue // a longer word: "Narutomaki"
		case trimmed != rest && !startsWithSep(trimmed) && !volMarker.MatchString(trimmed) && !numberAt(trimmed, number):
			continue // "Harry Potter and the ..." keeps its name
		}
		s = rest
		break
	}
	s = strings.TrimLeft(s, volSeps)
	if m := volMarker.FindStringSubmatch(s); m != nil && volBoundary(s[len(m[0]):]) {
		s = s[len(m[0]):]
	} else if m := volNumber.FindStringSubmatch(s); m != nil && sameNumber(m[1], number) && volBoundary(s[len(m[0]):]) {
		s = s[len(m[0]):]
	}
	s = strings.Trim(s, volSeps)
	if s == "" {
		return ""
	}
	for _, name := range series {
		if strings.EqualFold(s, strings.TrimSpace(name)) {
			return ""
		}
	}
	if utf8.RuneCountInString(s) > 160 {
		s = string([]rune(s)[:160])
	}
	return s
}

func startsWithSep(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r != utf8.RuneError && strings.ContainsRune(",:;-–—|/", r)
}

// volBoundary reports whether rest ends or goes on with a separator, so "3" is not cut from "3 Body Problem".
func volBoundary(rest string) bool {
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return r != utf8.RuneError && (strings.ContainsRune(",:;.-–—|/", r) || (unicode.IsSpace(r) && volSepAfterSpace(rest)))
}

// volSepAfterSpace: "3 - Title" and "3: Title" have a separator after the space, "3 Body Problem" has not.
func volSepAfterSpace(rest string) bool {
	t := strings.TrimLeft(rest, " \t")
	return t == "" || startsWithSep(t)
}

func numberAt(s string, number float64) bool {
	m := volNumber.FindStringSubmatch(s)
	return m != nil && sameNumber(m[1], number) && volBoundary(s[len(m[0]):])
}

func sameNumber(text string, number float64) bool {
	f, err := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 64)
	return err == nil && f == number
}

// trimPrefixFold cuts name off the start of s, ignoring case.
func trimPrefixFold(s, name string) (string, bool) {
	for i := range s {
		if i > 0 && strings.EqualFold(s[:i], name) {
			return s[i:], true
		}
	}
	if strings.EqualFold(s, name) {
		return "", true
	}
	return s, false
}

// cleanNames trims the names and drops empty and repeated ones.
func cleanNames(in []string) []string {
	var out []string
	for _, n := range in {
		n = strings.TrimSpace(n)
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
