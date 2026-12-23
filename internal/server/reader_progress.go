package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// ---- progress ----

type bookProgressJSON struct {
	Locator   string  `json:"locator"`
	Percent   float64 `json:"percent"`
	Completed bool    `json:"completed"`
	UpdatedAt string  `json:"updated_at"`
}

func (a *readerAPI) getProgress(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	a.writeProgress(w, r, b.id)
}

// writeProgress answers with the current user's progress of the book, or null without a row.
func (a *readerAPI) writeProgress(w http.ResponseWriter, r *http.Request, bookID int64) {
	var p bookProgressJSON
	err := a.db.QueryRowContext(r.Context(), `SELECT locator, percent, completed, updated_at
		FROM read_progress WHERE user_id = ? AND book_id = ?`, currentUser(r).ID, bookID).
		Scan(&p.Locator, &p.Percent, &p.Completed, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// putRead marks a book as read or unread for the current user and answers with the new progress
// (null when unread without a row). Unread keeps a zeroed row instead of deleting it so that the
// Kobo sync, which only sends rows changed since its cursor, can propagate the change.
func (a *readerAPI) putRead(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	var in struct {
		Read *bool `json:"read"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Read == nil {
		writeError(w, http.StatusBadRequest, "read must be true or false")
		return
	}
	if err := a.markRead(r.Context(), currentUser(r).ID, b.id, *in.Read); err != nil {
		serverError(w, err)
		return
	}
	a.writeProgress(w, r, b.id)
}

// markRead is the write of putRead, in one transaction with the reading log.
func (a *readerAPI) markRead(ctx context.Context, userID, bookID int64, read bool) error {
	tx, err := a.db.BeginTx(ctx, nil) // takes the write lock (see db.Open)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if read {
		prev, err := progressBefore(ctx, tx, userID, bookID)
		if err != nil {
			return err
		}
		// The locator of an existing row is kept so that re-reading can still resume if wanted.
		if _, err := tx.ExecContext(ctx, `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
			VALUES (?, ?, '', 1, 1, datetime('now'))
			ON CONFLICT (user_id, book_id) DO UPDATE SET percent = 1, completed = 1, updated_at = excluded.updated_at
			WHERE read_progress.completed = 0 OR read_progress.percent < 1`, userID, bookID); err != nil {
			return err
		}
		// Ticking off a book that was never opened here says nothing about when it was read.
		if prev != nil && prev.percent > 0 && !prev.completed {
			if err := recordFinish(ctx, tx, userID, bookID, time.Now().UTC().Format(time.DateTime)); err != nil {
				return err
			}
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE read_progress SET locator = '', percent = 0, completed = 0,
			updated_at = datetime('now') WHERE user_id = ? AND book_id = ? AND (percent <> 0 OR completed <> 0)`,
			userID, bookID); err != nil {
			return err
		}
		if err := undoFinish(ctx, tx, userID, bookID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// progressState is the stored progress of one book, as PUT /series/{id}/read reports it and PUT /progress/restore
// takes it back.
type progressState struct {
	BookID    int64   `json:"book_id"`
	Locator   string  `json:"locator"`
	Percent   float64 `json:"percent"`
	Completed bool    `json:"completed"`
}

const (
	maxRestoreItems = 5000
	// maxRestoreBytes is above decode's limit: a whole series of long locators has to fit.
	maxRestoreBytes = 16 << 20
)

// restoreProgress puts back the progress of books for the current user (the undo of marking read or unread). Books the
// user cannot see are skipped. updated_at is now, not the old time, so that the Kobo sync (see putRead) sends the rows
// again. A state without progress zeroes an existing row and creates none. The reading log follows the books written
// (see restoredProgress).
func (a *readerAPI) restoreProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []progressState `json:"items"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRestoreBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxRestoreItems {
		writeError(w, http.StatusBadRequest, "items must be 1 to 5000 entries")
		return
	}
	for _, it := range in.Items {
		if len(it.Locator) > maxLocatorBytes {
			writeError(w, http.StatusBadRequest, "locator must be at most 2048 bytes")
			return
		}
		if !(it.Percent >= 0 && it.Percent <= 1) {
			writeError(w, http.StatusBadRequest, "percent must be between 0 and 1")
			return
		}
	}
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	upsert, err := tx.PrepareContext(r.Context(), `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
		SELECT ?, b.id, ?, ?, ?, datetime('now') FROM books b WHERE b.id = ? AND `+bv+`
		ON CONFLICT (user_id, book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent,
			completed = excluded.completed, updated_at = excluded.updated_at`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer upsert.Close()
	zero, err := tx.PrepareContext(r.Context(), `UPDATE read_progress SET locator = '', percent = 0, completed = 0,
		updated_at = datetime('now') WHERE user_id = ? AND (locator <> '' OR percent <> 0 OR completed <> 0)
		AND book_id IN (SELECT b.id FROM books b WHERE b.id = ? AND `+bv+`)`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer zero.Close()
	now := time.Now().UTC().Format(time.DateTime)
	for _, it := range in.Items {
		var res sql.Result
		if it.Locator == "" && it.Percent == 0 && !it.Completed {
			res, err = zero.ExecContext(r.Context(), append([]any{u.ID, it.BookID}, bargs...)...)
		} else {
			res, err = upsert.ExecContext(r.Context(),
				append([]any{u.ID, it.Locator, it.Percent, it.Completed, it.BookID}, bargs...)...)
		}
		var written int64
		if err == nil {
			written, err = res.RowsAffected()
		}
		if err == nil && written > 0 {
			err = restoredProgress(r.Context(), tx, u.ID, it, now)
		}
		if err != nil {
			serverError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *readerAPI) putProgress(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	var in struct {
		Locator   string   `json:"locator"`
		Percent   *float64 `json:"percent"`
		Completed *bool    `json:"completed"`
		// UpdatedAt (RFC 3339) is when the position was read; set by a client that was offline.
		UpdatedAt *string `json:"updated_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.Locator == "" || len(in.Locator) > maxLocatorBytes:
		writeError(w, http.StatusBadRequest, "locator must be 1 to 2048 bytes")
		return
	case in.Percent == nil || !(*in.Percent >= 0 && *in.Percent <= 1):
		writeError(w, http.StatusBadRequest, "percent must be between 0 and 1")
		return
	}
	completed := *in.Percent >= 0.999
	if in.Completed != nil {
		completed = *in.Completed
	}
	// Without updated_at the position is stored as of now and always wins. With it (an offline
	// client catching up) a time ahead of the server clock is clamped to now and the row is only replaced by a newer reading.
	var at any
	if in.UpdatedAt != nil {
		t, err := time.Parse(time.RFC3339, *in.UpdatedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "updated_at must be an RFC 3339 time")
			return
		}
		now := time.Now().UTC()
		if t.After(now) {
			t = now
		}
		at = t.UTC().Format("2006-01-02 15:04:05")
	}
	if err := a.saveProgress(r.Context(), currentUser(r).ID, b.id, in.Locator, *in.Percent, completed, at); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveProgress is the write of putProgress, in one transaction with the reading log. at is the time
// of an offline reading, nil for now.
func (a *readerAPI) saveProgress(ctx context.Context, userID, bookID int64, locator string, percent float64, completed bool, at any) error {
	tx, err := a.db.BeginTx(ctx, nil) // takes the write lock (see db.Open)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	prev, err := progressBefore(ctx, tx, userID, bookID)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
		VALUES (?, ?, ?, ?, ?, COALESCE(?, datetime('now')))
		ON CONFLICT (user_id, book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent,
			completed = excluded.completed, updated_at = excluded.updated_at
		WHERE ? IS NULL OR excluded.updated_at >= read_progress.updated_at`,
		userID, bookID, locator, percent, completed, at, at)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n > 0 { // an older offline reading that lost is not logged
		read, ok := at.(string)
		if !ok {
			read = time.Now().UTC().Format(time.DateTime)
		}
		if err := recordProgress(ctx, tx, userID, bookID, prev, percent, completed, read); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *readerAPI) deleteProgress(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM read_progress WHERE user_id = ? AND book_id = ?`,
		currentUser(r).ID, b.id); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
