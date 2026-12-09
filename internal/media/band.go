package media

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"

	"golang.org/x/image/draw"
)

// BandAspect is the width to height ratio of a picture made from a cover: about what the series header (1280 x 340)
// and the strip across the spines of a bundle show.
const BandAspect = 3.0

// CoverBand cuts a wide band (BandAspect) out of a cover and returns it as JPEG, scaled down to maxWidth (never
// enlarged). The band sits where the artwork has the most detail (edge energy per row); the top fifth, where titles
// and logos usually are, and the very bottom count less. A cover that is already wide is cut at its centre.
func CoverBand(cover []byte, maxWidth int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(cover))
	if err != nil {
		return nil, fmt.Errorf("decode cover: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return nil, fmt.Errorf("cover image too small")
	}
	cw, ch := w, int(math.Round(float64(w)/BandAspect))
	if ch > h { // wider than the band: keep the middle of it
		ch = h
		cw = int(math.Round(float64(h) * BandAspect))
	}
	x0 := b.Min.X + (w-cw)/2
	y0 := b.Min.Y
	if ch < h {
		y0 += bandTop(src, h, ch)
	}
	rect := image.Rect(x0, y0, x0+cw, y0+ch)
	ow, oh := cw, ch
	if maxWidth > 0 && ow > maxWidth {
		oh = oh * maxWidth / ow
		ow = maxWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, ow, max(oh, 1)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, rect, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// bandTop returns the row (from the top of the image, in source pixels) where a band of ch rows starts.
func bandTop(src image.Image, h, ch int) int {
	b := src.Bounds()
	// Analyse a small grey copy: at most 96 columns.
	sw := min(b.Dx(), 96)
	sh := max(h*sw/b.Dx(), 2)
	grey := image.NewGray(image.Rect(0, 0, sw, sh))
	draw.ApproxBiLinear.Scale(grey, grey.Bounds(), src, b, draw.Src, nil)
	// Energy of each row: horizontal and vertical differences, without the outer 8% (borders, white margins).
	margin := sw / 12
	energy := make([]float64, sh)
	for y := 0; y < sh-1; y++ {
		var sum float64
		for x := margin; x < sw-margin-1; x++ {
			p := int(grey.GrayAt(x, y).Y)
			sum += math.Abs(float64(p-int(grey.GrayAt(x+1, y).Y))) + math.Abs(float64(p-int(grey.GrayAt(x, y+1).Y)))
		}
		energy[y] = sum
	}
	band := max(ch*sh/h, 1)
	if band >= sh {
		return 0
	}
	run := 0.0
	for y := 0; y < band; y++ {
		run += energy[y]
	}
	bestY, best := 0, -1.0
	for y := 0; y+band <= sh; y++ {
		if y > 0 {
			run += energy[y+band-1] - energy[y-1]
		}
		frac := float64(y) / float64(sh)
		weight := 1.0
		if frac < 0.2 { // title area
			weight = 0.55 + 0.45*frac/0.2
		}
		if float64(y+band)/float64(sh) > 0.93 { // publisher logos, barcodes
			weight *= 0.8
		}
		// A weak pull to the upper middle, where the artwork usually is, decides between equal bands.
		weight *= 1 - 0.15*math.Abs(frac+float64(band)/float64(sh)/2-0.45)
		if s := run * weight; s > best {
			bestY, best = y, s
		}
	}
	return min(bestY*h/sh, h-ch)
}
