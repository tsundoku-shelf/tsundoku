package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// ---- settings ----

var readerTypes = []string{"books", "manga", "comics"}

// settingsFor loads the settings objects of the current user for the given scopes (missing: nil).
func (a *readerAPI) settingsFor(r *http.Request, scopes ...string) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(scopes)), ",")
	args := []any{currentUser(r).ID}
	for _, s := range scopes {
		args = append(args, s)
	}
	rows, err := a.db.QueryContext(r.Context(),
		`SELECT scope, settings FROM reader_settings WHERE user_id = ? AND scope IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var scope, s string
		if err := rows.Scan(&scope, &s); err != nil {
			return nil, err
		}
		out[scope] = json.RawMessage(s)
	}
	return out, rows.Err()
}

func (a *readerAPI) getSettings(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query().Get("book"); q != "" {
		id, err := strconv.ParseInt(q, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid book")
			return
		}
		b, ok := a.bookByID(w, r, id)
		if !ok {
			return
		}
		typ := readerType(b.kind)
		scopes := []string{"type:" + typ, "book:" + strconv.FormatInt(b.id, 10)}
		if b.seriesID != nil {
			scopes = append(scopes, "series:"+strconv.FormatInt(*b.seriesID, 10))
		}
		got, err := a.settingsFor(r, scopes...)
		if err != nil {
			serverError(w, err)
			return
		}
		var series json.RawMessage
		if b.seriesID != nil {
			series = got["series:"+strconv.FormatInt(*b.seriesID, 10)]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"type": typ, "series_id": b.seriesID,
			"type_settings": nullable(got["type:"+typ]), "series_settings": nullable(series),
			"book_settings": nullable(got["book:"+strconv.FormatInt(b.id, 10)]),
		})
		return
	}
	got, err := a.settingsFor(r, "type:books", "type:manga", "type:comics")
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]any{}
	for _, t := range readerTypes {
		out[t] = nullable(got["type:"+t])
	}
	writeJSON(w, http.StatusOK, out)
}

// nullable makes an absent settings object encode as null.
func nullable(m json.RawMessage) any {
	if len(m) == 0 {
		return nil
	}
	return m
}

// checkScope validates a settings scope and that the user may see the series or book it names.
// It answers the error itself and returns false if the scope is not usable.
func (a *readerAPI) checkScope(w http.ResponseWriter, r *http.Request, scope string) bool {
	kind, val, _ := strings.Cut(scope, ":")
	if kind == "type" {
		for _, t := range readerTypes {
			if val == t {
				return true
			}
		}
		writeError(w, http.StatusBadRequest, "unknown reader type")
		return false
	}
	id, err := strconv.ParseInt(val, 10, 64)
	if (kind != "series" && kind != "book") || err != nil || id <= 0 || strconv.FormatInt(id, 10) != val {
		writeError(w, http.StatusBadRequest, "scope must be type:<books|manga|comics>, series:<id> or book:<id>")
		return false
	}
	u := currentUser(r)
	var q string
	var args []any
	if kind == "series" {
		cond, a := seriesVisible(u)
		q, args = `SELECT COUNT(*) FROM series s WHERE s.id = ? AND `+cond, a
	} else {
		cond, a := bookVisible(u)
		q, args = `SELECT COUNT(*) FROM books b WHERE b.id = ? AND `+cond, a
	}
	var n int
	if err := a.db.QueryRowContext(r.Context(), q, append([]any{id}, args...)...).Scan(&n); err != nil {
		serverError(w, err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, kind+" not found")
		return false
	}
	return true
}

func (a *readerAPI) putSettings(w http.ResponseWriter, r *http.Request) {
	scope := chi.URLParam(r, "scope")
	if !a.checkScope(w, r, scope) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSettingsBytes+1))
	if err != nil || len(body) > maxSettingsBytes {
		writeError(w, http.StatusBadRequest, "settings must be at most 16 KB")
		return
	}
	var obj map[string]json.RawMessage // fails for anything but a JSON object (null decodes to nil)
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		writeError(w, http.StatusBadRequest, "settings must be a JSON object")
		return
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		writeError(w, http.StatusBadRequest, "settings must be a JSON object")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO reader_settings (user_id, scope, settings) VALUES (?, ?, ?)
		ON CONFLICT (user_id, scope) DO UPDATE SET settings = excluded.settings`,
		currentUser(r).ID, scope, compact.String()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *readerAPI) deleteSettings(w http.ResponseWriter, r *http.Request) {
	scope := chi.URLParam(r, "scope")
	if !a.checkScope(w, r, scope) {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM reader_settings WHERE user_id = ? AND scope = ?`,
		currentUser(r).ID, scope); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
