// Package writeback writes the metadata in the database back into the files of managed libraries:
// the OPF of an EPUB, ComicInfo.xml of a CBZ, and series.nfo / author.nfo next to them. Libraries in
// mode "readonly" are never touched, and neither are libraries whose write-back setting is off.
//
// It is called by the metadata job queue (kind "writeback"), after a refresh or a manual edit
// changed something. See docs/metadata.md, "Writing metadata to files".
package writeback

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// specVersion is part of every spec hash; raise it when the way metadata is written changes, so
// files are looked at again.
const specVersion = 2

// ErrGone means the book or series no longer exists.
var ErrGone = errors.New("book or series no longer exists")

// Skipped says nothing was written on purpose: the library is read-only or has write-back switched
// off, the file is DRM protected, the format cannot be rewritten, the file is gone. It is not a
// failure and not worth a retry.
type Skipped struct{ Reason string }

func (s *Skipped) Error() string { return "skipped: " + s.Reason }

// IsSkipped reports whether err is a Skipped.
func IsSkipped(err error) bool {
	var s *Skipped
	return errors.As(err, &s)
}

func skip(format string, args ...any) error { return &Skipped{Reason: fmt.Sprintf(format, args...)} }

// Writer writes metadata into files.
type Writer struct {
	DB      *sql.DB
	DataDir string // thumbnails live in DataDir/covers
	Log     *slog.Logger

	nfoMu sync.Mutex // several series of one author folder share author.nfo
}

func (w *Writer) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

// Outcome of a write.
type Outcome int

const (
	// Unchanged: the file already said what it should; it was not touched.
	Unchanged Outcome = iota
	// Wrote: the file was rewritten.
	Wrote
)

type bookRow struct {
	id                             int64
	path, format, title            string
	number                         sql.NullFloat64
	summary, release, publisher    sql.NullString
	lang, isbn, age, scanErr, spec sql.NullString
	year, pages                    sql.NullInt64
	pagesSource                    sql.NullString
	hasCover                       bool
	size, mtime                    int64
	mode, kind                     string
	enabled                        bool
	seriesID                       sql.NullInt64
	seriesTitle, direction         sql.NullString
	totalVolumes                   sql.NullInt64
	coverOwned                     bool
}

