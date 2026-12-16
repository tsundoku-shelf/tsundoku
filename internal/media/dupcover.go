package media

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"image"
	"math"
	"math/bits"
	"path"
	"regexp"
	"strings"
)

// Duplicate covers: a file that holds its cover twice, e.g. because a tool prepended a new cover
// page, an earlier write-back added its own cover or the same picture is in the book as a second
// page. The detectors here are pure functions of what they are given; the callers read the file.

// Levels of confidence of a finding.
const (
	// DupSame: the pictures are the same (identical bytes, or a re-encoded or resized copy).
	DupSame = "same"
	// DupDifferent: structurally a second cover (leading picture pages, a cover-like name), but the
	// pictures differ. A person has to choose which one stays.
	DupDifferent = "different"
)

// What cleaning up a finding does.
const (
	// DupRemove removes all candidates but the kept one.
	DupRemove = "remove"
	// DupRepoint (EPUB): the cover page shows an old picture; it is pointed at the current cover and
	// nothing is removed from the reading order.
	DupRepoint = "repoint"
)

const (
	dupPages         = 3        // how many leading pages are looked at
	dupMaxBytes      = 32 << 20 // largest image read for a comparison
	dupMaxDistance   = 4        // dHash: largest Hamming distance of equal pictures
	dupAspectSame    = 0.05     // aspect ratios of equal pictures differ by at most this much
	dupAspectLoose   = 0.15     // ... of two cover candidates that differ
	dupChromaDiffMax = 0.12     // a colour picture is not a copy of its black and white print
	dupPageText      = 40       // an EPUB picture page has at most this many characters of text
)

// DupPage is one candidate of a finding.
type DupPage struct {
	// Page is the 1-based position in reading order.
	Page int `json:"page"`
	// Name is the entry that holds the picture (the page image of a CBZ, the image file of an EPUB).
	Name string `json:"name"`
	// Doc is the EPUB spine document that shows it.
	Doc string `json:"doc,omitempty"`
}

// DupCover is a finding. Keep is the index into Pages of the picture that stays by default: the one the
// file itself calls its cover (ComicInfo FrontCover, the manifest cover), else the first.
type DupCover struct {
	Level  string    `json:"level"`
	Action string    `json:"action"`
	Pages  []DupPage `json:"pages"`
	Keep   int       `json:"keep"`
}

// Same reports whether two findings are equal.
func (d *DupCover) Same(o *DupCover) bool {
	if d == nil || o == nil {
		return d == o
	}
	a, _ := json.Marshal(d)
	b, _ := json.Marshal(o)
	return bytes.Equal(a, b)
}

// ErrDupChanged: the file no longer shows the finding the caller asked to clean up.
var ErrDupChanged = errors.New("the file changed since it was checked")

// ---- picture comparison ----

type picHash struct {
	bits   uint64
	w, h   int
	chroma float64    // mean colourfulness, 0 (grey) to 1
	mean   [3]float64 // mean red, green and blue, 0 to 1
}

// hashImage computes a 64-bit difference hash (9x8 grey grid, each cell compared with its right
// neighbour) and the mean chroma of the grid.
func hashImage(data []byte) (picHash, bool) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return picHash{}, false
	}
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	if W < 9 || H < 8 {
		return picHash{}, false
	}
	var grey [8][9]float64
	var chroma float64
	var mean [3]float64
	for gy := 0; gy < 8; gy++ {
		y0, y1 := b.Min.Y+gy*H/8, b.Min.Y+(gy+1)*H/8
		for gx := 0; gx < 9; gx++ {
			x0, x1 := b.Min.X+gx*W/9, b.Min.X+(gx+1)*W/9
			sx, sy := max(1, (x1-x0)/16), max(1, (y1-y0)/16)
			var sum, ch float64
			var sr, sg, sb float64
			n := 0
			for y := y0; y < y1; y += sy {
				for x := x0; x < x1; x += sx {
					r, g, bl, _ := img.At(x, y).RGBA()
					fr, fg, fb := float64(r)/65535, float64(g)/65535, float64(bl)/65535
					sr, sg, sb = sr+fr, sg+fg, sb+fb
					sum += 0.299*fr + 0.587*fg + 0.114*fb
					ch += max(fr, fg, fb) - min(fr, fg, fb)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			grey[gy][gx] = sum / float64(n)
			mean[0] += sr / float64(n)
			mean[1] += sg / float64(n)
			mean[2] += sb / float64(n)
			chroma += ch / float64(n)
		}
	}
	var h uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			h <<= 1
			if grey[y][x] < grey[y][x+1] {
				h |= 1
			}
		}
	}
	return picHash{bits: h, w: W, h: H, chroma: chroma / 72, mean: [3]float64{mean[0] / 72, mean[1] / 72, mean[2] / 72}}, true
}

