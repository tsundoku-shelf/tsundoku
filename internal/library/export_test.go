package library

import "io/fs"

// FakeFS replaces the file system calls of a scanner, to make them fail like a flaky mount does (chmod does
// not stop a test that runs as root). nil restores the real call.
func (s *Scanner) FakeFS(walkDir func(string, fs.WalkDirFunc) error, entryInfo func(fs.DirEntry) (fs.FileInfo, error), readNames func(string) ([]string, error)) {
	s.walkDir, s.entryInfo, s.readNames = walkDir, entryInfo, readNames
}
