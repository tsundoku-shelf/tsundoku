package media

import (
	"bytes"
	"fmt"
	"image"
	"math"

	"golang.org/x/image/draw"
)

// Focus is where the motif of a picture is: the centre of attention (X, Y) and the box around it (X0, Y0, W, H), all as
// fractions of the picture (0..1, from the top left). Aspect is width / height of the picture.
type Focus struct {
	X, Y         float64
	X0, Y0, W, H float64
	Aspect       float64
}

// focusCell is the size of a cell of the saliency map, in pixels of the downscaled copy.
const focusCell = 4

// FindFocus works out where the motif of a picture is, with a cheap heuristic (no models): the picture is scaled down to
// at most 128 columns and rated cell by cell. A cell counts for soft, mid-contrast detail (edges that are neither
// noise nor hard strokes), colour and skin tones (faces); it counts against flat areas, large near-white and
// near-black areas and text-like strokes (hard transitions between near-black and near-white). The window with the
// highest sum (a summed-area table) is the focus box and the rating-weighted centre of it the focal point. A picture
// without anything to find (flat, or all text) gets its centre.
func FindFocus(data []byte) (Focus, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Focus{}, fmt.Errorf("decode picture: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return Focus{}, fmt.Errorf("picture too small")
	}
	centre := Focus{X: 0.5, Y: 0.5, X0: 0, Y0: 0, W: 1, H: 1, Aspect: float64(w) / float64(h)}
	sw := min(w, 128)
	sh := max(h*sw/w, 1)
	if sh > 256 { // very tall: keep the work small
		sh = 256
	}
	cols, rows := sw/focusCell, sh/focusCell
	if cols < 4 || rows < 4 {
		return centre, nil
	}
	small := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, b, draw.Src, nil)

	luma := make([]int, sw*sh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			c := small.RGBAAt(x, y)
			luma[y*sw+x] = (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
		}
	}
	score := make([]float64, cols*rows)
	for cy := 0; cy < rows; cy++ {
		for cx := 0; cx < cols; cx++ {
			score[cy*cols+cx] = focusCellScore(small, luma, sw, sh, cx*focusCell, cy*focusCell)
		}
	}
	// Borders and margins of a picture rarely hold the motif.
	mx, my := max(cols/25, 1), max(rows/25, 1)
	for cy := 0; cy < rows; cy++ {
		for cx := 0; cx < cols; cx++ {
			if cx < mx || cx >= cols-mx || cy < my || cy >= rows-my {
				score[cy*cols+cx] = 0
			}
		}
	}

	// Summed-area table of the ratings.
	sat := make([]float64, (cols+1)*(rows+1))
	at := func(x, y int) int { return y*(cols+1) + x }
	for y := 0; y < rows; y++ {
		var run float64
		for x := 0; x < cols; x++ {
			run += score[y*cols+x]
			sat[at(x+1, y+1)] = sat[at(x+1, y)] + run
		}
	}
	sum := func(x0, y0, x1, y1 int) float64 {
		return sat[at(x1, y1)] - sat[at(x0, y1)] - sat[at(x1, y0)] + sat[at(x0, y0)]
	}

	ww, wh := max(int(math.Round(float64(cols)*0.34)), 2), max(int(math.Round(float64(rows)*0.55)), 2)
	bx, by, best := (cols-ww)/2, (rows-wh)/2, -1e18
	for y := 0; y+wh <= rows; y++ {
		for x := 0; x+ww <= cols; x++ {
			cxn := (float64(x) + float64(ww)/2) / float64(cols)
			cyn := (float64(y) + float64(wh)/2) / float64(rows)
			// A light pull to the middle settles equal windows.
			s := sum(x, y, x+ww, y+wh)/float64(ww*wh) - 0.02*(math.Abs(cxn-0.5)+math.Abs(cyn-0.5))
			if s > best {
				bx, by, best = x, y, s
			}
		}
	}
	if sum(bx, by, bx+ww, by+wh)/float64(ww*wh) < 0.03 { // nothing stands out
		return centre, nil
	}
	// The rating-weighted centre of the best window.
	var tw, tx, ty float64
	for y := by; y < by+wh; y++ {
		for x := bx; x < bx+ww; x++ {
			v := math.Max(score[y*cols+x], 0)
			tw += v
			tx += v * (float64(x) + 0.5)
			ty += v * (float64(y) + 0.5)
		}
	}
	fx, fy := (float64(bx)+float64(ww)/2)/float64(cols), (float64(by)+float64(wh)/2)/float64(rows)
	if tw > 0 {
		fx, fy = tx/tw/float64(cols), ty/tw/float64(rows)
	}
	return Focus{
		X: clamp01(fx), Y: clamp01(fy),
		X0: float64(bx) / float64(cols), Y0: float64(by) / float64(rows), W: float64(ww) / float64(cols), H: float64(wh) / float64(rows),
		Aspect: centre.Aspect,
	}, nil
}

func clamp01(v float64) float64 { return math.Min(1, math.Max(0, v)) }

// focusCellScore rates one cell (focusCell x focusCell pixels at x0, y0): detail and colour and skin count for it, flat
// areas, large near-white or near-black areas and text-like strokes against it.
func focusCellScore(img *image.RGBA, luma []int, sw, sh, x0, y0 int) float64 {
	var sat, mid, hard, skin float64
	lo, hi, sum := 255, 0, 0
	n := 0
	for y := y0; y < y0+focusCell && y < sh; y++ {
		for x := x0; x < x0+focusCell && x < sw; x++ {
			l := luma[y*sw+x]
			lo, hi, sum = min(lo, l), max(hi, l), sum+l
			c := img.RGBAAt(x, y)
			mxc, mnc := max(c.R, c.G, c.B), min(c.R, c.G, c.B)
			if mxc > 0 {
				sat += float64(mxc-mnc) / float64(mxc)
			}
			if isSkin(c.R, c.G, c.B) {
				skin++
			}
			for _, nb := range [2][2]int{{x + 1, y}, {x, y + 1}} {
				if nb[0] >= sw || nb[1] >= sh {
					continue
				}
				l2 := luma[nb[1]*sw+nb[0]]
				d := l - l2
				if d < 0 {
					d = -d
				}
				switch {
				case d > 110 && (min(l, l2) < 70 || max(l, l2) > 190):
					hard++
				case d > 8 && d <= 80:
					mid++
				}
			}
			n++
		}
	}
	if n == 0 {
		return 0
	}
	fn := float64(n)
	mean := sum / n
	if hi-lo < 12 { // flat: a sky, a wall, a bar
		if mean < 40 || mean > 225 {
			return -0.3
		}
		// Flat skin is a cheek; it counts a little, any other flat colour does not.
		return 0.35 * skin / fn
	}
	v := mid/(2*fn) + 0.5*sat/fn + 0.9*skin/fn - 1.6*hard/(2*fn)
	if mean < 30 || mean > 235 { // nearly black or white as a whole
		v -= 0.25
	}
	return v
}

// isSkin is a simple skin range in YCbCr (BT.601), with enough brightness and a red tint.
func isSkin(r, g, b uint8) bool {
	fr, fg, fb := float64(r), float64(g), float64(b)
	y := 0.299*fr + 0.587*fg + 0.114*fb
	cb := 128 - 0.168736*fr - 0.331264*fg + 0.5*fb
	cr := 128 + 0.5*fr - 0.418688*fg - 0.081312*fb
	return y > 60 && cb >= 77 && cb <= 127 && cr >= 137 && cr <= 173 && r > g && g >= b-10
}
