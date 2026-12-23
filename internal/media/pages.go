package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// ReadPages reads only the page count of a file, without covers or other metadata. The returned Meta
// has PageCount (0 if it cannot be determined) and PagesEstimated set. An error means that the file
// could not be read.
func ReadPages(ctx context.Context, p string, f Format) (*Meta, error) {
	switch f {
	case EPUB:
		return readEPUB(p, false)
	case MOBI, AZW3:
		return readMOBIPages(p)
	case PDF:
		return readPDFPages(ctx, p)
	case CBZ, CBR, CB7:
		a, err := OpenArchive(p, f)
		if err != nil {
			return nil, err
		}
		defer a.Close()
		return &Meta{PageCount: len(PageNames(a))}, nil
	}
	return nil, fmt.Errorf("unsupported format %q", f)
}

func readPDFPages(ctx context.Context, p string) (*Meta, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	f.Close()
	tool := mutool()
	if tool == "" {
		return &Meta{PageCount: countPDFPages(p)}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := showPDF(ctx, tool, p, "trailer/Root/Pages/Count")
	if err != nil {
		return nil, fmt.Errorf("count the pages of the PDF: %w", err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return &Meta{PageCount: max(n, 0)}, nil
}

// MOBI and AZW3 have no pages; the count is estimated from the length of the uncompressed text
// (markup included), which the PalmDOC header holds.
const (
	mobiBytesPerPage = 2300
	maxMobiText      = 1 << 29
)

// setMOBIPages estimates the page count from record 0.
func setMOBIPages(m *Meta, rec0 []byte) {
	m.BookPages = true
	if len(rec0) < 8 {
		return
	}
	if n := int64(binary.BigEndian.Uint32(rec0[4:8])); n > 0 && n <= maxMobiText {
		m.PageCount, m.PagesEstimated = int((n+mobiBytesPerPage-1)/mobiBytesPerPage), true
	}
}

func readMOBIPages(p string) (*Meta, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The database header (78 bytes) is followed by the record list; its first entry is record 0.
	var hdr [82]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil, fmt.Errorf("invalid MOBI: %w", err)
	}
	if typ := string(hdr[60:68]); typ != "BOOKMOBI" && typ != "TEXtREAd" {
		return nil, fmt.Errorf("invalid MOBI: unknown type %q", typ)
	}
	if binary.BigEndian.Uint16(hdr[76:78]) == 0 {
		return nil, fmt.Errorf("invalid MOBI: no records")
	}
	var rec0 [8]byte
	if _, err := f.ReadAt(rec0[:], int64(binary.BigEndian.Uint32(hdr[78:82]))); err != nil {
		return nil, fmt.Errorf("invalid MOBI: %w", err)
	}
	m := &Meta{}
	setMOBIPages(m, rec0[:])
	return m, nil
}
