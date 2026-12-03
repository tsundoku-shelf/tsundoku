package media

import (
	"encoding/xml"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

// ComicInfo is the subset of the ComicRack ComicInfo.xml schema (v2.0/2.1) that Tsundoku uses.
type ComicInfo struct {
	XMLName     xml.Name `xml:"ComicInfo"`
	Title       string   `xml:"Title"`
	Series      string   `xml:"Series"`
	Number      string   `xml:"Number"`
	Volume      string   `xml:"Volume"`
	Count       string   `xml:"Count"`
	Summary     string   `xml:"Summary"`
	Year        string   `xml:"Year"`
	Month       string   `xml:"Month"`
	Day         string   `xml:"Day"`
	Writer      string   `xml:"Writer"`
	Penciller   string   `xml:"Penciller"`
	Inker       string   `xml:"Inker"`
	Colorist    string   `xml:"Colorist"`
	Letterer    string   `xml:"Letterer"`
	CoverArtist string   `xml:"CoverArtist"`
	Editor      string   `xml:"Editor"`
	Translator  string   `xml:"Translator"`
	Publisher   string   `xml:"Publisher"`
	Genre       string   `xml:"Genre"`
	LanguageISO string   `xml:"LanguageISO"`
	GTIN        string   `xml:"GTIN"`
	AgeRating   string   `xml:"AgeRating"`
	Manga       string   `xml:"Manga"`
	PageCount   string   `xml:"PageCount"`
	Pages       []struct {
		Image int    `xml:"Image,attr"`
		Type  string `xml:"Type,attr"`
	} `xml:"Pages>Page"`
}

// ReadComic reads ComicInfo.xml, the page count and the cover from a CBZ, CBR or CB7 file.
// The returned ComicInfo is nil if the archive has none. A non-nil Meta is returned even
// together with an error, so that broken files can still be listed.
func ReadComic(p string, f Format) (*Meta, *ComicInfo, error) {
	a, err := OpenArchive(p, f)
	if err != nil {
		return nil, nil, err
	}
	defer a.Close()

	pages := PageNames(a)
	var infoName string
	for _, n := range a.Names() {
		if strings.EqualFold(path.Base(n), "ComicInfo.xml") {
			infoName = n
			break
		}
	}

	// Read ComicInfo first: it may point to a cover page other than the first one.
	var ci *ComicInfo
	if infoName != "" {
		files, err := a.ReadFiles([]string{infoName}, 4<<20)
		if err != nil {
			return nil, nil, err
		}
		if data, ok := files[infoName]; ok {
			var parsed ComicInfo
			if err := xml.Unmarshal(data, &parsed); err == nil {
				ci = &parsed
			}
		}
	}

	m := &Meta{PageCount: len(pages)}
	if ci != nil {
		applyComicInfo(m, ci)
		m.PageCount = len(pages)
	}

	if len(pages) == 0 {
		return m, ci, fmt.Errorf("archive contains no images")
	}
	cover := pages[0]
	if ci != nil {
		for _, pg := range ci.Pages {
			if pg.Type == "FrontCover" && pg.Image >= 0 && pg.Image < len(pages) {
				cover = pages[pg.Image]
				break
			}
		}
	}
	files, err := a.ReadFiles([]string{cover}, maxCoverBytes)
	if err != nil {
		return m, ci, fmt.Errorf("read cover: %w", err)
	}
	m.Cover = files[cover]
	return m, ci, nil
}

func applyComicInfo(m *Meta, ci *ComicInfo) {
	m.Title = strings.TrimSpace(ci.Title)
	m.Series = strings.TrimSpace(ci.Series)
	if n, ok := parseNumber(ci.Number); ok {
		m.Number = &n
	} else if n, ok := parseNumber(ci.Volume); ok && n < 1000 {
		// <Volume> often holds the series start year for comics; only use it when it is not a year.
		m.Number = &n
	}
	m.Summary = strings.TrimSpace(ci.Summary)
	m.Publisher = strings.TrimSpace(ci.Publisher)
	m.Language = strings.TrimSpace(ci.LanguageISO)
	m.ISBN = strings.TrimSpace(ci.GTIN)
	m.AgeRating = strings.TrimSpace(ci.AgeRating)
	m.RightToLeft = strings.EqualFold(strings.TrimSpace(ci.Manga), "YesAndRightToLeft")
	if y, err := strconv.Atoi(strings.TrimSpace(ci.Year)); err == nil && y > 0 {
		m.Year = y
		m.ReleaseDate = fmt.Sprintf("%04d", y)
		if mo, err := strconv.Atoi(strings.TrimSpace(ci.Month)); err == nil && mo >= 1 && mo <= 12 {
			m.ReleaseDate += fmt.Sprintf("-%02d", mo)
			if d, err := strconv.Atoi(strings.TrimSpace(ci.Day)); err == nil && d >= 1 && d <= 31 {
				m.ReleaseDate += fmt.Sprintf("-%02d", d)
			}
		}
	}
	m.Genres = append(m.Genres, splitList(ci.Genre)...)
	for _, c := range []struct{ list, role string }{
		{ci.Writer, "writer"}, {ci.Penciller, "penciller"}, {ci.Inker, "inker"},
		{ci.Colorist, "colorist"}, {ci.Letterer, "letterer"}, {ci.CoverArtist, "cover_artist"},
		{ci.Editor, "editor"}, {ci.Translator, "translator"},
	} {
		for _, name := range splitList(c.list) {
			m.Authors = append(m.Authors, Person{Name: name, Role: c.role})
		}
	}
}

// parseNumber parses issue/volume numbers such as "1", "001", "1.5" or "12a" (-> 12).
func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || s[end] == '.') {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimRight(s[:end], "."), 64)
	return n, err == nil
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func readHead(p string, n int) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	k, err := f.Read(buf)
	if k == 0 && err != nil {
		return nil, err
	}
	return buf[:k], nil
}
