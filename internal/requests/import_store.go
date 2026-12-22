package requests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// LibraryRef is a library as the import settings list it.
type LibraryRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Root string `json:"-"`
	Kind string `json:"kind"`
	// Naming templates of the library ("" = standard).
	Naming        string `json:"-"`
	NamingNoSerie string `json:"-"`
	AuthorOrder   string `json:"-"` // "natural" or "sorted"
}

// ManagedLibraries returns the managed libraries of a media type: the ones that can receive imports.
func (s *Store) ManagedLibraries(ctx context.Context, mt metadata.MediaType) ([]LibraryRef, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, root_path, kind, COALESCE(naming_template, ''), COALESCE(naming_template_noseries, ''), COALESCE(naming_author, 'natural') FROM libraries WHERE mode = 'managed' AND kind = ? ORDER BY name, id`, string(mt))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LibraryRef{}
	for rows.Next() {
		var l LibraryRef
		if err := rows.Scan(&l.ID, &l.Name, &l.Root, &l.Kind, &l.Naming, &l.NamingNoSerie, &l.AuthorOrder); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ImportTarget is the library that receives the imports of a media type: the one an admin chose, else
// the only managed library of that kind. nil if there is none.
func (s *Store) ImportTarget(ctx context.Context, mt metadata.MediaType) (*LibraryRef, error) {
	libs, err := s.ManagedLibraries(ctx, mt)
	if err != nil {
		return nil, err
	}
	var chosen int64
	err = s.DB.QueryRowContext(ctx, `SELECT library_id FROM request_import_targets WHERE media_type = ?`, string(mt)).Scan(&chosen)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	for i := range libs {
		if libs[i].ID == chosen {
			return &libs[i], nil
		}
	}
	if len(libs) == 1 {
		return &libs[0], nil
	}
	return nil, nil
}

// ImportTargetChoice is the setting of one media type.
type ImportTargetChoice struct {
	Selected  *int64       `json:"selected"`  // what an admin chose; nil: automatic
	Effective *int64       `json:"effective"` // where imports go now; nil: nowhere
	Options   []LibraryRef `json:"options"`   // managed libraries of the kind
}

// ImportTargets returns the settings of all media types.
func (s *Store) ImportTargets(ctx context.Context) (map[metadata.MediaType]ImportTargetChoice, error) {
	out := map[metadata.MediaType]ImportTargetChoice{}
	for _, mt := range metadata.MediaTypes {
		opts, err := s.ManagedLibraries(ctx, mt)
		if err != nil {
			return nil, err
		}
		c := ImportTargetChoice{Options: opts}
		var id int64
		err = s.DB.QueryRowContext(ctx, `SELECT library_id FROM request_import_targets WHERE media_type = ?`, string(mt)).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		for _, o := range opts {
			if err == nil && o.ID == id {
				c.Selected = &id
			}
		}
		t, err := s.ImportTarget(ctx, mt)
		if err != nil {
			return nil, err
		}
		if t != nil {
			c.Effective = &t.ID
		}
		out[mt] = c
	}
	return out, nil
}

// SetImportTargets stores the choices; a nil library means automatic. Only managed libraries of the
// right kind are accepted.
func (s *Store) SetImportTargets(ctx context.Context, choices map[metadata.MediaType]*int64) error {
	for mt := range choices {
		if !mt.Valid() {
			return invalid("media_type", "unknown media type")
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for mt, id := range choices {
		if id == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM request_import_targets WHERE media_type = ?`, string(mt)); err != nil {
				return err
			}
			continue
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM libraries WHERE id = ? AND kind = ? AND mode = 'managed'`, *id, string(mt)).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalid(string(mt), "choose a managed %s library", mt)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO request_import_targets (media_type, library_id) VALUES (?, ?)
			ON CONFLICT(media_type) DO UPDATE SET library_id = excluded.library_id`, string(mt), *id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Importing returns the requests whose finished download waits to be imported.
func (s *Store) Importing(ctx context.Context) ([]*Request, error) {
	return s.query(ctx, `r.status = 'importing'`)
}

// RetryImport puts a request whose import failed (or that waits) back to "importing". It needs the
// path of a finished download.
func (s *Store) RetryImport(ctx context.Context, id int64) (*Request, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'importing', status_detail = '', updated_at = datetime('now')
		WHERE id = ? AND status IN ('failed', 'importing') AND download_path <> ''`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Request(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.Request(ctx, id)
}

// Imported marks a request as in the library and links it to the series and the volume.
func (s *Store) Imported(ctx context.Context, id int64, seriesID, bookID *int64, detail string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'available', status_detail = ?,
		series_id = COALESCE(?, series_id), book_id = ?, updated_at = datetime('now') WHERE id = ? AND status = 'importing'`,
		clip(detail), seriesID, bookID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

// SetImportDetail changes the detail of a request that is importing.
func (s *Store) SetImportDetail(ctx context.Context, id int64, detail string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE requests SET status_detail = ? WHERE id = ? AND status = 'importing' AND status_detail <> ?`,
		clip(detail), id, clip(detail))
	return err
}

// libraryPaths returns the folders of a library; empty if only its root folder is known.
func (s *Store) libraryPaths(ctx context.Context, libID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// importLibrary is where the download of a request goes: the library of its series if that is a
// managed one of the media type, else the import target. nil if there is none.
func (s *Store) importLibrary(ctx context.Context, mt metadata.MediaType, si *seriesInfo) (*LibraryRef, error) {
	if si != nil {
		libs, err := s.ManagedLibraries(ctx, mt)
		if err != nil {
			return nil, err
		}
		for i := range libs {
			if libs[i].ID == si.LibraryID {
				return &libs[i], nil
			}
		}
	}
	return s.ImportTarget(ctx, mt)
}

// seriesInfo is what the naming needs to know about the series of a request.
type seriesInfo struct {
	Title     string
	LibraryID int64
	Folder    string
}

func (s *Store) series(ctx context.Context, id int64) (*seriesInfo, error) {
	var si seriesInfo
	var folder sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT title, library_id, folder FROM series WHERE id = ?`, id).Scan(&si.Title, &si.LibraryID, &folder)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("series %d: %w", id, err)
	}
	si.Folder = folder.String
	return &si, nil
}