// Title page heuristic: a plain typographic page (light background, a little black text, at most a
// small emblem) is not a cover, however much a name or place suggests it.
const (
	titleGrid      = 96   // the picture is sampled on a titleGrid x titleGrid grid
	titleLight     = 0.85 // luminance above this is background
	titleInk       = 0.35 // luminance below this is ink
	titleColourful = 0.20 // max-min channel spread above this is a colour pixel
	titleMinLight  = 0.75 // a title page is at least this share light ...
	titleMaxInk    = 0.15 // ... at most this share ink (large dark areas are a picture) ...
	titleMaxColour = 0.06 // ... and at most this share colour (an emblem, not an illustration)
)

// looksLikeTitlePage reports whether a picture is a plain title page: mostly light background, sparse
// ink and (almost) no colour. Black and white covers with large grey or dark areas, and covers with a
// sizeable colour illustration, are not. When in doubt (undecodable, tiny) it says false.
func looksLikeTitlePage(data []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	if W < 16 || H < 16 {
		return false
	}
	var light, ink, colour, n int
	for gy := 0; gy < titleGrid; gy++ {
		y := b.Min.Y + (2*gy+1)*H/(2*titleGrid)
		for gx := 0; gx < titleGrid; gx++ {
			x := b.Min.X + (2*gx+1)*W/(2*titleGrid)
			r, g, bl, _ := img.At(x, y).RGBA()
			fr, fg, fb := float64(r)/65535, float64(g)/65535, float64(bl)/65535
			lum := 0.299*fr + 0.587*fg + 0.114*fb
			switch {
			case lum > titleLight:
				light++
			case lum < titleInk:
				ink++
			}
			if max(fr, fg, fb)-min(fr, fg, fb) > titleColourful {
				colour++
			}
			n++
		}
	}
	f := float64(n)
	return float64(light)/f >= titleMinLight && float64(ink)/f <= titleMaxInk && float64(colour)/f <= titleMaxColour
}

func aspectClose(w1, h1, w2, h2 int, tol float64) bool {
	if h1 == 0 || h2 == 0 {
		return false
	}
	a, b := float64(w1)/float64(h1), float64(w2)/float64(h2)
	return math.Abs(a-b)/math.Max(a, b) <= tol
}

// imageSize reads the dimensions without decoding the picture.
func imageSize(data []byte) (w, h int, ok bool) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, false
	}
	return c.Width, c.Height, true
}

