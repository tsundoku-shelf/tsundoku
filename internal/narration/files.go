package narration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// reconcile brings the file of a narration and the database together: what was written after the last
// recorded sentence is cut off. Recorded sentences the file no longer has cannot be made again, as their
// text is gone: they are dropped and lost is true. s.mu is held.
func (s *Service) reconcile(ctx context.Context, id int64) (lost bool, err error) {
	var end int64
	if err := s.DB.QueryRowContext(ctx, `SELECT bytes FROM narrations WHERE id = ?`, id).Scan(&end); err != nil {
		return false, err
	}
	var size int64
	switch st, err := os.Stat(s.path(id)); {
	case err == nil:
		size = st.Size()
	case !errors.Is(err, os.ErrNotExist):
		return false, err
	}
	if size > end {
		return false, os.Truncate(s.path(id), end)
	}
	if size == end {
		return false, nil
	}
	err = db.InTx(ctx, s.DB, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM narration_sentences
			WHERE narration_id = ? AND state = 'done' AND audio_offset + audio_length > ?`, id, size); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(audio_offset + audio_length), 0) FROM narration_sentences
			WHERE narration_id = ? AND state = 'done'`, id).Scan(&end); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE narrations SET bytes = ?1,
			total = (SELECT COUNT(*) FROM narration_sentences WHERE narration_id = ?2),
			done = (SELECT COUNT(*) FROM narration_sentences WHERE narration_id = ?2 AND state <> 'pending'),
			total_chars = (SELECT COALESCE(SUM(chars), 0) FROM narration_sentences WHERE narration_id = ?2 AND state <> 'skipped'),
			done_chars = (SELECT COALESCE(SUM(chars), 0) FROM narration_sentences WHERE narration_id = ?2 AND state = 'done'),
			revision = revision + 1, updated_at = datetime('now')
			WHERE id = ?2`, end, id)
		return err
	})
	if err == nil && size > end {
		err = os.Truncate(s.path(id), end)
	}
	return true, err
}

// recover runs at start: files are brought in line and interrupted jobs queued again.
func (s *Service) recover(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM narrations`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		lost, err := s.reconcile(ctx, id)
		if err != nil {
			// One broken file must not keep the server from starting.
			s.log().Warn("narration: checking audio failed", "narration", id, "err", err)
			continue
		}
		if lost {
			s.log().Warn("narration: audio is missing or cut short", "narration", id)
			if err := db.Exec(ctx, s.DB, `UPDATE narrations SET status = 'failed', error = ? WHERE id = ?`, errFailed, id); err != nil {
				return err
			}
		}
	}
	return db.Exec(ctx, s.DB, `UPDATE narrations SET status = 'queued' WHERE status = 'running'`)
}

// Sweep removes the files without a narration: of deleted books and replaced narrations.
func (s *Service) Sweep(ctx context.Context) {
	entries, err := os.ReadDir(s.dir())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.log().Warn("narration: sweeping failed", "err", err)
		}
		return
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".mp3")
		id, err := strconv.ParseInt(name, 10, 64)
		if !ok || err != nil {
			continue
		}
		// An id is never used again, so a narration that is gone stays gone.
		var found bool
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM narrations WHERE id = ?)`, id).Scan(&found); err != nil {
			return
		}
		if !found {
			s.remove(id)
		}
	}
}
