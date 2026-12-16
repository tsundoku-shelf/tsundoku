package requests

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// The path a download client reports is not trusted: a compromised client could name any folder of
// this machine, and an import reads the files there and, for usenet, deletes them. So a source is
// resolved (symlinks included) and only accepted
//   - inside the local side of the client's path mapping, if there is one;
//   - else anywhere except the filesystem root, the data directory, a library root, and folders that
//     contain or sit inside one of those.

// inside tells whether p is strictly below dir (both clean and absolute).
func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveLoose resolves the symlinks of p; if p itself is gone (a moved file) those of its folder.
func resolveLoose(p string) (string, error) {
	r, err := filepath.EvalSymlinks(p)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	d, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return "", err
	}
	return filepath.Join(d, filepath.Base(p)), nil
}

// downloadRoot returns the resolved local download folder of a client ("" without path mapping).
func downloadRoot(rec *ClientRecord) (string, error) {
	if rec == nil {
		return "", nil
	}
	local := strings.TrimSpace(rec.Mapping.Local)
	if local == "" || strings.TrimSpace(rec.Mapping.Remote) == "" {
		return "", nil
	}
	if hasDotDot(local) || !filepath.IsAbs(local) {
		return "", fail("the local folder %q of the path mapping is not valid. %s", local, mappingHint)
	}
	root, err := filepath.EvalSymlinks(filepath.Clean(local))
	if err != nil {
		return "", fail("the download folder %s (local side of the path mapping) is not available: %v. %s", local, err, mappingHint)
	}
	return root, nil
}

// ownedEntries are the top-level names Tsundoku itself keeps in its data directory (the database
// with its -wal and -shm files, the key file, covers, caches, trash, converted originals, ...). A
// download is never taken from one of them. Other folders of the data directory, such as a
// "downloads" folder in a Docker setup, are fine.
var ownedEntries = []string{"tsundoku.db", "secret.key", "covers", "originals", "cache", "avatars", "trash",
	"dictionaries", "kepub", "banners", "authors"}

func isOwnedName(n string) bool {
	if strings.HasPrefix(n, "tsundoku.db") {
		return true
	}
	return slices.Contains(ownedEntries, n)
}

// resolvedPath makes p absolute and resolves its symlinks as far as possible.
func resolvedPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Clean(p)
}

// confine checks a resolved, absolute path (a source, or the download root itself with isRoot)
// against the download root of the client ("" if it has no path mapping).
//
// With a path mapping the source must be strictly inside the root, and the root must neither equal
// nor contain the data directory or a library root; the source may then lie in a subfolder of the
// data directory (/data/downloads). Without a mapping the source is refused if it equals or contains
// the data directory or a library root, lies inside a library root, or is something Tsundoku keeps
// in its data directory.
func (s *Service) confine(ctx context.Context, src, root string) error {
	if src == filepath.Dir(src) {
		return fail("%s is a filesystem root, not a download. %s", src, mappingHint)
	}
	var data string
	if strings.TrimSpace(s.DataDir) != "" {
		data = resolvedPath(s.DataDir)
	}
	roots, err := s.Store.LibraryRoots(ctx)
	if err != nil {
		return transient("reading the libraries failed: %v", err)
	}
	var libs []string
	for _, r := range roots {
		if strings.TrimSpace(r) != "" {
			libs = append(libs, resolvedPath(r))
		}
	}
	refuse := func(what, p string) error {
		return fail("The download path %s is refused: it %s %s. %s", src, what, p, mappingHint)
	}
	overlapProtected := func(p string) (string, bool) {
		for _, q := range append(slices.Clone(libs), data) {
			if q != "" && (p == q || inside(p, q)) {
				return q, true
			}
		}
		return "", false
	}
	owned := func(p string) bool {
		if data == "" || !inside(data, p) {
			return false
		}
		rel, _ := filepath.Rel(data, p)
		return isOwnedName(strings.Split(rel, string(filepath.Separator))[0])
	}
	if root != "" {
		if !inside(root, src) {
			return fail("The download client reported %s, which is outside the download folder %s. %s", src, root, mappingHint)
		}
		if q, bad := overlapProtected(root); bad {
			return fail("The download folder %s (local side of the path mapping) equals or contains %s, a data or library folder of Tsundoku. Map a subfolder instead (for example %s). %s", root, q, filepath.Join(root, "downloads"), mappingHint)
		}
		if owned(root) {
			return fail("The download folder %s (local side of the path mapping) is inside Tsundoku's own data. %s", root, mappingHint)
		}
	}
	if q, bad := overlapProtected(src); bad {
		return refuse("equals or contains", q)
	}
	if root == "" {
		for _, l := range libs {
			if inside(l, src) {
				return refuse("lies inside the library folder", l)
			}
		}
	}
	if owned(src) {
		return refuse("lies inside Tsundoku's own data in", data)
	}
	return nil
}

// clientRecord returns the client of a request, nil if it has none (any more).
func (s *Service) clientRecord(ctx context.Context, r *Request) *ClientRecord {
	if r.ClientID == nil {
		return nil
	}
	rec, err := s.Store.Client(ctx, *r.ClientID)
	if err != nil {
		return nil
	}
	return rec
}
