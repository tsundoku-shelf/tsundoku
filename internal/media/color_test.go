package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func solid(t *testing.T, w, h int, fill func(x, y int) color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func hexDist(t *testing.T, got string, r, g, b int) int {
	t.Helper()
	var gr, gg, gb int
	if _, err := sscanHex(got, &gr, &gg, &gb); err != nil {
		t.Fatalf("bad colour %q", got)
	}
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return abs(gr-r) + abs(gg-g) + abs(gb-b)
}

func sscanHex(s string, r, g, b *int) (int, error) {
	return fmt.Sscanf(s, "#%02x%02x%02x", r, g, b)
}

func TestDominantColorPrefersVibrantOverPaper(t *testing.T) {
	// 70% white paper, a red block and a little black.
	data := solid(t, 200, 300, func(x, y int) color.Color {
		switch {
		case y < 60:
			return color.RGBA{220, 30, 40, 255}
		case y < 90:
			return color.RGBA{10, 10, 10, 255}
		}
		return color.RGBA{250, 250, 248, 255}
	})
	got := DominantColor(data)
	if d := hexDist(t, got, 220, 30, 40); d > 40 {
		t.Fatalf("DominantColor = %s, want about #dc1e28", got)
	}
}

func TestDominantColorFallsBackToMostCommon(t *testing.T) {
	data := solid(t, 100, 150, func(x, y int) color.Color { return color.RGBA{240, 240, 240, 255} })
	got := DominantColor(data)
	if got == "" || hexDist(t, got, 240, 240, 240) > 20 {
		t.Fatalf("DominantColor = %q, want a light grey", got)
	}
}

func TestDominantColorInvalid(t *testing.T) {
	if got := DominantColor([]byte("nope")); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
