// Package nfo reads and writes the NFO sidecar files that hold series and
// author metadata next to the files on disk:
//
//	<series folder>/series.nfo
//	<author folder>/author.nfo
//
// The files are plain XML in the style of Kodi/Jellyfin NFOs, so they stay
// readable by humans and other tools. See docs/nfo.md for the format.
package nfo

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
)

const (
	SeriesFile = "series.nfo"
	AuthorFile = "author.nfo"
)

// ProviderID links an entry to a metadata provider, e.g. type="anilist" value="30013".
type ProviderID struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// Series is the content of series.nfo.
type Series struct {
	XMLName          xml.Name     `xml:"series"`
	Title            string       `xml:"title"`
	SortTitle        string       `xml:"sorttitle,omitempty"`
	OriginalTitle    string       `xml:"originaltitle,omitempty"`
	Kind             string       `xml:"kind,omitempty"`   // book, manga, comic
	Status           string       `xml:"status,omitempty"` // ongoing, ended, hiatus, cancelled
	Year             int          `xml:"year,omitempty"`
	Publisher        string       `xml:"publisher,omitempty"`
	Language         string       `xml:"language,omitempty"`
	ReadingDirection string       `xml:"readingdirection,omitempty"` // ltr, rtl, vertical
	AgeRating        string       `xml:"agerating,omitempty"`
	Summary          string       `xml:"summary,omitempty"`
	Authors          []string     `xml:"author,omitempty"`
	Genres           []string     `xml:"genre,omitempty"`
	Tags             []string     `xml:"tag,omitempty"`
	TotalVolumes     int          `xml:"totalvolumes,omitempty"`
	IDs              []ProviderID `xml:"uniqueid,omitempty"`
	Locked           []string     `xml:"lockedfield,omitempty"` // fields the metadata refresh must not overwrite
}

// Author is the content of author.nfo.
type Author struct {
	XMLName   xml.Name     `xml:"author"`
	Name      string       `xml:"name"`
	SortName  string       `xml:"sortname,omitempty"`
	Born      string       `xml:"born,omitempty"` // YYYY-MM-DD or YYYY
	Died      string       `xml:"died,omitempty"`
	Biography string       `xml:"biography,omitempty"`
	Website   string       `xml:"website,omitempty"`
	IDs       []ProviderID `xml:"uniqueid,omitempty"`
	Locked    []string     `xml:"lockedfield,omitempty"`
}

// ReadSeries reads series.nfo from dir. It returns (nil, nil) if the file does not exist.
func ReadSeries(dir string) (*Series, error) {
	var s Series
	ok, err := read(filepath.Join(dir, SeriesFile), &s)
	if !ok {
		return nil, err
	}
	return &s, nil
}

// ReadAuthor reads author.nfo from dir. It returns (nil, nil) if the file does not exist.
func ReadAuthor(dir string) (*Author, error) {
	var a Author
	ok, err := read(filepath.Join(dir, AuthorFile), &a)
	if !ok {
		return nil, err
	}
	return &a, nil
}

// WriteSeries writes series.nfo into dir atomically.
func WriteSeries(dir string, s *Series) error { return write(filepath.Join(dir, SeriesFile), s) }

// WriteAuthor writes author.nfo into dir atomically.
func WriteAuthor(dir string, a *Author) error { return write(filepath.Join(dir, AuthorFile), a) }

func read(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := xml.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	return true, nil
}

func write(path string, v any) error {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	buf.WriteByte('\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".nfo-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
