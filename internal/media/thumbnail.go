package media

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"

	_ "image/gif" // register decoders
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ThumbnailWidth is the width of generated cover thumbnails. Covers are roughly 2:3,
// so this gives ~600px high images: sharp on high-DPI grids, small enough to load fast.
const ThumbnailWidth = 400

// WriteThumbnail creates a thumbnail of cover (see Thumbnail) and writes it to dst atomically.
func WriteThumbnail(cover []byte, dst string) error {
	data, err := Thumbnail(cover)
	if err != nil {
		return err
	}
	return WriteFileAtomic(dst, data)
}

// Thumbnail decodes a cover image and returns it scaled down to ThumbnailWidth as JPEG.
func Thumbnail(cover []byte) ([]byte, error) { return ThumbnailAt(cover, ThumbnailWidth) }

// ThumbnailAt is like Thumbnail with a custom maximum width; smaller images are not enlarged.
func ThumbnailAt(cover []byte, width int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(cover))
	if err != nil {
		return nil, fmt.Errorf("decode cover: %w", err)
	}
	b := src.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return nil, fmt.Errorf("empty cover image")
	}
	w, h := b.Dx(), b.Dy()
	if w > width {
		h = h * width / w
		w = width
	}
	dstImg := image.NewRGBA(image.Rect(0, 0, w, max(h, 1)))
	// CatmullRom is slower than bilinear but noticeably sharper for text on covers;
	// it only runs once per changed file.
	draw.CatmullRom.Scale(dstImg, dstImg.Bounds(), src, b, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dstImg, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteFileAtomic writes data to a temporary file next to dst and renames it into place,
// creating the parent folder if needed.
func WriteFileAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
