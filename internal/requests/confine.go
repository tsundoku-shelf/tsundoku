package requests

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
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

// protectedPaths lists what a download may never overlap: the data directory and the library roots.
func (s *Service) protectedPaths(ctx context.Context) ([]string, error) {
	var out []string
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		out = append(out, filepath.Clean(p))
	}
	add(s.DataDir)
	roots, err := s.Store.LibraryRoots(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range roots {
		add(r)
	}
	return out, nil
}

// confine checks a resolved, absolute source path against the download root of the client (""
// if it has no path mapping).
func (s *Service) confine(ctx context.Context, src, root string) error {
	if src == filepath.Dir(src) {
		return fail("%s is a filesystem root, not a download. %s", src, mappingHint)
	}
	if root != "" && !inside(root, src) {
		return fail("The download client reported %s, which is outside the download folder %s. %s", src, root, mappingHint)
	}
	prot, err := s.protectedPaths(ctx)
	if err != nil {
		return transient("reading the libraries failed: %v", err)
	}
	for _, p := range prot {
		if src == p || inside(p, src) || inside(src, p) {
			return fail("The download client reported %s, which holds or lies inside Tsundoku's own data or a library folder (%s) and is refused. %s", src, p, mappingHint)
		}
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
