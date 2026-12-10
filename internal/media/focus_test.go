package media_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// blobPicture is a flat 800 x 200 picture with a detailed, skin-coloured disc ("a face") at (cx, cy).
func blobPicture(bg color.RGBA, cx, cy, r int, detail bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 800, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 800; x++ {
			c := bg
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy < r*r {
				c = color.RGBA{224, 172, 140, 255}
				if detail && ((x/5)+(y/5))%3 == 0 {
					c = color.RGBA{120, 70, 60, 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestFindFocusFindsOffCentreMotif(t *testing.T) {
	for _, bg := range []color.RGBA{{255, 255, 255, 255}, {20, 20, 24, 255}, {90, 130, 200, 255}} {
		f, err := media.FindFocus(pngOf(t, blobPicture(bg, 600, 80, 50, true)))
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(f.X-0.75) > 0.1 || math.Abs(f.Y-0.4) > 0.15 {
			t.Errorf("bg %v: focus (%.2f, %.2f), want about (0.75, 0.40)", bg, f.X, f.Y)
		}
		if f.Aspect != 4 {
			t.Errorf("aspect %v, want 4", f.Aspect)
		}
		if f.X < f.X0 || f.X > f.X0+f.W || f.Y < f.Y0 || f.Y > f.Y0+f.H {
			t.Errorf("focus %v outside its box", f)
		}
	}
}

func TestFindFocusSkinWithoutDetail(t *testing.T) {
	f, err := media.FindFocus(pngOf(t, blobPicture(color.RGBA{240, 240, 240, 255}, 150, 120, 45, false)))
	if err != nil {
		t.Fatal(err)
	}
	if f.X > 0.35 {
		t.Errorf("focus x %.2f, want the left side", f.X)
	}
}

func TestFindFocusFlatFallsBackToCentre(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 100))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	f, err := media.FindFocus(pngOf(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if f.X != 0.5 || f.Y != 0.5 {
		t.Errorf("flat picture: focus (%.2f, %.2f), want the centre", f.X, f.Y)
	}
}

func TestFindFocusIgnoresText(t *testing.T) {
	// Hard black/white stripes (text-like) on one side, a soft detailed motif on the other.
	img := blobPicture(color.RGBA{255, 255, 255, 255}, 650, 100, 50, true)
	for y := 40; y < 160; y++ {
		for x := 60; x < 300; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if (x/3)%2 == 0 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	f, err := media.FindFocus(pngOf(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if f.X < 0.6 {
		t.Errorf("focus x %.2f, want the motif on the right", f.X)
	}
}

func TestFindFocusRejectsGarbage(t *testing.T) {
	if _, err := media.FindFocus([]byte("nope")); err == nil {
		t.Error("expected an error")
	}
}
