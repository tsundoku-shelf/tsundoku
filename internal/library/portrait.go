package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
)

// PortraitWidth is the width author portraits are scaled down to (they are shown at most 150 CSS pixels wide).
const PortraitWidth = 400

// AuthorPortraitPath is where the portrait of an author is stored: a JPEG scaled to PortraitWidth.
func AuthorPortraitPath(dataDir string, authorID int64) string {
	return filepath.Join(dataDir, "covers", "authors", fmt.Sprintf("%d.jpg", authorID))
}

// PortraitFileName is the file Tsundoku writes into an author folder.
const PortraitFileName = "author.jpg"

// portraitNames are the file names of a portrait in the author folder, in order of preference.
var portraitNames = func() []string {
	var out []string
	for _, n := range []string{"author", "portrait", "folder"} {
		for _, e := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			out = append(out, n+e)
		}
	}
	return out
}()

// FindAuthorPortrait returns the portrait in an author folder (author.*, portrait.*, folder.*; jpg, png or webp)
// and its modification time, or "" if there is none.
func FindAuthorPortrait(folder string) (string, int64) {
	for _, n := range portraitNames {
		if st, err := os.Stat(filepath.Join(folder, n)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(folder, n), st.ModTime().UnixNano()
		}
	}
	return "", 0
}

// StoreAuthorPortrait scales an image (JPEG, PNG or WebP) down to PortraitWidth and stores it as the portrait of the
// author. It returns the stored JPEG and its SHA-256. Re-encoding drops all metadata.
func StoreAuthorPortrait(dataDir string, authorID int64, image []byte) (jpeg []byte, hash string, err error) {
	jpeg, err = media.ThumbnailAt(image, PortraitWidth)
	if err != nil {
		return nil, "", err
	}
	if err := media.WriteFileAtomic(AuthorPortraitPath(dataDir, authorID), jpeg); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(jpeg)
	return jpeg, hex.EncodeToString(sum[:]), nil
}

// readAuthorPortraits finds the portraits in the author folders of a scan. It runs outside the write transaction: it
// reads and scales files. Only authors whose file is new or changed (or all, with force) are returned.
func (w *writer) readAuthorPortraits(ctx context.Context, nfos map[string]*nfo.Author, force bool) ([]portraitUpdate, error) {
	if len(w.authorDirs) == 0 {
		return nil, nil
	}
	type known struct {
		id      int64
		name    string
		source  string
		mtime   int64
		locked  bool
		hasFile bool
	}
	rows, err := w.s.DB.QueryContext(ctx, `
		SELECT DISTINCT a.id, a.name, a.image_source, COALESCE(a.image_mtime, 0), a.image_locked
		FROM authors a JOIN book_authors ba ON ba.author_id = a.id JOIN books b ON b.id = ba.book_id
		WHERE b.library_id = ?`, w.lib.ID)
	if err != nil {
		return nil, err
	}
	var authors []known
	for rows.Next() {
		var k known
		if err := rows.Scan(&k.id, &k.name, &k.source, &k.mtime, &k.locked); err != nil {
			rows.Close()
			return nil, err
		}
		authors = append(authors, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []portraitUpdate
	seen := map[int64]bool{}
	for dir, root := range w.authorDirs {
		name := dir
		if a := nfos[dir]; a != nil && strings.TrimSpace(a.Name) != "" {
			name = strings.TrimSpace(a.Name)
		}
		var k *known
		if rid, ok, err := ResolveAuthor(ctx, w.s.DB, name); err != nil {
			return nil, err
		} else if ok {
			for i := range authors {
				if authors[i].id == rid {
					k = &authors[i]
					break
				}
			}
		}
		for i := 0; k == nil && i < len(authors); i++ {
			if authors[i].name == name {
				k = &authors[i]
				break
			}
		}
		if k == nil {
			for i := range authors {
				if IsAuthorName(authors[i].name, name) {
					k = &authors[i]
					break
				}
			}
		}
		if k == nil || seen[k.id] {
			continue
		}
		seen[k.id] = true
		file, mt := FindAuthorPortrait(filepath.Join(root, filepath.FromSlash(dir)))
		switch {
		case file == "":
			if k.source == "local" {
				out = append(out, portraitUpdate{id: k.id, clear: true})
			}
		case !force && k.mtime == mt:
			// Unchanged, or the file Tsundoku wrote itself, or one the portrait of which a librarian removed.
		default:
			data, err := os.ReadFile(file)
			var hash string
			if err == nil {
				_, hash, err = StoreAuthorPortrait(w.s.DataDir, k.id, data)
			}
			if err != nil {
				w.s.log().Warn("scan: unusable author portrait", "path", file, "err", err)
				continue
			}
			out = append(out, portraitUpdate{id: k.id, mtime: mt, hash: hash})
		}
	}
	return out, nil
}

// portraitUpdate is a change to the portrait of an author found in an author folder.
type portraitUpdate struct {
	id    int64
	mtime int64
	hash  string
	clear bool // the file is gone
}

// applyAuthorPortraits stores the result of readAuthorPortraits.
func (w *writer) applyAuthorPortraits(ctx context.Context, ups []portraitUpdate) error {
	for _, u := range ups {
		var err error
		if u.clear {
			_, err = w.tx.ExecContext(ctx, `UPDATE authors SET image_source = '', image_hash = NULL, image_version = 0, image_mtime = NULL,
				image_url = NULL, image_ref = NULL, image_checked_at = NULL WHERE id = ? AND image_source = 'local'`, u.id)
			if err == nil {
				os.Remove(AuthorPortraitPath(w.s.DataDir, u.id))
			}
		} else {
			_, err = w.tx.ExecContext(ctx, `UPDATE authors SET image_source = 'local', image_hash = ?, image_version = ?, image_mtime = ?,
				image_url = NULL, image_locked = 0, image_checked_at = datetime('now') WHERE id = ?`, u.hash, time.Now().Unix(), u.mtime, u.id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
