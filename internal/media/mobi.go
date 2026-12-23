package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// ErrDRM is returned for files that are protected by DRM and cannot be read.
var ErrDRM = errors.New("file is DRM-protected")

// EXTH record types used by Kindle files.
const (
	exthAuthor      = 100
	exthPublisher   = 101
	exthDescription = 103
	exthISBN        = 104
	exthSubject     = 105
	exthPubDate     = 106
	exthCoverOffset = 201
	exthTitle       = 503
	exthLanguage    = 524
)

// ReadMOBI reads the metadata (EXTH records) and cover image of a MOBI, AZW or AZW3 file.
func ReadMOBI(p string) (*Meta, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}

	var hdr [78]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil, fmt.Errorf("invalid MOBI: %w", err)
	}
	if typ := string(hdr[60:68]); typ != "BOOKMOBI" && typ != "TEXtREAd" {
		return nil, fmt.Errorf("invalid MOBI: unknown type %q", typ)
	}
	n := int(binary.BigEndian.Uint16(hdr[76:78]))
	if n == 0 {
		return nil, errors.New("invalid MOBI: no records")
	}
	list := make([]byte, 8*n)
	if _, err := io.ReadFull(f, list); err != nil {
		return nil, fmt.Errorf("invalid MOBI: %w", err)
	}
	offsets := make([]int64, n+1)
	for i := 0; i < n; i++ {
		offsets[i] = int64(binary.BigEndian.Uint32(list[8*i:]))
	}
	offsets[n] = st.Size()
	record := func(i int, limit int64) ([]byte, error) {
		if i < 0 || i >= n || offsets[i] > offsets[i+1] || offsets[i+1] > st.Size() {
			return nil, fmt.Errorf("invalid MOBI: bad record %d", i)
		}
		size := offsets[i+1] - offsets[i]
		if size > limit {
			return nil, fmt.Errorf("record %d too large", i)
		}
		buf := make([]byte, size)
		_, err := f.ReadAt(buf, offsets[i])
		return buf, err
	}

	rec0, err := record(0, 1<<20)
	if err != nil {
		return nil, err
	}
	m := &Meta{Title: strings.TrimRight(string(hdr[:32]), "\x00")}
	if len(rec0) < 16 {
		return m, errors.New("invalid MOBI: short header")
	}
	setMOBIPages(m, rec0)
	if enc := binary.BigEndian.Uint16(rec0[12:14]); enc != 0 {
		return m, ErrDRM
	}
	if len(rec0) < 132 || string(rec0[16:20]) != "MOBI" {
		return m, nil // plain PalmDOC: no further metadata
	}
	be := binary.BigEndian
	headerLen := int(be.Uint32(rec0[20:24]))
	utf8 := be.Uint32(rec0[28:32]) == 65001
	decode := func(b []byte) string {
		if utf8 {
			return strings.TrimSpace(string(b))
		}
		s, _ := charmap.Windows1252.NewDecoder().Bytes(b)
		return strings.TrimSpace(string(s))
	}
	if off, l := int(be.Uint32(rec0[84:88])), int(be.Uint32(rec0[88:92])); l > 0 && off+l <= len(rec0) {
		m.Title = decode(rec0[off : off+l])
	}
	firstImage := int(be.Uint32(rec0[108:112]))

	coverOffset := -1
	if be.Uint32(rec0[128:132])&0x40 != 0 {
		exth := 16 + headerLen
		if exth+12 <= len(rec0) && string(rec0[exth:exth+4]) == "EXTH" {
			count := int(be.Uint32(rec0[exth+8:]))
			pos := exth + 12
			for i := 0; i < count && pos+8 <= len(rec0); i++ {
				typ := be.Uint32(rec0[pos:])
				size := int(be.Uint32(rec0[pos+4:]))
				if size < 8 || pos+size > len(rec0) {
					break
				}
				data := rec0[pos+8 : pos+size]
				pos += size
				switch typ {
				case exthAuthor:
					// Kindle files often hold "Last, First"; keep it as written, sorting comes later.
					if v := decode(data); v != "" {
						m.Authors = append(m.Authors, Person{Name: v, Role: "author"})
					}
				case exthPublisher:
					m.Publisher = decode(data)
				case exthDescription:
					m.Summary = stripTags(decode(data))
				case exthISBN:
					m.ISBN = strings.ReplaceAll(decode(data), "-", "")
				case exthSubject:
					if v := decode(data); v != "" {
						m.Genres = append(m.Genres, v)
					}
				case exthPubDate:
					m.ReleaseDate, m.Year = normalizeDate(decode(data))
				case exthTitle:
					if v := decode(data); v != "" {
						m.Title = v
					}
				case exthLanguage:
					m.Language = decode(data)
				case exthCoverOffset:
					if len(data) == 4 {
						coverOffset = int(be.Uint32(data))
					}
				}
			}
		}
	}

	if coverOffset >= 0 && coverOffset != 0xFFFFFFFF && firstImage > 0 && firstImage != 0xFFFFFFFF {
		if img, err := record(firstImage+coverOffset, maxCoverBytes); err == nil {
			m.Cover = img
		}
	}
	return m, nil
}
