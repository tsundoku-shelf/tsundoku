package library

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestPathsOverlap(t *testing.T) {
	type pair struct {
		a, b string
		want bool
	}
	cases := []pair{
		{"/", "/", true},
		{"/", "/books", true},
		{"/books", "/books/", true},
		{"/books", "/books/manga", true},
		{"/books", "/books2", false},
		{"/books/a", "/books/b", false},
	}
	if runtime.GOOS == "windows" {
		cases = []pair{
			{`C:\`, `C:\`, true},
			{`C:\`, `C:\books`, true},
			{`C:\`, `D:\books`, false},
			{`C:\books`, `C:\books2`, false},
			{`\\nas\share\`, `\\nas\share\books`, true},
			{`\\nas\share`, `\\nas\share\books`, true},
			{`\\nas\share\`, `\\nas\other`, false},
		}
	}
	for _, c := range cases {
		for _, p := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			if got := pathsOverlap(p[0], p[1]); got != c.want {
				t.Errorf("pathsOverlap(%q, %q) = %v", p[0], p[1], got)
			}
		}
	}
}

func TestSeriesScanOfARootFolderCoversItsSubfolders(t *testing.T) {
	root := string(filepath.Separator)
	if !inStarts([]scanStart{{root: root, dir: root, recursive: true}}, filepath.Join(root, "series")) {
		t.Error("a folder below a recursively walked root is not in scope")
	}
}