// WriteBook writes the metadata of a book into its file.
func (w *Writer) WriteBook(ctx context.Context, id int64) (Outcome, error) {
	var b bookRow
	err := w.DB.QueryRowContext(ctx, `
		SELECT b.id, b.path, b.format, b.title, b.number, b.summary, b.release_date, b.publisher, b.language,
		       b.isbn, b.age_rating, b.scan_error, b.writeback_spec, b.year, b.page_count, b.page_count_source, b.has_cover,
		       b.size_bytes, COALESCE(b.mtime, 0), l.mode, l.kind, l.writeback,
		       s.id, s.title, s.reading_direction, s.total_volumes,
		       EXISTS (SELECT 1 FROM metadata_field_sources o WHERE o.target_type = 'book' AND o.target_id = b.id
		               AND o.field = 'cover' AND o.kind IN ('manual', 'provider', 'pick'))
		FROM books b JOIN libraries l ON l.id = b.library_id LEFT JOIN series s ON s.id = b.series_id
		WHERE b.id = ?`, id).Scan(&b.id, &b.path, &b.format, &b.title, &b.number, &b.summary, &b.release,
		&b.publisher, &b.lang, &b.isbn, &b.age, &b.scanErr, &b.spec, &b.year, &b.pages, &b.pagesSource, &b.hasCover,
		&b.size, &b.mtime, &b.mode, &b.kind, &b.enabled, &b.seriesID, &b.seriesTitle, &b.direction,
		&b.totalVolumes, &b.coverOwned)
	if errors.Is(err, sql.ErrNoRows) {
		return Unchanged, ErrGone
	}
	if err != nil {
		return Unchanged, err
	}
	switch {
	case b.mode != "managed":
		return Unchanged, skip("the library is read-only")
	case !b.enabled:
		return Unchanged, skip("writing metadata to files is switched off for this library")
	case !media.Format(b.format).Writable():
		return Unchanged, skip("%s files are not modified", b.format)
	case b.scanErr.Valid:
		return Unchanged, skip("the file could not be read by the scanner: %s", b.scanErr.String)
	}
	format := media.Format(b.format)

	emb, err := w.bookEmbed(ctx, &b)
	if err != nil {
		return Unchanged, err
	}
	spec := specHash(emb)
	st, err := os.Stat(b.path)
	if err != nil {
		return Unchanged, skip("the file is not readable: %v", err)
	}
	if !st.Mode().IsRegular() {
		return Unchanged, skip("not a regular file")
	}
	// Nothing changed in the database and nothing in the file since the last look: do not even open it.
	if b.spec.String == spec && st.Size() == b.size && st.ModTime().UnixNano() == b.mtime {
		return Unchanged, nil
	}

	target := b.path
	if real, err := filepath.EvalSymlinks(b.path); err == nil {
		target = real
	}
	prep, err := media.Prepare(target, format, emb)
	if err != nil {
		if media.IsSkip(err) {
			return Unchanged, skip("%s", err.(*media.SkipError).Reason)
		}
		return Unchanged, fmt.Errorf("write %s: %w", b.path, err)
	}
	if prep == nil {
		// The file already says it. Remember that, so the next call is free.
		if err := w.exec(ctx, `UPDATE books SET writeback_spec = ? WHERE id = ?`, spec, id); err != nil {
			return Unchanged, err
		}
		return Unchanged, nil
	}
	committed := false
	defer func() {
		if !committed {
			prep.Discard()
		}
	}()

	// What the scanner will read from the new file, so it can tell our change from somebody else's.
	back, err := media.Read(prep.Temp, format)
	if err != nil {
		return Unchanged, fmt.Errorf("the rewritten file is unreadable (not replaced): %w", err)
	}
	fp := media.Fingerprint(back)
	// Record the fingerprint before the file is replaced: a scan that sees the new file in between
	// already knows it.
	if err := w.exec(ctx, `UPDATE books SET writeback_fp = ? WHERE id = ?`, fp, id); err != nil {
		return Unchanged, err
	}
	// The file must not have changed while we prepared the copy.
	if now, err := os.Stat(target); err != nil || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		return Unchanged, errors.New("the file changed while its metadata was being written; trying again later")
	}
	if err := prep.Commit(); err != nil {
		return Unchanged, err
	}
	committed = true

	hash, _ := library.QuickHash(b.path, prep.Info.Size())
	if err := w.exec(ctx, `
		UPDATE books SET size_bytes = ?, mtime = ?, file_hash = COALESCE(NULLIF(?, ''), file_hash),
		       writeback_spec = ?, writeback_fp = ? WHERE id = ?`,
		prep.Info.Size(), prep.Info.ModTime().UnixNano(), hash, spec, fp, id); err != nil {
		return Wrote, err
	}
	w.log().Info("writeback: file updated", "book", id, "path", b.path)
	return Wrote, nil
}

// exec runs a write, trying again when another writer holds the database (SQLITE_BUSY is returned
// at once in some cases and busy_timeout does not apply).
func (w *Writer) exec(ctx context.Context, q string, args ...any) error {
	for attempt := 0; ; attempt++ {
		_, err := w.DB.ExecContext(ctx, q, args...)
		if err == nil || attempt >= 6 || !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 40 * time.Millisecond):
		}
	}
}

// specHash identifies what we want in a file, cover included.
func specHash(e *media.Embed) string {
	c := *e
	c.Cover = nil
	js, _ := json.Marshal(&c)
	h := sha1.New()
	h.Write([]byte("v" + strconv.Itoa(specVersion) + "\n"))
	h.Write(js)
	cs := sha1.Sum(e.Cover)
	h.Write(cs[:])
	return hex.EncodeToString(h.Sum(nil))
}
