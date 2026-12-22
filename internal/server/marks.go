package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Bookmarks and notes ("marks") of the current user in a book.

const (
	maxMarkLabelBytes = 500
	maxMarkQuoteBytes = 8000
	maxMarkTextBytes  = 20000
	maxMarksPerBook   = 5000 // per user
)

type markJSON struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	Locator   string  `json:"locator"`
	Percent   float64 `json:"percent"`
	Label     string  `json:"label"`
	Quote     string  `json:"quote"`
	Text      string  `json:"text"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

// markID returns the {markId} of the URL if it is shaped like a UUID; otherwise it answers 400.
func markID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, "markId")
	if len(id) != 36 || strings.Trim(id, "0123456789abcdefABCDEF-") != "" {
		writeError(w, http.StatusBadRequest, "mark id must be a UUID")
		return "", false
	}
	return id, true
}

func (a *readerAPI) getMarks(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, kind, locator, percent, label, quote, text, created_at, updated_at
		FROM book_marks WHERE user_id = ? AND book_id = ? ORDER BY percent, created_at, id`, currentUser(r).ID, b.id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	marks := []markJSON{}
	for rows.Next() {
		var m markJSON
		if err := rows.Scan(&m.ID, &m.Kind, &m.Locator, &m.Percent, &m.Label, &m.Quote, &m.Text, &m.CreatedAt, &m.UpdatedAt); err != nil {
			serverError(w, err)
			return
		}
		marks = append(marks, m)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"marks": marks})
}

// putMark creates or replaces a mark. It is idempotent, so that an offline client can send it again.
func (a *readerAPI) putMark(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	id, ok := markID(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind    string   `json:"kind"`
		Locator string   `json:"locator"`
		Percent *float64 `json:"percent"`
		Label   string   `json:"label"`
		Quote   string   `json:"quote"`
		Text    string   `json:"text"`
		// UpdatedAt (RFC 3339) is when the change was made; set by a client that was offline.
		UpdatedAt *string `json:"updated_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	var invalid string
	switch {
	case in.Kind != "bookmark" && in.Kind != "note":
		invalid = "kind must be bookmark or note"
	case in.Locator == "" || len(in.Locator) > maxLocatorBytes:
		invalid = "locator must be 1 to 2048 bytes"
	case in.Percent == nil || !(*in.Percent >= 0 && *in.Percent <= 1):
		invalid = "percent must be between 0 and 1"
	case len(in.Label) > maxMarkLabelBytes:
		invalid = "label must be at most 500 bytes"
	case len(in.Quote) > maxMarkQuoteBytes:
		invalid = "quote must be at most 8000 bytes"
	case len(in.Text) > maxMarkTextBytes:
		invalid = "text must be at most 20000 bytes"
	case in.Kind == "note" && strings.TrimSpace(in.Text) == "":
		invalid = "a note needs a text"
	case in.Kind == "bookmark" && in.Text != "":
		invalid = "a bookmark has no text"
	}
	if invalid != "" {
		writeError(w, http.StatusBadRequest, invalid)
		return
	}
	// As for the reading progress: without updated_at the change is of now and always wins; with it a
	// time ahead of the server clock is clamped and an older change does not replace a newer one.
	var at any
	if in.UpdatedAt != nil {
		t, err := time.Parse(time.RFC3339, *in.UpdatedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "updated_at must be an RFC 3339 time")
			return
		}
		if now := time.Now().UTC(); t.After(now) {
			t = now
		}
		at = t.UTC().Format("2006-01-02 15:04:05")
	}

	// The transaction takes the write lock at once (db.Open), so the checks cannot race.
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	uid := currentUser(r).ID
	var book int64
	var kind string
	switch err := tx.QueryRowContext(r.Context(), `SELECT book_id, kind FROM book_marks WHERE user_id = ? AND id = ?`,
		uid, id).Scan(&book, &kind); {
	case errors.Is(err, sql.ErrNoRows):
		var n int
		if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM book_marks WHERE user_id = ? AND book_id = ?`,
			uid, b.id).Scan(&n); err != nil {
			serverError(w, err)
			return
		}
		if n >= maxMarksPerBook {
			writeError(w, http.StatusConflict, "too many bookmarks and notes in this book")
			return
		}
	case err != nil:
		serverError(w, err)
		return
	case book != b.id:
		writeError(w, http.StatusConflict, "the mark belongs to another book")
		return
	case kind != in.Kind:
		writeError(w, http.StatusConflict, "the kind of a mark cannot change")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO book_marks
			(user_id, book_id, id, kind, locator, percent, label, quote, text, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, datetime('now')), COALESCE(?, datetime('now')))
		ON CONFLICT (user_id, id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent,
			label = excluded.label, quote = excluded.quote, text = excluded.text, updated_at = excluded.updated_at
		WHERE ? IS NULL OR excluded.updated_at >= book_marks.updated_at`,
		uid, b.id, id, in.Kind, in.Locator, *in.Percent, in.Label, in.Quote, in.Text, at, at, at); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteMark removes a mark; a mark that does not exist is fine (replayed requests).
func (a *readerAPI) deleteMark(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	id, ok := markID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM book_marks WHERE user_id = ? AND book_id = ? AND id = ?`,
		currentUser(r).ID, b.id, id); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
