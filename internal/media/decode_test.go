package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"runtime"
	"testing"
)

// bombPNG returns a valid-looking PNG whose IHDR declares w x h pixels but which carries almost no data.
func bombPNG(t *testing.T, w, h uint32) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	// signature (8) + length (4) + "IHDR" (4) + data (13) + crc (4)
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

func TestDecodeImageRejectsBomb(t *testing.T) {
	data := bombPNG(t, 65535, 65535)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := DecodeImage(data)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("err = %v, want ErrImageTooLarge", err)
	}
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 50<<20 {
		t.Errorf("allocated %d bytes while rejecting", grown)
	}
}

func TestDecodeImageRejectsZeroDimension(t *testing.T) {
	if _, _, err := DecodeImage(bombPNG(t, 0, 10)); err == nil {
		t.Fatal("expected error for zero width")
	}
}

func TestDecodeImageOK(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	img, format, err := DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || img.Bounds().Dx() != 8 || img.Bounds().Dy() != 4 {
		t.Errorf("got %s %v", format, img.Bounds())
	}
}

func TestThumbnailAtRejectsBomb(t *testing.T) {
	_, err := ThumbnailAt(bombPNG(t, 65535, 65535), 400)
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("err = %v, want ErrImageTooLarge", err)
	}
}
