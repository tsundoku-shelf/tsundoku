package library

import (
	"os"
	"path/filepath"
	"strings"
)

// maxKeptWarnings is how many kept books a scan logs one by one before it only counts them.
const maxKeptWarnings = 20

// dirLister tells whether the file of a book the walk did not find is really gone. It only reads the names in
// the folders on the way to the file, without a stat of the entries: a stat can fail for a file that is there
// (ENOENT on Docker Desktop bind mounts), and removing a book takes its reading progress with it. Each folder
// is read once; a lister is used for one scan.
type dirLister struct {
	roots    []string
	excluded map[string]bool // paths the walk leaves out on purpose
	read     func(dir string) ([]string, error)
	dirs     map[string]dirListing
}

type dirListing struct {
	names map[string]bool
	err   error
}

func (s *Scanner) newDirLister(roots []string, excluded map[string]bool) *dirLister {
	read := s.readNames
	if read == nil {
		read = readDirNames
	}
	return &dirLister{roots: roots, excluded: excluded, read: read, dirs: map[string]dirListing{}}
}

// readDirNames returns the names in a folder. Unlike os.ReadDir it never looks at the entries themselves.
func readDirNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

func (l *dirLister) list(dir string) dirListing {
	if d, ok := l.dirs[dir]; ok {
		return d
	}
	names, err := l.read(dir)
	d := dirListing{names: make(map[string]bool, len(names)), err: err}
	for _, n := range names {
		d.names[n] = true
	}
	l.dirs[dir] = d
	return d
}

// stillThere reports whether the file at p has to be taken to be there: its name is listed, or that cannot be
// found out because a folder on the way cannot be read (then err says why). It is gone if a name on the way is
// not listed (compared exactly), if the scanner skips it, or if it is in no folder of the library.
func (l *dirLister) stillThere(p string) (bool, error) {
	if l.excluded[p] {
		return false, nil
	}
	// Every library folder that holds p counts, should folders overlap.
	for _, root := range l.roots {
		if _, rel, ok := underRoot([]string{root}, p); ok {
			if there, err := l.below(root, rel); there {
				return true, err
			}
		}
	}
	return false, nil
}

// below is stillThere for the slash-separated path rel in the library folder root.
func (l *dirLister) below(root, rel string) (bool, error) {
	parts := strings.Split(rel, "/")
	for _, name := range parts {
		if ignoredName(name) {
			return false, nil
		}
	}
	dir := root
	for _, name := range parts {
		d := l.list(dir)
		if d.err != nil {
			return true, d.err
		}
		if !d.names[name] {
			return false, nil
		}
		dir = filepath.Join(dir, name)
	}
	return true, nil
}
