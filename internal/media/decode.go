package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"

	_ "image/gif" // register decoders
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

// MaxImagePixels is the largest image (width * height) that DecodeImage will decode. It protects against
// decompression bombs: a tiny file that declares huge dimensions and makes the decoder allocate many GB.
const MaxImagePixels = 100_000_000

// ErrImageTooLarge is returned when an image has invalid or excessive dimensions.
var ErrImageTooLarge = errors.New("image dimensions too large")

// DecodeImage decodes untrusted image bytes. The header is read first and images with non-positive dimensions or
// more than MaxImagePixels pixels are rejected with ErrImageTooLarge before any pixel buffer is allocated.
func DecodeImage(data []byte) (image.Image, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImagePixels/cfg.Height {
		return nil, "", fmt.Errorf("%w: %dx%d", ErrImageTooLarge, cfg.Width, cfg.Height)
	}
	return image.Decode(bytes.NewReader(data))
}
