package metadata

import (
	"regexp"
	"strconv"
	"strings"
)

// A generic volume label is a title that only says "volume N" ("Band 1", "Vol. 3", "#2", "第4巻", "7"):
// it is no good as a search term, the series title is.
var reGenericVolume = regexp.MustCompile(`(?i)^(?:(?:band|bd|vol|volume|tome|tom|t|book|buch|teil|part|nr|no|n°|issue|livre|numero|número|volumen)\.?\s*)?#?\s*(\d{1,4}(?:[.,]\d)?)$`)
var reGenericVolumeCJK = regexp.MustCompile(`^第\s*(\d{1,4})\s*[巻卷册冊集話话]$|^(\d{1,4})\s*[巻卷册冊]$`)

// Patterns of a volume number inside a candidate title, most specific first.
var reTitleVolumes = []*regexp.Regexp{
	regexp.MustCompile(`#\s*(\d{1,4}(?:\.\d)?)`),
	regexp.MustCompile(`(?i)(?:^|[\s:(\-–,])(?:vol|volume|band|bd|tome|tom|volumen)\.?\s*(\d{1,4}(?:\.\d)?)(?:$|[\s:)\-–,.])`),
	regexp.MustCompile(`第\s*(\d{1,4})\s*[巻卷册冊]`),
	regexp.MustCompile(`\s(\d{1,3})$`),
}

func parseVolumeNumber(s string) *float64 {
	n, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	if err != nil {
		return nil
	}
	return &n
}

// CandidateSeries is the series name of a candidate: Series if set, else the part of the title before
// the volume marker ("Biser Strip #41: Asterix" gives "Biser Strip"). Empty if neither is known.
func CandidateSeries(c Candidate) string {
	if s := strings.TrimSpace(c.Series); s != "" {
		return s
	}
	title := strings.TrimSpace(c.Title)
	for _, re := range reTitleVolumes {
		if loc := re.FindStringSubmatchIndex(title); loc != nil {
			return strings.TrimRight(strings.TrimSpace(title[:loc[0]]), " :-–,(")
		}
	}
	return ""
}

// GenericVolumeLabel reports whether title says nothing but a volume number ("Band 1", "#3", "第2巻", a
// bare number, or the series title followed by one) and returns that number.
func GenericVolumeLabel(title, seriesTitle string) (*float64, bool) {
	t := strings.TrimSpace(title)
	if t == "" {
		return nil, false
	}
	if m := reGenericVolume.FindStringSubmatch(t); m != nil {
		if n := parseVolumeNumber(m[1]); n != nil {
			return n, true
		}
	}
	if m := reGenericVolumeCJK.FindStringSubmatch(t); m != nil {
		if n := parseVolumeNumber(m[1] + m[2]); n != nil {
			return n, true
		}
	}
	if s := strings.TrimSpace(seriesTitle); s != "" && len(t) > len(s) && strings.EqualFold(t[:len(s)], s) {
		if rest := strings.TrimSpace(t[len(s):]); rest != "" {
			if n, ok := GenericVolumeLabel(rest, ""); ok {
				return n, true
			}
		}
	}
	return nil, false
}

// TitleVolume derives a volume number from a candidate's title ("Noragami #27: Vol. 27", "Band 3",
// "第2巻", "One Piece 12"), or nil.
func TitleVolume(title string) *float64 {
	title = strings.TrimSpace(title)
	for _, re := range reTitleVolumes {
		if m := re.FindStringSubmatch(title); m != nil {
			if n := parseVolumeNumber(m[1]); n != nil {
				return n
			}
		}
	}
	return nil
}
