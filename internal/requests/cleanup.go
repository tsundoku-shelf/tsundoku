package requests

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// cleanupDownload removes the folder of an imported download if the import left it empty (usenet
// downloads are moved out of it), and the empty folders above it up to the download root of the
// client. See removeEmptyDirs.
func (s *Service) cleanupDownload(ctx context.Context, r *Request) {
	if r.DownloadPath == "" {
		return
	}
	// Only what is confined to the download folder is ever removed, see confine.
	if hasDotDot(r.DownloadPath) || !filepath.IsAbs(r.DownloadPath) {
		return
	}
	rec := s.clientRecord(ctx, r)
	root, err := downloadRoot(rec)
	if err != nil {
		return
	}
	path, err := resolveLoose(filepath.Clean(r.DownloadPath))
	if err != nil || s.confine(ctx, path, root) != nil {
		slog.Warn("requests: not cleaning up a download path outside the download folder", "request", r.ID)
		return
	}
	var stop []string
	if root != "" {
		stop = append(stop, root)
		if cat := strings.Trim(rec.Category, `/\`); cat != "" && !strings.ContainsAny(cat, `/\`) {
			stop = append(stop, filepath.Join(root, cat))
		}
	}
	if n := removeEmptyDirs(path, stop); n > 0 {
		slog.Info("requests: removed empty download folders", "request", r.ID, "folders", n)
	}
}

// removeEmptyDirs removes path if it is a folder holding no files (empty subfolders go too), then the
// parents that have become empty, climbing only while the parent is strictly inside one of the stop
// folders (the download root and the category folder of the client, which are never removed). With
// no stop folder nothing above path is touched. If path no longer exists (a file that was moved)
// its parent is treated the same way. Files are never deleted: os.Remove refuses a folder that is
// not empty. It returns the number of folders removed.
func removeEmptyDirs(path string, stop []string) int {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || path == filepath.Dir(path) {
		return 0
	}
	for _, s := range stop {
		if path == filepath.Clean(s) {
			return 0
		}
	}
	removed := 0
	st, err := os.Lstat(path)
	switch {
	case err != nil && !os.IsNotExist(err):
		return 0
	case err == nil && !st.IsDir():
		return 0 // the file is still there
	case err == nil:
		n, gone := pruneEmpty(path)
		removed += n
		if !gone {
			return removed
		}
	}
	inside := func(p string) bool {
		for _, s := range stop {
			if p == filepath.Clean(s) {
				return false // never a stop folder, wherever it sits
			}
		}
		for _, s := range stop {
			s = filepath.Clean(s)
			if rel, err := filepath.Rel(s, p); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	for p := filepath.Dir(path); inside(p); p = filepath.Dir(p) {
		if os.Remove(p) != nil {
			break
		}
		removed++
	}
	return removed
}

// pruneEmpty removes dir and the empty folders below it if there is no file in the tree. It
// returns the number of folders removed and whether dir itself is gone.
func pruneEmpty(dir string) (int, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() { // symlinks are not followed: their type is not a directory
			n, _ := pruneEmpty(filepath.Join(dir, e.Name()))
			removed += n
		}
	}
	if os.Remove(dir) != nil {
		return removed, false
	}
	return removed + 1, true
}
