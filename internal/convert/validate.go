package convert

import (
	"errors"
	"fmt"
	"os"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// validateOutput checks that a converted file is worth replacing the original with: it is not trivially
// small, opens with the media package and has content (spine items for an EPUB, pages for a CBZ; for a
// CBZ at least minPages if that is above 0). It returns what was read from the file, for the page count.
func validateOutput(p, target string, minPages int) (*media.Meta, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.Size() < minOutputBytes {
		return nil, fmt.Errorf("the output is only %d bytes", st.Size())
	}
	switch target {
	case TargetEPUB, TargetKEPUB:
		m, err := media.ReadEPUB(p)
		if err != nil {
			return nil, fmt.Errorf("the EPUB does not open: %w", err)
		}
		n, err := media.EPUBSpineCount(p)
		if err != nil {
			return nil, fmt.Errorf("the EPUB does not open: %w", err)
		}
		if n == 0 {
			return nil, errors.New("the EPUB has no content (empty reading order)")
		}
		return m, nil
	case TargetCBZ:
		m, _, err := media.ReadComic(p, media.CBZ)
		if err != nil {
			return nil, fmt.Errorf("the CBZ does not open: %w", err)
		}
		if m.PageCount == 0 {
			return nil, errors.New("the CBZ has no pages")
		}
		if m.PageCount < minPages {
			return nil, fmt.Errorf("the CBZ has %d pages, expected %d", m.PageCount, minPages)
		}
		return m, nil
	}
	return nil, fmt.Errorf("unknown target format %q", target)
}