// SameImage reports whether two encoded pictures show the same picture: identical bytes, or the same
// aspect ratio (within 5 %), a dHash at Hamming distance 4 or less and similar colourfulness (so a
// black and white print of a cover is not its copy). When in doubt it says false.
func SameImage(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if bytes.Equal(a, b) {
		return true
	}
	w1, h1, ok1 := imageSize(a)
	w2, h2, ok2 := imageSize(b)
	if !ok1 || !ok2 || !aspectClose(w1, h1, w2, h2, dupAspectSame) {
		return false
	}
	ha, ok1 := hashImage(a)
	hb, ok2 := hashImage(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range ha.mean {
		if math.Abs(ha.mean[i]-hb.mean[i]) > dupChromaDiffMax {
			return false // flat pictures of different colours have the same hash
		}
	}
	return bits.OnesCount64(ha.bits^hb.bits) <= dupMaxDistance && math.Abs(ha.chroma-hb.chroma) <= dupChromaDiffMax
}

// ---- names ----

var coverNameRe = regexp.MustCompile(`(^|[^a-z])(cover|frontcover|front|tsundoku-cover)([^a-z]|$)`)

// coverNamed reports whether a file name says "cover".
func coverNamed(name string) bool {
	stem := strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	return coverNameRe.MatchString(stem)
}

var digitRunRe = regexp.MustCompile(`[0-9]+`)

func namePattern(name string) string {
	stem := strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	return digitRunRe.ReplaceAllString(stem, "#")
}

// ---- CBZ, CBR, CB7 ----

// DetectComicDup looks for a duplicate cover among the first three pages. names are all page names in
// reading order; data holds the contents of the first three (nil where unreadable). frontCover is the
// index of the page ComicInfo calls the front cover, or -1.
//
//   - same: a later page among the first three shows the picture of page 1.
//   - different: pages 1 and 2 are both images and one of them looks like a cover by its name or place
//     (called cover or front, in another folder than the other pages, or "000" where the other pages
//     are numbered differently), while the other is a normal page. Pictures must have a similar shape,
//     and neither may be a plain title page (see looksLikeTitlePage).
func DetectComicDup(names []string, data [][]byte, frontCover int) *DupCover {
	if len(names) < 2 || len(data) < 2 || len(data[0]) == 0 {
		return nil
	}
	n := min(len(names), len(data), dupPages)
	var pages []DupPage
	for i := 1; i < n; i++ {
		if SameImage(data[0], data[i]) {
			if pages == nil {
				pages = []DupPage{{Page: 1, Name: names[0]}}
			}
			pages = append(pages, DupPage{Page: i + 1, Name: names[i]})
		}
	}
	d := &DupCover{Level: DupSame, Action: DupRemove, Pages: pages}
	if pages == nil {
		d = nil
		if len(data[1]) == 0 || !comicCoverPair(names, data) {
			return nil
		}
		d = &DupCover{Level: DupDifferent, Action: DupRemove,
			Pages: []DupPage{{Page: 1, Name: names[0]}, {Page: 2, Name: names[1]}}}
	}
	for i, p := range d.Pages {
		if frontCover >= 0 && frontCover < len(names) && names[frontCover] == p.Name {
			d.Keep = i
		}
	}
	return d
}

func comicCoverPair(names []string, data [][]byte) bool {
	w1, h1, ok1 := imageSize(data[0])
	w2, h2, ok2 := imageSize(data[1])
	if !ok1 || !ok2 || !aspectClose(w1, h1, w2, h2, dupAspectLoose) {
		return false
	}
	if looksLikeTitlePage(data[0]) || looksLikeTitlePage(data[1]) {
		return false
	}
	rest := names[2:]
	coverish := func(i int) bool {
		if coverNamed(names[i]) {
			return true
		}
		if len(rest) == 0 {
			return false
		}
		if path.Dir(names[i]) != path.Dir(rest[0]) {
			return true
		}
		stem := strings.ToLower(path.Base(names[i]))
		return strings.HasPrefix(stem, "000") && namePattern(names[i]) != namePattern(rest[0])
	}
	return coverish(0) != coverish(1)
}

// DetectDuplicateCover opens the file and looks for a duplicate cover. CBZ, CBR and CB7 and EPUB are
// understood; any other format has none. It returns nil if there is nothing to report.
func DetectDuplicateCover(p string, f Format) (*DupCover, error) {
	switch f {
	case CBZ, CBR, CB7:
		return detectComicFile(p, f)
	case EPUB:
		return detectEPUBFile(p)
	}
	return nil, nil
}

func detectComicFile(p string, f Format) (*DupCover, error) {
	a, err := OpenArchive(p, f)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	return detectComicArchive(a)
}

func detectComicArchive(a Archive) (*DupCover, error) {
	names := PageNames(a)
	if len(names) < 2 {
		return nil, nil
	}
	first := names[:min(len(names), dupPages)]
	files, err := a.ReadFiles(first, dupMaxBytes)
	if err != nil {
		return nil, err
	}
	data := make([][]byte, len(first))
	for i, n := range first {
		data[i] = files[n]
	}
	front := -1
	if ci := readComicInfoOf(a); ci != nil {
		for _, pg := range ci.Pages {
			if pg.Type == "FrontCover" && pg.Image >= 0 && pg.Image < len(names) {
				front = pg.Image
				break
			}
		}
	}
	return DetectComicDup(names, data, front), nil
}

func readComicInfoOf(a Archive) *ComicInfo {
	for _, n := range a.Names() {
		if strings.EqualFold(path.Base(n), "ComicInfo.xml") {
			files, err := a.ReadFiles([]string{n}, 4<<20)
			if err != nil {
				return nil
			}
			var ci ComicInfo
			if xml.Unmarshal(files[n], &ci) == nil {
				return &ci
			}
			return nil
		}
	}
	return nil
}

// ReadDupImage returns the contents of one entry of a comic archive or EPUB (a candidate's picture).
func ReadDupImage(p string, f Format, name string) ([]byte, error) {
	var a Archive
	var err error
	if f == EPUB {
		a, err = openZip(p)
	} else {
		a, err = OpenArchive(p, f)
	}
	if err != nil {
		return nil, err
	}
	defer a.Close()
	files, err := a.ReadFiles([]string{name}, dupMaxBytes)
	if err != nil {
		return nil, err
	}
	if files[name] == nil {
		return nil, errors.New("entry not found")
	}
	return files[name], nil
}
