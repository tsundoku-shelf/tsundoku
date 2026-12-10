package convert

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pgaskin/kepubify/v4/kepub"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// convertBook turns a MOBI, AZW3 or PDF into an EPUB with Calibre and an EPUB into a Kobo EPUB with
// kepubify. A kepub target from MOBI goes through both.
func (s *Service) convertBook(ctx context.Context, t *task) (string, error) {
	epub := t.src
	if t.srcFmt != string(media.EPUB) {
		epub = filepath.Join(t.tmp, "calibre.epub")
		if _, err := s.runTool(ctx, toolCalibre, t.src, epub); err != nil {
			return "", err
		}
		if st, err := os.Stat(epub); err != nil || st.Size() == 0 {
			return "", fmt.Errorf("%s produced no output", toolCalibre)
		}
	}
	if t.lib.target != TargetKEPUB {
		return epub, nil
	}
	out := filepath.Join(t.tmp, "out.kepub.epub")
	if err := kepubify(ctx, epub, out); err != nil {
		return "", fmt.Errorf("converting to Kobo EPUB: %w", err)
	}
	return out, nil
}

// Kepubify converts the EPUB at src into a Kobo EPUB at dst, in-process. It is the same conversion a
// library with the kepub target applies; the Kobo sync uses it to deliver plain EPUBs on demand.
func Kepubify(ctx context.Context, src, dst string) error { return kepubify(ctx, src, dst) }

// kepubify converts the EPUB at src into a Kobo EPUB at dst, in-process.
func kepubify(ctx context.Context, src, dst string) (err error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("kepubify: %v", r)
		}
	}()
	return kepub.NewConverter().Convert(ctx, f, zr)
}
