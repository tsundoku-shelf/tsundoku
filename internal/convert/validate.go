package convert

import (
	"errors"
	"fmt"
	"os"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// validateOutput checks that a converted file is worth replacing the original with: it is not trivially
// small, opens with the media package and has content (spine items for an EPUB, pages for a CBZ; for a
// CBZ at least minPages if that is above 0). It returns the page count (0 for EPUBs).
func validateOutput(p, target string, minPages int) (int, error) {
	st, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	if st.Size() < minOutputBytes {
		return 0, fmt.Errorf("the output is only %d bytes", st.Size())
	}
	switch target {
	case TargetEPUB, TargetKEPUB:
		if _, err := media.ReadEPUB(p); err != nil {
			return 0, fmt.Errorf("the EPUB does not open: %w", err)
		}
		n, err := media.EPUBSpineCount(p)
		if err != nil {
			return 0, fmt.Errorf("the EPUB does not open: %w", err)
		}
		if n == 0 {
			return 0, errors.New("the EPUB has no content (empty reading order)")
		}
		return 0, nil
	case TargetCBZ:
		m, _, err := media.ReadComic(p, media.CBZ)
		if err != nil {
			return 0, fmt.Errorf("the CBZ does not open: %w", err)
		}
		if m.PageCount == 0 {
			return 0, errors.New("the CBZ has no pages")
		}
		if m.PageCount < minPages {
			return 0, fmt.Errorf("the CBZ has %d pages, expected %d", m.PageCount, minPages)
		}
		return m.PageCount, nil
	}
	return 0, fmt.Errorf("unknown target format %q", target)
}
