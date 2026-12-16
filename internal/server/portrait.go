package server

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

const (
	portraitMaxBytes = 8 << 20  // size of an uploaded file
	portraitMaxPixel = 40 << 20 // decoded pixels (a decompression bomb is a small file)
)

// portraitURL is where the portrait of an author is served; nil if the author has none. The version busts the cache.
func portraitURL(id, version int64) *string {
	if version == 0 {
		return nil
	}
	u := fmt.Sprintf("/api/v1/authors/%d/portrait?v=%d", id, version)
	return &u
}

// lookPortraits asks for portraits of the authors of a library that were never looked up; it runs in the background.
func (a *libraryAPI) lookPortraits(libID int64) {
	if a.meta == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = a.meta.QueueLibraryPortraits(ctx, libID, false)
	}()
}

// authorVisible reports whether the user sees at least one work of the author (what getAuthor answers 404 on).
func (a *libraryAPI) authorVisible(r *http.Request, id int64) (bool, error) {
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	args := []any{id, id, id}
	args = append(args, sargs...)
	args = append(args, id)
	args = append(args, bargs...)
	var ok bool
	err := a.db.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM series s WHERE s.id IN (`+authorSeriesIDs+`) AND `+sv+`)
		OR EXISTS (SELECT 1 FROM books b WHERE b.id IN (`+authorStandaloneIDs+`) AND `+bv+`)`, args...).Scan(&ok)
	return ok, err
}

// authorPortrait serves the portrait of an author the user sees a work of.
func (a *libraryAPI) authorPortrait(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var version int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT image_version FROM authors WHERE id = ?`, id).Scan(&version); err != nil || version == 0 {
		http.NotFound(w, r)
		return
	}
	if seen, err := a.authorVisible(r, id); err != nil {
		serverError(w, err)
		return
	} else if !seen {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(library.AuthorPortraitPath(a.dataDir, id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	if r.URL.Query().Get("v") != "" {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // the address changes with the picture
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600, stale-while-revalidate=86400")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// uploadAuthorPortrait takes a JPEG, PNG or WebP image (multipart field "file") as the portrait of the author. The image is
// decoded (so it is one) and stored scaled down as a JPEG; an upload is never replaced by a lookup.
func (a *libraryAPI) uploadAuthorPortrait(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canEditAuthor(w, r, id) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, portraitMaxBytes+(64<<10))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart upload")
		return
	}
	var data []byte
	for {
		part, err := mr.NextPart()
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 8 MB")
				return
			}
			break
		}
		if part.FormName() != "file" {
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, portraitMaxBytes+1))
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 8 MB")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid upload")
			return
		}
		break
	}
	if data == nil {
		writeError(w, http.StatusBadRequest, `the upload needs a "file" part`)
		return
	}
	if len(data) > portraitMaxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 8 MB")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		writeError(w, http.StatusUnsupportedMediaType, "the file is not a JPEG, PNG or WebP image")
		return
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > portraitMaxPixel {
		writeError(w, http.StatusBadRequest, "the image has too many pixels")
		return
	}
	_, hash, err := library.StoreAuthorPortrait(a.dataDir, id, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the image cannot be read")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `UPDATE authors SET image_source = 'upload', image_hash = ?, image_version = ?, image_url = NULL, image_ref = NULL,
		image_locked = 0, image_checked_at = datetime('now') WHERE id = ?`, hash, time.Now().Unix(), id); err != nil {
		serverError(w, err)
		return
	}
	if a.meta != nil {
		a.meta.QueuePortraitWriteback(r.Context(), id)
	}
	a.writePortraitState(w, r, id)
}

// deleteAuthorPortrait removes the portrait; no lookup puts one back until a librarian asks for a new one. A picture in the
// author folder stays where it is (the scanner leaves it alone as long as it does not change).
func (a *libraryAPI) deleteAuthorPortrait(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canEditAuthor(w, r, id) {
		return
	}
	if err := a.clearPortrait(r.Context(), id, true); err != nil {
		serverError(w, err)
		return
	}
	a.writePortraitState(w, r, id)
}

// refetchAuthorPortrait forgets an uploaded or fetched portrait (and a removal) and asks the providers again, in the
// background. A portrait from a file in the author folder stays: it always wins.
func (a *libraryAPI) refetchAuthorPortrait(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canEditAuthor(w, r, id) {
		return
	}
	var source string
	if err := a.db.QueryRowContext(r.Context(), `SELECT image_source FROM authors WHERE id = ?`, id).Scan(&source); err != nil {
		serverError(w, err)
		return
	}
	if source != "local" {
		if err := a.clearPortrait(r.Context(), id, false); err != nil {
			serverError(w, err)
			return
		}
		if a.meta != nil {
			a.meta.QueuePortrait(id, true)
		}
	}
	a.writePortraitState(w, r, id)
}

// clearPortrait drops the stored portrait; lock keeps lookups away (a removal), else the author counts as never looked up.
func (a *libraryAPI) clearPortrait(ctx context.Context, id int64, lock bool) error {
	_ = os.Remove(library.AuthorPortraitPath(a.dataDir, id))
	checked := "NULL"
	if lock {
		checked = "datetime('now')"
	}
	_, err := a.db.ExecContext(ctx, `UPDATE authors SET image_source = '', image_hash = NULL, image_version = 0, image_url = NULL, image_ref = NULL,
		image_locked = ?, image_checked_at = `+checked+` WHERE id = ?`, lock, id)
	return err
}

// librarianSeesAuthor answers 404 and returns false if the author does not exist for the user.
func (a *libraryAPI) librarianSeesAuthor(w http.ResponseWriter, r *http.Request, id int64) bool {
	seen, err := a.authorVisible(r, id)
	if err != nil {
		serverError(w, err)
		return false
	}
	if !seen {
		writeError(w, http.StatusNotFound, "author not found")
		return false
	}
	return true
}

// authorInHiddenLibrary reports whether the author has a work (series, volume, credit on either) in a library the user
// has no access to. An admin has access to all of them. One query over all link tables.
func (a *libraryAPI) authorInHiddenLibrary(ctx context.Context, u *auth.User, id int64) (bool, error) {
	if u.IsAdmin() {
		return false, nil
	}
	const hidden = "NOT IN (SELECT library_id FROM user_libraries WHERE user_id = ?)"
	var found bool
	err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM series s WHERE s.id IN (`+authorSeriesIDs+`) AND s.library_id `+hidden+`)
		OR EXISTS (SELECT 1 FROM books b WHERE (b.id IN (`+authorStandaloneIDs+`) OR b.id IN (SELECT book_id FROM book_authors WHERE author_id = ?)) AND b.library_id `+hidden+`)`,
		id, id, id, u.ID, id, id, u.ID).Scan(&found)
	return found, err
}

// canEditAuthor guards every change to an author. Authors are global: a change shows in every library the author is in
// (and is written back to the files there). So besides seeing the author (else 404) the user must have access to all
// libraries of the author, unless an admin; otherwise it answers 403 with the code author_in_other_library.
func (a *libraryAPI) canEditAuthor(w http.ResponseWriter, r *http.Request, id int64) bool {
	if !a.librarianSeesAuthor(w, r, id) {
		return false
	}
	hidden, err := a.authorInHiddenLibrary(r.Context(), currentUser(r), id)
	if err != nil {
		serverError(w, err)
		return false
	}
	if hidden {
		writeErrorCode(w, http.StatusForbidden, "author_in_other_library", "this author also appears in libraries you cannot access; only an admin can change them")
		return false
	}
	return true
}

// writePortraitState answers with the portrait the author has now.
func (a *libraryAPI) writePortraitState(w http.ResponseWriter, r *http.Request, id int64) {
	var version int64
	var source string
	var locked bool
	err := a.db.QueryRowContext(r.Context(), `SELECT image_version, image_source, image_locked FROM authors WHERE id = ?`, id).Scan(&version, &source, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "author not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"portrait_url": portraitURL(id, version), "portrait_source": source, "locked": locked})
}
