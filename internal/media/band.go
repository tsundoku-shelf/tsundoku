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
//
// Edge energy would pick titles, logos and publisher bars, so the bands are rated by colour instead, on a small copy
// (at most 96 columns): colourfulness (saturation) and soft, mid-contrast detail count for a band; text counts
// against it (many hard near-black/near-white transitions) and so do flat dark or light bars. Only bands inside
// 25%..85% of the height are candidates (titles sit above, publisher and volume info below), and equal bands go
// to the one nearest the middle.
func bandTop(src image.Image, h, ch int) int {
	b := src.Bounds()
	sw := min(b.Dx(), 96)
	sh := max(h*sw/b.Dx(), 2)
	small := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, b, draw.Src, nil)
	margin := sw / 12 // borders and white margins
	cols := float64(max(sw-2*margin-1, 1))
	// Per row: good (colour and soft detail) and bad (text-like edges, flat bars), each 0..1.
	score := make([]float64, sh)
	luma := func(x, y int) int {
		c := small.RGBAAt(x, y)
		return (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
	}
	for y := 0; y < sh; y++ {
		var sat, mid, hard float64
		lo, hi, sum := 255, 0, 0
		for x := margin; x < sw-margin-1; x++ {
			c := small.RGBAAt(x, y)
			mx, mn := max(c.R, c.G, c.B), min(c.R, c.G, c.B)
			if mx > 0 {
				sat += float64(mx-mn) / float64(mx)
			}
			l, l2 := luma(x, y), luma(x+1, y)
			lo, hi, sum = min(lo, l), max(hi, l), sum+l
			d := l - l2
			if d < 0 {
				d = -d
			}
			switch {
			case d > 110 && (min(l, l2) < 70 || max(l, l2) > 190):
				hard++
			case d > 10 && d <= 70:
				mid++
			}
		}
		v := sat/cols + mid/cols - 2.5*hard/cols
		if hi-lo < 14 && (sum/int(cols) < 45 || sum/int(cols) > 215) { // a flat dark or light bar
			v -= 0.8
		}
		score[y] = v
	}
	band := max(ch*sh/h, 1)
	if band >= sh {
		return 0
	}
	lo, hi := int(0.25*float64(sh)), int(0.85*float64(sh))-band // allowed tops
	if hi < lo {
		lo, hi = 0, sh-band
	}
	run := 0.0
	for y := lo; y < lo+band; y++ {
		run += score[y]
	}
	bestY, best := lo, -1e18
	for y := lo; y <= hi; y++ {
		if y > lo {
			run += score[y+band-1] - score[y-1]
		}
		centre := (float64(y) + float64(band)/2) / float64(sh)
		if s := run/float64(band) - 0.1*math.Abs(centre-0.5); s > best {
			bestY, best = y, s
		}
	}
	return min(bestY*h/sh, h-ch)
}
