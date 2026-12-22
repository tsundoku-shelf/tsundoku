package convert

import (
	"math"
	"testing"
)

func TestShiftLocators(t *testing.T) {
	comic := removal{comic: true, removed: []int{2}, total: 5}
	two := removal{comic: true, removed: []int{1, 3}, total: 5}
	epub := removal{removed: []int{2}, total: 4}
	last := removal{removed: []int{4}, total: 4}
	for _, c := range []struct {
		r        removal
		in, want string
		back     string // unshift of want
	}{
		{comic, "1", "1", "1"},
		{comic, "2", "2", "3"}, // the removed page: the one after it
		{comic, "5", "4", "5"},
		{two, "1", "1", "2"},
		{two, "5", "3", "5"},
		{comic, "fraction:0.5", "fraction:0.5", "fraction:0.5"},
		{comic, "", "", ""},
		{epub, "epubcfi(/6/2!/4/2)", "epubcfi(/6/2!/4/2)", "epubcfi(/6/2!/4/2)"},
		{epub, "epubcfi(/6/14[c7]!/4/2/1:3)", "epubcfi(/6/12[c7]!/4/2/1:3)", "epubcfi(/6/14[c7]!/4/2/1:3)"},
		{epub, "epubcfi(/6/6!/4,/2/1:0,/4/1:5)", "epubcfi(/6/4!/4,/2/1:0,/4/1:5)", "epubcfi(/6/6!/4,/2/1:0,/4/1:5)"},
		{epub, "epubcfi(/6/4[c2]!/4/2)", "epubcfi(/6/4!/4)", "epubcfi(/6/6!/4)"},
		{last, "epubcfi(/6/8!/4/2)", "epubcfi(/6/6!/4)", "epubcfi(/6/6!/4)"},
		{epub, "epubcfi(/6/x!/4)", "epubcfi(/6/x!/4)", "epubcfi(/6/x!/4)"},
		{epub, "12", "12", "12"},
		{epub, "kobo.1.2", "kobo.1.2", "kobo.1.2"},
	} {
		got := c.r.shift(c.in)
		if got != c.want {
			t.Errorf("shift %v %q: %q, want %q", c.r.removed, c.in, got, c.want)
		}
		if back := c.r.unshift(got); back != c.back {
			t.Errorf("unshift %v %q: %q, want %q", c.r.removed, got, back, c.back)
		}
	}
}

func TestShiftPercent(t *testing.T) {
	r := removal{comic: true, removed: []int{2}, total: 5}
	for _, c := range []struct {
		p    float64
		loc  string
		want float64
	}{
		{0.2, "1", 0.25}, {0.8, "4", 0.75}, {1, "5", 1}, {0, "1", 0}, {0.5, "fraction:0.5", 0.5},
	} {
		got := r.shiftPercent(c.p, c.loc)
		if math.Abs(got-c.want) > 1e-9 {
			t.Errorf("shift %v at %s: %v, want %v", c.p, c.loc, got, c.want)
		}
	}
	// And back, for a position after the removed page.
	if got := r.unshiftPercent(0.75, "3"); math.Abs(got-0.8) > 1e-9 {
		t.Errorf("unshift: %v", got)
	}
	if got := (removal{comic: true, removed: []int{2}}).shiftPercent(0.4, "2"); got != 0.4 {
		t.Errorf("unknown page count: %v", got)
	}
	if got := (removal{removed: []int{2}, total: 5}).shiftPercent(0.4, "3"); got != 0.4 {
		t.Errorf("EPUB: %v", got)
	}
}
