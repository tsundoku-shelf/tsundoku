package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// maxDirEntries caps the answer of listDirs so a huge folder cannot blow up the response.
const maxDirEntries = 2000

type dirLibrary struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type dirEntryJSON struct {
	Name          string      `json:"name"`
	Path          string      `json:"path"`
	Library       *dirLibrary `json:"library"`        // the folder is exactly a folder of this library
	InsideLibrary *dirLibrary `json:"inside_library"` // the folder lies strictly below a library folder (locked)
	// ContainsLibrary is set when a library folder lies strictly below this folder (still browsable, not choosable).
	ContainsLibrary *dirLibrary `json:"contains_library"`
}

// strictlyInside reports whether child lies strictly below parent.
func strictlyInside(child, parent string) bool {
	child, parent = filepath.Clean(child), filepath.Clean(parent)
	if child == parent {
		return false
	}
	if !strings.HasSuffix(parent, string(filepath.Separator)) {
		parent += string(filepath.Separator)
	}
	return strings.HasPrefix(child, parent)
}

// hasParentElement reports whether a path has a ".." element. Admins pick any absolute folder of the
// host, but a path is given in its final form, never as a walk through parent folders.
func hasParentElement(p string) bool {
	for _, e := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator }) {
		if e == ".." {
			return true
		}
	}
	return false
}

// listDirs lists the subfolders of a folder on the server, for the folder picker of the admin page.
func (a *libraryAPI) listDirs(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	if !filepath.IsAbs(p) || hasParentElement(p) {
		writeError(w, http.StatusBadRequest, "path must be absolute")
		return
	}
	p = filepath.Clean(p)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		writeError(w, http.StatusNotFound, "not a folder")
		return
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		writeError(w, http.StatusNotFound, "not a folder")
		return
	}

	type libPath struct {
		path string
		lib  dirLibrary
	}
	var known []libPath
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT l.id, l.name, p.path FROM library_paths p JOIN libraries l ON l.id = p.library_id
		UNION
		SELECT id, name, root_path FROM libraries`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var lp libPath
		if err := rows.Scan(&lp.lib.ID, &lp.lib.Name, &lp.path); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		known = append(known, lp)
	}
	rows.Close()

	var dirs []dirEntryJSON
	for _, e := range entries {
		name := e.Name()
		if library.IgnoredName(name) {
			continue
		}
		full := filepath.Join(p, name)
		if !e.IsDir() { // follow symlinks to folders
			if st, err := os.Stat(full); err != nil || !st.IsDir() {
				continue
			}
		}
		d := dirEntryJSON{Name: name, Path: full}
		for _, k := range known {
			lib := k.lib
			switch {
			case filepath.Clean(k.path) == full:
				d.Library = &lib
			case d.InsideLibrary == nil && strictlyInside(full, k.path):
				d.InsideLibrary = &lib
			case d.ContainsLibrary == nil && strictlyInside(k.path, full):
				d.ContainsLibrary = &lib
			}
		}
		dirs = append(dirs, d)
	}
	sort.SliceStable(dirs, func(i, j int) bool { return media.NaturalLess(dirs[i].Name, dirs[j].Name) })
	truncated := len(dirs) > maxDirEntries
	if truncated {
		dirs = dirs[:maxDirEntries]
	}
	if dirs == nil {
		dirs = []dirEntryJSON{}
	}
	var parent *string
	if p != string(filepath.Separator) {
		pp := filepath.Dir(p)
		parent = &pp
	}
	out := map[string]any{"path": p, "parent": parent, "dirs": dirs}
	if truncated {
		out["truncated"] = true
	}
	writeJSON(w, http.StatusOK, out)
}
