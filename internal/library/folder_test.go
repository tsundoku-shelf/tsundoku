package library_test

import (
	"runtime"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

func TestCleanFolder(t *testing.T) {
	accepted := map[string]string{ // given -> cleaned
		"/":               "/",
		"/books":          "/books",
		"/books/":         "/books",
		"/books//./manga": "/books/manga",
		"/books/Vol...":   "/books/Vol...",
		"/books/..hidden": "/books/..hidden",
		"/books/a..b":     "/books/a..b",
	}
	rejected := []string{"", ".", "books", "./books", "..", "/..", "/books/..", "/books/../etc", "/books/manga/../../etc"}
	if runtime.GOOS == "windows" {
		accepted = map[string]string{
			`C:\`:                  `C:\`,
			`C:/books/`:            `C:\books`,
			`C:\books\Vol...`:      `C:\books\Vol...`,
			`\\nas\share`:          `\\nas\share`,
			`\\nas\share\`:         `\\nas\share\`,
			`\\nas\share\books\\x`: `\\nas\share\books\x`,
			`//nas/share/books`:    `\\nas\share\books`,
		}
		rejected = []string{"", "books", "C:", `C:books`, `\books`, `C:\books\..`, `C:\a\..\b`, `\\nas\share\..\x`}
	}
	for in, want := range accepted {
		if got, ok := library.CleanFolder(in); !ok || got != want {
			t.Errorf("CleanFolder(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range rejected {
		if got, ok := library.CleanFolder(in); ok || got != "" {
			t.Errorf("CleanFolder(%q) = %q, %v; want it rejected", in, got, ok)
		}
	}
}
