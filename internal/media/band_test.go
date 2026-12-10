package media_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// detailCover returns a flat grey 200 x 300 cover with a checkerboard (lots of edges) from row y0 to y1.
func detailCover(t *testing.T, y0, y1 int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{128, 128, 128, 255}
			if y >= y0 && y < y1 && (x/4+y/4)%2 == 0 {
				c = color.RGBA{250, 20, 20, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCoverBandFollowsDetail(t *testing.T) {
	// The band is 200/3 = 67 rows high; the detail at rows 150..220 is where it must land.
	out, err := media.CoverBand(detailCover(t, 150, 220), 1600)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() < 66 || b.Dy() > 67 {
		t.Fatalf("band is %v, want 200x67", b)
	}
	red := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < 200; x++ {
			if r, g, _, _ := img.At(x, y).RGBA(); r>>8 > 180 && g>>8 < 100 {
				red++
			}
		}
	}
	if share := float64(red) / float64(200*img.Bounds().Dy()); share < 0.3 {
		t.Errorf("band misses the detail, red share %.2f", share)
	}
}

func TestCoverBandScalesDownAndKeepsWide(t *testing.T) {
	wide := image.NewRGBA(image.Rect(0, 0, 3200, 400))
	var buf bytes.Buffer
	_ = png.Encode(&buf, wide)
	out, err := media.CoverBand(buf.Bytes(), 1600)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 400 {
		t.Errorf("wide image: %v, want 1200x400 (centre cut)", b)
	}
	if _, err := media.CoverBand([]byte("nope"), 1600); err == nil {
		t.Error("garbage accepted")
	}
}

// A cover with a big black-and-white title block at the top, an art region in the middle and a flat dark bar at the bottom:
// the band must show the art, not the title.
func TestCoverBandAvoidsText(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	rnd := uint32(7)
	next := func() uint32 { rnd = rnd*1664525 + 1013904223; return rnd >> 8 }
	palette := []color.RGBA{{220, 60, 40, 255}, {240, 170, 30, 255}, {50, 140, 220, 255}, {70, 190, 110, 255}, {170, 70, 200, 255}}
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{235, 230, 215, 255}
			switch {
			case y < 90 && (x/3+y/3)%2 == 0: // big high-contrast "text"
				c = color.RGBA{0, 0, 0, 255}
			case y >= 100 && y < 230:
				c = palette[(next()+uint32(x/8)+uint32(y/8))%5] // colourful art
				if y%8 < 4 {
					c = palette[(x/8+y/8)%5]
				}
			case y >= 250:
				c = color.RGBA{10, 10, 12, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, err := media.CoverBand(buf.Bytes(), 1600)
	if err != nil {
		t.Fatal(err)
	}
	band, _ := jpeg.Decode(bytes.NewReader(out))
	var sat, dark, total int
	for y := 0; y < band.Bounds().Dy(); y++ {
		for x := 0; x < 200; x++ {
			r, g, b, _ := band.At(x, y).RGBA()
			mx, mn := max(r, g, b)>>8, min(r, g, b)>>8
			if mx-mn > 80 {
				sat++
			}
			if mx < 40 {
				dark++
			}
			total++
		}
	}
	if float64(sat)/float64(total) < 0.6 || dark > total/50 {
		t.Errorf("band is not the art: coloured %d/%d, near-black %d", sat, total, dark)
	}
}
