package media

import "fmt"

// Read extracts the embedded metadata and cover of the file at p.
// Even on error the returned Meta is non-nil, so the file can be listed with what is known.
func Read(p string, f Format) (*Meta, error) {
	var (
		m   *Meta
		err error
	)
	switch f {
	case EPUB:
		m, err = ReadEPUB(p)
	case MOBI, AZW3:
		m, err = ReadMOBI(p)
	case PDF:
		m, err = ReadPDF(p)
	case CBZ, CBR, CB7:
		m, _, err = ReadComic(p, f)
	default:
		err = fmt.Errorf("unsupported format %q", f)
	}
	if m == nil {
		m = &Meta{}
	}
	return m, err
}
