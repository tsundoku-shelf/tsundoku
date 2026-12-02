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

// Element is an element Tsundoku does not know. It is kept when an NFO is read and written again,
// so what other tools (Kodi, Jellyfin, a person) added to the file survives. Comments and
// attributes of the root element are not kept.
type Element struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Inner   string     `xml:",innerxml"`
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
	Extra            []Element    `xml:",any"`                  // unknown elements, written back as they were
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
	Extra     []Element    `xml:",any"` // unknown elements, written back as they were
}

// ReadSeries reads series.nfo from dir. It returns (nil, nil) if the file does not exist.
func ReadSeries(dir string) (*Series, error) {
	s, _, err := ReadSeriesRaw(dir)
	return s, err
}

// ReadSeriesRaw is ReadSeries that also returns the bytes of the file.
func ReadSeriesRaw(dir string) (*Series, []byte, error) {
	p := filepath.Join(dir, SeriesFile)
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	s, err := ParseSeries(data)
	if err != nil {
		return nil, data, fmt.Errorf("parse %s: %w", p, err)
	}
	return s, data, nil
}

// ReadAuthor reads author.nfo from dir. It returns (nil, nil) if the file does not exist.
func ReadAuthor(dir string) (*Author, error) {
	a, _, err := ReadAuthorRaw(dir)
	return a, err
}

// ReadAuthorRaw is ReadAuthor that also returns the bytes of the file.
func ReadAuthorRaw(dir string) (*Author, []byte, error) {
	p := filepath.Join(dir, AuthorFile)
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	a, err := ParseAuthor(data)
	if err != nil {
		return nil, data, fmt.Errorf("parse %s: %w", p, err)
	}
	return a, data, nil
}

// ParseSeries parses the content of a series.nfo.
func ParseSeries(data []byte) (*Series, error) {
	var s Series
	if err := xml.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ParseAuthor parses the content of an author.nfo.
func ParseAuthor(data []byte) (*Author, error) {
	var a Author
	if err := xml.Unmarshal(data, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// MarshalSeries returns the bytes of a series.nfo.
func MarshalSeries(s *Series) ([]byte, error) { return marshal(s) }

// MarshalAuthor returns the bytes of an author.nfo.
func MarshalAuthor(a *Author) ([]byte, error) { return marshal(a) }

// WriteSeries writes series.nfo into dir atomically.
func WriteSeries(dir string, s *Series) error { return write(filepath.Join(dir, SeriesFile), s) }

// WriteAuthor writes author.nfo into dir atomically.
func WriteAuthor(dir string, a *Author) error { return write(filepath.Join(dir, AuthorFile), a) }

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func write(path string, v any) error {
	data, err := marshal(v)
	if err != nil {
		return err
	}
	return WriteAtomic(path, data)
}

// WriteAtomic writes data to a temporary file next to path, flushes it to disk and renames it into
// place. The permissions of an existing file are kept.
func WriteAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nfo-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
