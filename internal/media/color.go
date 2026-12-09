package media

import (
	"bytes"
	"fmt"
	"image"
	"math"
)

// DominantColor returns the colour that best stands for a cover as "#rrggbb": a vibrant one, not just the most
// common. The image is sampled on a coarse grid (about 48 x 72 points), the samples are grouped into 16 steps per
// channel, and the group with the best mix of share and saturation wins. Near-white (paper) and near-black (ink,
// borders) groups only count when nothing else is there. Returns "" if the image cannot be decoded.
func DominantColor(cover []byte) string {
	img, _, err := image.Decode(bytes.NewReader(cover))
	if err != nil {
		return ""
	}
	return dominantOf(img)
}

type colorBucket struct {
	n          int
	r, g, b    int
	sat, value float64 // of the average, filled in at the end
}

func dominantOf(img image.Image) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return ""
	}
	sx, sy := max(1, w/48), max(1, h/72)
	var buckets [4096]colorBucket
	total := 0
	for y := b.Min.Y + sy/2; y < b.Max.Y; y += sy {
		for x := b.Min.X + sx/2; x < b.Max.X; x += sx {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			r8, g8, b8 := int(r>>8), int(g>>8), int(bl>>8)
			k := (r8>>4)<<8 | (g8>>4)<<4 | b8>>4
			bk := &buckets[k]
			bk.n++
			bk.r += r8
			bk.g += g8
			bk.b += b8
			total++
		}
	}
	if total == 0 {
		return ""
	}
	best, bestScore := -1, -1.0
	fallback, fallbackN := -1, 0
	for k := range buckets {
		bk := &buckets[k]
		if bk.n == 0 {
			continue
		}
		r, g, bl := float64(bk.r)/float64(bk.n), float64(bk.g)/float64(bk.n), float64(bk.b)/float64(bk.n)
		hi, lo := math.Max(r, math.Max(g, bl)), math.Min(r, math.Min(g, bl))
		bk.value = hi / 255
		if hi > 0 {
			bk.sat = (hi - lo) / hi
		}
		if bk.n > fallbackN {
			fallback, fallbackN = k, bk.n
		}
		white := bk.value > 0.9 && bk.sat < 0.2
		black := bk.value < 0.16
		grey := bk.sat < 0.12
		if white || black || grey {
			continue
		}
		share := float64(bk.n) / float64(total)
		// A group of 1% or less is noise (anti-aliasing, a logo); saturation counts more than share.
		if share < 0.01 {
			continue
		}
		score := math.Sqrt(share) * bk.sat * bk.sat * (0.5 + bk.value/2)
		if score > bestScore {
			best, bestScore = k, score
		}
	}
	if best < 0 {
		best = fallback // grey, black or white cover: take what is there most
	}
	if best < 0 {
		return ""
	}
	bk := &buckets[best]
	return fmt.Sprintf("#%02x%02x%02x", bk.r/bk.n, bk.g/bk.n, bk.b/bk.n)
}
