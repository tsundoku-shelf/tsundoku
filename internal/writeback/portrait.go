package writeback

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
)

// writeAuthorPortrait keeps author.jpg of the author folder of a book library (the first folder of the series' folder)
// in step with the portrait of the author: one that was fetched or uploaded is written there, like author.nfo. A picture
// that somebody put into the folder (anything that is not the file Tsundoku wrote, which it knows by its modification
// time) is never touched; the scanner reads it as the author's local portrait.
func (w *Writer) writeAuthorPortrait(ctx context.Context, s *seriesRow) (Outcome, error) {
	i := strings.Index(s.key, "/")
	if i <= 0 || strings.HasPrefix(s.key, "meta:") || strings.HasPrefix(s.key, "file:") {
		return Unchanged, nil
	}
	dir := filepath.Join(s.root, filepath.FromSlash(s.key[:i]))
	if s.folder.Valid {
		dir = s.folder.String
		for range strings.Count(s.key, "/") {
			dir = filepath.Dir(dir)
		}
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return Unchanged, nil
	}
	w.nfoMu.Lock()
	defer w.nfoMu.Unlock()

	name := s.key[:i]
	if cur, _, err := nfo.ReadAuthorRaw(dir); err == nil && cur != nil && strings.TrimSpace(cur.Name) != "" {
		name = strings.TrimSpace(cur.Name)
	}
	id, found, err := library.ResolveAuthor(ctx, w.DB, name)
	if err != nil {
		return Unchanged, err
	}
	if !found {
		return Unchanged, nil
	}
	var source string
	var hash sql.NullString
	var mtime sql.NullInt64
	if err := w.DB.QueryRowContext(ctx, `SELECT name, image_source, image_hash, image_mtime FROM authors WHERE id = ?`, id).Scan(&name, &source, &hash, &mtime); err != nil {
		return Unchanged, err
	}
	if source == "" || source == "local" || !hash.Valid {
		return Unchanged, nil
	}
	data, err := os.ReadFile(library.AuthorPortraitPath(w.DataDir, id))
	if err != nil {
		return Unchanged, nil
	}
	dst := filepath.Join(dir, library.PortraitFileName)
	if file, mt := library.FindAuthorPortrait(dir); file != "" {
		if file != dst || !mtime.Valid || mt != mtime.Int64 {
			return Unchanged, nil // somebody else's picture
		}
		if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, data) {
			return Unchanged, nil
		}
	}
	if err := media.WriteFileAtomic(dst, data); err != nil {
		return Unchanged, err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return Unchanged, err
	}
	if err := db.Exec(ctx, w.DB, `UPDATE authors SET image_mtime = ? WHERE id = ?`, st.ModTime().UnixNano(), id); err != nil {
		return Wrote, err
	}
	w.log().Info("writeback: author portrait written", "author", name, "path", dst)
	return Wrote, nil
}
