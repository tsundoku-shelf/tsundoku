package organise

import (
	"sort"
	"testing"
)

func TestNaturalLess(t *testing.T) {
	in := []string{"b/Vol 10.cbz", "B/vol 9.cbz", "a/x.cbz", "b/Vol 10a.cbz", "b/vol 2.cbz"}
	sort.SliceStable(in, func(i, j int) bool { return naturalLess(in[i], in[j]) })
	want := []string{"a/x.cbz", "b/vol 2.cbz", "B/vol 9.cbz", "b/Vol 10.cbz", "b/Vol 10a.cbz"}
	for i := range want {
		if in[i] != want[i] {
			t.Fatalf("got %v, want %v", in, want)
		}
	}
}
