package convert

import (
	"regexp"
	"strconv"
	"strings"
)

// Reading positions after pages were removed from a file. A comic locator is the page number; an EPUB
// locator is a CFI, whose second step 2k names the k-th element of the spine. Other locators (Kobo,
// "fraction:") are left as they are.

// removal is what one cleanup took out of a file: removed are the 1-based positions, ascending (see
// media.Prepared), total the number of pages or spine elements before (0: unknown).
type removal struct {
	comic   bool
	removed []int
	total   int
}

// before counts the removed positions below n.
func (r removal) before(n int) int {
	k := 0
	for _, x := range r.removed {
		if x < n {
			k++
		}
	}
	return k
}

// restored is the position that position n of the cleaned file had before.
func (r removal) restored(n int) int {
	for _, x := range r.removed {
		if n >= x {
			n++
		}
	}
	return n
}

// spineStep matches the start of a CFI: "epubcfi(", the first step, the spine step with its optional id
// assertion, and what follows.
var spineStep = regexp.MustCompile(`^(epubcfi\(/\d+(?:\[(?:\^.|[^\]^])*\])?/)(\d+)((?:\[(?:\^.|[^\]^])*\])?)([!)].*)$`)

// parseCFI splits a CFI around its spine step; k is the position of the spine element.
func parseCFI(loc string) (head string, k int, assertion, tail string, ok bool) {
	m := spineStep.FindStringSubmatch(loc)
	if m == nil {
		return
	}
	s, err := strconv.Atoi(m[2])
	if err != nil || s < 2 || s%2 != 0 {
		return
	}
	return m[1], s / 2, m[3], m[4], true
}

func pageNumber(loc string) (int, bool) {
	n, err := strconv.Atoi(loc)
	return n, err == nil && n >= 1 && !strings.HasPrefix(loc, "+")
}

// shift moves a position of the old file into the cleaned one.
func (r removal) shift(loc string) string {
	if r.comic {
		n, ok := pageNumber(loc)
		if !ok {
			return loc
		}
		return strconv.Itoa(max(n-r.before(n), 1))
	}
	head, k, assertion, tail, ok := parseCFI(loc)
	if !ok {
		return loc
	}
	to := k - r.before(k)
	for _, x := range r.removed {
		if x == k {
			// Its document is gone: the start of the one now at that place, or of the last one.
			if left := r.total - len(r.removed); left > 0 {
				to = min(to, left)
			}
			return head + strconv.Itoa(2*max(to, 1)) + "!/4)"
		}
	}
	return head + strconv.Itoa(2*to) + assertion + tail
}

// unshift moves a position of the cleaned file back into the original.
func (r removal) unshift(loc string) string {
	if r.comic {
		n, ok := pageNumber(loc)
		if !ok {
			return loc
		}
		return strconv.Itoa(r.restored(n))
	}
	head, k, assertion, tail, ok := parseCFI(loc)
	if !ok {
		return loc
	}
	return head + strconv.Itoa(2*r.restored(k)) + assertion + tail
}

// shiftPercent is the fraction of pages p at the old comic position loc in the cleaned file. It is left
// as it is for EPUBs, other locators and an unknown page count.
func (r removal) shiftPercent(p float64, loc string) float64 {
	n, ok := pageNumber(loc)
	left := r.total - len(r.removed)
	if !r.comic || !ok || left <= 0 {
		return p
	}
	return clamp01((p*float64(r.total) - float64(r.before(n+1))) / float64(left))
}

// unshiftPercent is the inverse; loc is the position in the cleaned file.
func (r removal) unshiftPercent(p float64, loc string) float64 {
	n, ok := pageNumber(loc)
	left := r.total - len(r.removed)
	if !r.comic || !ok || left <= 0 {
		return p
	}
	return clamp01((p*float64(left) + float64(r.before(r.restored(n)+1))) / float64(r.total))
}

func clamp01(p float64) float64 { return min(max(p, 0), 1) }
