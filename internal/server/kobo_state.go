package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Reading state. The device keeps a bookmark (progress in percent and a location inside the book
// that only a Kobo understands) and a status. We store the same as read_progress: percent 0..1,
// completed, and a locator. A locator set by the device is "kobo:" followed by JSON with its
// location, so that the next sync can hand exactly that location back. A locator set by the web
// reader is an EPUB CFI, which the device cannot use: it only gets the percentage then.

const koboLocatorPrefix = "kobo:"

type koboLocation struct {
	Value                        string   `json:"Value,omitempty"`
	Type                         string   `json:"Type,omitempty"`
	Source                       string   `json:"Source,omitempty"`
	ContentSourceProgressPercent *float64 `json:"ContentSourceProgressPercent,omitempty"`
}

type koboProgress struct {
	Locator   string
	Percent   float64 // 0..1
	Completed bool
	UpdatedAt string
}

func (k *koboAPI) progressOf(ctx context.Context, userID int64, books []koboBookRow) (map[int64]*koboProgress, error) {
	out := map[int64]*koboProgress{}
	for _, b := range books {
		p, err := k.loadProgress(ctx, userID, b.ID)
		if err != nil {
			return nil, err
		}
		if p != nil {
			out[b.ID] = p
		}
	}
	return out, nil
}

func (k *koboAPI) loadProgress(ctx context.Context, userID, bookID int64) (*koboProgress, error) {
	return loadKoboProgress(ctx, k.db, userID, bookID)
}

func loadKoboProgress(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, userID, bookID int64) (*koboProgress, error) {
	var p koboProgress
	err := q.QueryRowContext(ctx, `SELECT locator, percent, completed, updated_at FROM read_progress
		WHERE user_id = ? AND book_id = ?`, userID, bookID).Scan(&p.Locator, &p.Percent, &p.Completed, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// koboReadingState builds the ReadingState object for a book.
func koboReadingState(bookID int64, created string, p *koboProgress) map[string]any {
	id := koboBookUUID(bookID)
	createdAt := koboTime(parseDBTime(created))
	modified := createdAt
	status := "ReadyToRead"
	bookmark := map[string]any{"LastModified": createdAt}
	started := 0
	if p != nil {
		modified = koboTime(parseDBTime(p.UpdatedAt))
		bookmark["LastModified"] = modified
		bookmark["ProgressPercent"] = roundPercent(p.Percent * 100)
		started = 1
		switch {
		case p.Completed:
			status = "Finished"
			bookmark["ProgressPercent"] = 100
		case p.Percent > 0:
			status = "Reading"
		default:
			started = 0
		}
		if rest, ok := strings.CutPrefix(p.Locator, koboLocatorPrefix); ok {
			var loc koboLocation
			if json.Unmarshal([]byte(rest), &loc) == nil {
				if loc.Value != "" {
					bookmark["Location"] = map[string]any{"Value": loc.Value, "Type": loc.Type, "Source": loc.Source}
				}
				if loc.ContentSourceProgressPercent != nil {
					bookmark["ContentSourceProgressPercent"] = *loc.ContentSourceProgressPercent
				}
			}
		}
	}
	return map[string]any{
		"EntitlementId":     id,
		"Created":           createdAt,
		"LastModified":      modified,
		"PriorityTimestamp": modified,
		"StatusInfo":        map[string]any{"LastModified": modified, "Status": status, "TimesStartedReading": started},
		"Statistics":        map[string]any{"LastModified": modified},
		"CurrentBookmark":   bookmark,
	}
}

func roundPercent(v float64) float64 { return math.Round(v*100) / 100 }

// changedStates returns ChangedReadingState items for read_progress rows of synced books that
// changed since the cursor in tok, at most budget of them, and the advanced cursor.
func (k *koboAPI) changedStates(r *http.Request, dev koboDevice, tok koboSyncToken, embedded map[int64]bool, budget int) (koboSyncToken, []any, bool, error) {
	u := currentUser(r)
	rows, err := k.db.QueryContext(r.Context(), `
		SELECT rp.book_id, rp.locator, rp.percent, rp.completed, rp.updated_at, b.created_at
		FROM read_progress rp
		JOIN kobo_synced_books sb ON sb.book_id = rp.book_id AND sb.app_password_id = ?
		JOIN books b ON b.id = rp.book_id
		WHERE rp.user_id = ? AND rp.updated_at >= ?
		ORDER BY rp.updated_at, rp.book_id LIMIT ?`,
		dev.ID, u.ID, tok.ReadingState, budget+len(tok.ReadingStateIDs)+1)
	if err != nil {
		return tok, nil, false, err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	for _, id := range tok.ReadingStateIDs {
		seen[id] = true
	}
	next := tok
	next.ReadingStateIDs = append([]int64(nil), tok.ReadingStateIDs...)
	var items []any
	count := 0
	more := false
	for rows.Next() {
		var id int64
		var created string
		var p koboProgress
		if err := rows.Scan(&id, &p.Locator, &p.Percent, &p.Completed, &p.UpdatedAt, &created); err != nil {
			return tok, nil, false, err
		}
		if p.UpdatedAt == tok.ReadingState && seen[id] {
			continue // sent in an earlier response
		}
		if count == budget {
			more = true
			break
		}
		count++
		if p.UpdatedAt > next.ReadingState {
			next.ReadingState, next.ReadingStateIDs = p.UpdatedAt, []int64{id}
		} else {
			next.ReadingStateIDs = append(next.ReadingStateIDs, id)
		}
		if !embedded[id] {
			items = append(items, map[string]any{"ChangedReadingState": map[string]any{
				"ReadingState": koboReadingState(id, created, &p),
			}})
		}
	}
	return next, items, more, rows.Err()
}

func (k *koboAPI) getState(w http.ResponseWriter, r *http.Request) {
	uuid := chi.URLParam(r, "uuid")
	b, ok, err := k.lookupEligible(r, uuid)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		k.notOurs(w, r, uuid)
		return
	}
	p, err := k.loadProgress(r.Context(), currentUser(r).ID, b.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, []any{koboReadingState(b.ID, b.CreatedAt, p)})
}

type koboStateRequest struct {
	ReadingStates []struct {
		CurrentBookmark *struct {
			ProgressPercent              *float64
			ContentSourceProgressPercent *float64
			Location                     *struct{ Value, Type, Source string }
		}
		StatusInfo *struct{ Status string }
		Statistics json.RawMessage
	}
}

func (k *koboAPI) putState(w http.ResponseWriter, r *http.Request) {
	uuid := chi.URLParam(r, "uuid")
	b, ok, err := k.lookupEligible(r, uuid)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		k.notOurs(w, r, uuid)
		return
	}
	var in koboStateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || len(in.ReadingStates) == 0 {
		writeError(w, http.StatusBadRequest, "malformed request: ReadingStates missing")
		return
	}
	st := in.ReadingStates[0]
	uid := currentUser(r).ID
	// Read, write and log in one transaction; it takes the write lock at once (see db.Open).
	tx, err := k.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	cur, err := loadKoboProgress(r.Context(), tx, uid, b.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	next := koboProgress{Locator: koboLocatorPrefix + "{}"}
	if cur != nil {
		next = *cur
	}
	result := map[string]any{"EntitlementId": uuid}
	if bm := st.CurrentBookmark; bm != nil {
		if bm.ProgressPercent != nil && !math.IsNaN(*bm.ProgressPercent) {
			pct := math.Min(math.Max(*bm.ProgressPercent/100, 0), 1)
			if cur == nil || math.Abs(pct-cur.Percent) > 1e-9 {
				next.Locator = koboLocatorPrefix + "{}" // the old locator no longer matches the percentage
			}
			next.Percent = pct
		}
		if loc := bm.Location; loc != nil && loc.Value != "" && len(loc.Value)+len(loc.Type)+len(loc.Source) < 1500 {
			raw, _ := json.Marshal(koboLocation{Value: loc.Value, Type: loc.Type, Source: loc.Source, ContentSourceProgressPercent: bm.ContentSourceProgressPercent})
			next.Locator = koboLocatorPrefix + string(raw)
		}
		result["CurrentBookmarkResult"] = map[string]any{"Result": "Success"}
	}
	switch {
	case st.StatusInfo != nil && st.StatusInfo.Status == "Finished":
		next.Completed = true
		if st.CurrentBookmark == nil || st.CurrentBookmark.ProgressPercent == nil {
			next.Percent = 1
		}
		result["StatusInfoResult"] = map[string]any{"Result": "Success"}
	case st.StatusInfo != nil:
		next.Completed = false
		result["StatusInfoResult"] = map[string]any{"Result": "Success"}
	case st.CurrentBookmark != nil:
		next.Completed = next.Percent >= 0.999
	}
	if len(st.Statistics) > 0 && string(st.Statistics) != "null" {
		result["StatisticsResult"] = map[string]any{"Result": "Success"}
	}
	if next.Percent == 0 && !next.Completed {
		// Back to unread: the same as "mark as unread" in the web reader.
		_, err = tx.ExecContext(r.Context(), `DELETE FROM read_progress WHERE user_id = ? AND book_id = ?`, uid, b.ID)
	} else {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
			VALUES (?, ?, ?, ?, ?, datetime('now'))
			ON CONFLICT (user_id, book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent,
				completed = excluded.completed, updated_at = excluded.updated_at`,
			uid, b.ID, next.Locator, next.Percent, next.Completed)
		if err == nil {
			var prev *storedProgress
			if cur != nil {
				prev = &storedProgress{percent: cur.Percent, completed: cur.Completed}
			}
			err = recordProgress(r.Context(), tx, uid, b.ID, prev, next.Percent, next.Completed, time.Now().UTC().Format(time.DateTime))
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, err)
		return
	}
	now := koboTime(time.Now())
	result["LastModified"], result["PriorityTimestamp"] = now, now
	writeJSON(w, http.StatusOK, map[string]any{"RequestResult": "Success", "UpdateResults": []any{result}})
}
