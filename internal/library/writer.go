package library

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
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
)

// batchSize is the number of files written per transaction. Large enough to make inserts fast,
// small enough that readers (the web UI) are not blocked for long.
const batchSize = 200

// seriesChunk is the number of series whose series.nfo and cover are applied per transaction (each one
// touches the file system).
const seriesChunk = 50

// writeAttempts is how often a batch is tried when another writer keeps the database locked.
const writeAttempts = 8

// writer applies scan results to the database. It is used from a single goroutine.
//
// A transaction lives only while a batch that is already in memory is written: never while files are
// read, because a write transaction holds the database's single write lock and busy_timeout (5 s) is all
// the other writers (scans of other libraries, metadata jobs, the UI) get to wait for it.
type writer struct {
	s          *Scanner
	lib        Library
	authorDirs map[string]string // author folder (relative) -> library folder it was found in
	tx         *sql.Tx           // the open transaction, only inside run

	authorIDs map[string]int64 // name -> id
	seriesIDs map[string]int64 // scan_key -> id
	names     *seriesIndex     // series of the library by name; loaded on first use, only valid inside tx
}

// isBusy reports whether err is SQLite telling that another connection holds the lock.
func isBusy(err error) bool {
	if err == nil {
		return false
	}
	m := err.Error()
	return strings.Contains(m, "SQLITE_BUSY") || strings.Contains(m, "SQLITE_LOCKED") || strings.Contains(m, "database is locked")
}

// run executes fn in one transaction. Scans of all libraries take turns for the write lock (writeMu), so
// they do not use up each other's busy_timeout; if the database is still locked by someone else
// (SQLITE_BUSY), the whole transaction is rolled back and tried again. fn must therefore be repeatable.
func (w *writer) run(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 0; ; attempt++ {
		err = w.runOnce(ctx, fn)
		if err == nil || !isBusy(err) || attempt+1 >= writeAttempts {
			return err
		}
		w.s.log().Warn("scan: database busy, trying the batch again", "library", w.lib.ID, "attempt", attempt+1, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
		}
	}
}

func (w *writer) runOnce(ctx context.Context, fn func() error) error {
	w.s.writeMu.Lock()
	defer w.s.writeMu.Unlock()
	start := time.Now()
	tx, err := w.s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	w.tx = tx
	w.names = nil
	defer func() { w.tx, w.names = nil, nil }()
	if err := fn(); err != nil {
		tx.Rollback()
		// IDs handed out inside the rolled back transaction do not exist.
		clear(w.authorIDs)
		clear(w.seriesIDs)
		return err
	}
	if err := tx.Commit(); err != nil {
		tx.Rollback()
		clear(w.authorIDs)
		clear(w.seriesIDs)
		return err
	}
	// Leave the database free for half as long as it was held, before the next scan takes the turn (writeMu is
	// still ours). Otherwise scans of several libraries pass the write lock on to each other without a gap
	// and every other writer, which only polls for it (busy_timeout), starves until the scans are done.
	if pause := min(time.Since(start)/2, 150*time.Millisecond); pause > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

func nullStr(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func (w *writer) authorID(ctx context.Context, name string) (int64, error) {
	if id, ok := w.authorIDs[name]; ok {
		return id, nil
	}
	id, err := FindOrCreateAuthor(ctx, w.tx, name)
	if err != nil {
		return 0, err
	}
	w.authorIDs[name] = id
	return id, nil
}

// seriesFor finds or creates the series of an item; it returns 0 for books without a series.
//
// The series folder decides which series a file belongs to; the series named in the embedded
// metadata is only used for files that do not sit in a series folder. A series with the scan key of
// the file always wins. Before a new one is made, a folder adopts a series of the same name that has
// no folder, and a file without a series folder joins a series of the same name (see series.go).
func (w *writer) seriesFor(ctx context.Context, it *item) (int64, error) {
	var key, title, folder string
	year := it.pi.SeriesYear
	switch {
	case it.pi.SeriesDir != "":
		key, title = it.pi.SeriesDir, it.pi.Series
		folder = filepath.Join(it.root, filepath.FromSlash(it.pi.SeriesDir))
	case it.meta.Series != "" && !it.seriesIsAuthor():
		title = it.meta.Series
		key = "meta:" + it.pi.Author + "/" + strings.ToLower(title)
	case w.lib.Kind != KindBook && it.pi.Series != "":
		title = it.pi.Series
		key = "file:" + strings.ToLower(title)
	default:
		return 0, nil
	}
	if id, ok := w.seriesIDs[key]; ok {
		return id, nil
	}

	var existing int64
	err := w.tx.QueryRowContext(ctx, `SELECT id FROM series WHERE library_id = ? AND scan_key = ?`, w.lib.ID, key).Scan(&existing)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return 0, err
	}
	if isNew {
		var id int64
		if it.pi.SeriesDir != "" {
			id, err = w.adoptSeries(ctx, it, key, title, folder)
		} else {
			id, err = w.joinSeries(ctx, it, title)
		}
		if err != nil {
			return 0, err
		}
		if id != 0 {
			w.seriesIDs[key] = id
			return id, nil
		}
	}

	var authorID any
	var author int64
	if it.pi.Author != "" {
		id, err := w.authorID(ctx, it.pi.Author)
		if err != nil {
			return 0, err
		}
		authorID, author = id, id
	}
	publisher := it.pi.Publisher
	if publisher == "" {
		publisher = it.meta.Publisher
	}
	var direction any
	if it.meta.RightToLeft {
		direction = "rtl"
	}

	var id int64
	err = w.tx.QueryRowContext(ctx, `
		INSERT INTO series (id, library_id, scan_key, folder, title, sort_title, author_id, year, publisher,
		                    language, reading_direction)
		VALUES (`+db.NextSeriesID+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (library_id, scan_key) DO UPDATE SET
			author_id         = COALESCE(series.author_id, excluded.author_id),
			year              = COALESCE(series.year, excluded.year),
			publisher         = COALESCE(series.publisher, excluded.publisher),
			language          = COALESCE(series.language, excluded.language),
			reading_direction = COALESCE(series.reading_direction, excluded.reading_direction)
		RETURNING id`,
		w.lib.ID, key, nullStr(folder), title, sortTitle(title), authorID, nullInt(year),
		nullStr(publisher), nullStr(it.meta.Language), direction,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	if isNew && w.names != nil {
		w.names.add(&seriesRef{id: id, key: key, folder: folder, title: title, authorID: author, author: it.pi.Author, year: year})
	}
	w.seriesIDs[key] = id
	return id, nil
}

// seriesIsAuthor reports whether the embedded series is just the name of an author of the book.
func (it *item) seriesIsAuthor() bool {
	names := []string{it.pi.Author}
	for _, p := range it.meta.Authors {
		names = append(names, p.Name)
	}
	return IsAnyAuthorName(it.meta.Series, names)
}

// store inserts or updates the book row of a scanned file.
func (w *writer) store(ctx context.Context, it item) (int64, error) {
	if it.ownWrite && it.bookID != 0 {
		// The file holds what Tsundoku wrote into it: values, origins, people and cover in the database
		// are the truth (and may be newer than the file). Only the file's own data is taken over.
		_, err := w.tx.ExecContext(ctx, `
			UPDATE books SET size_bytes = ?, mtime = ?, file_hash = COALESCE(?, file_hash), scan_error = NULL
			WHERE id = ?`, it.size, it.mtime, nullStr(it.hash), it.bookID)
		return it.bookID, err
	}
	// A person chose the series (or none) and the number of this book: that stays, whatever the file says.
	var pinned bool
	var pinnedSeries sql.NullInt64
	var pinnedNumber sql.NullFloat64
	if it.bookID != 0 {
		if err := w.tx.QueryRowContext(ctx, `SELECT series_manual, series_id, number FROM books WHERE id = ?`, it.bookID).
			Scan(&pinned, &pinnedSeries, &pinnedNumber); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	var series any
	if pinned {
		if pinnedSeries.Valid {
			series = pinnedSeries.Int64
		}
	} else {
		seriesID, err := w.seriesFor(ctx, &it)
		if err != nil {
			return 0, err
		}
		if seriesID != 0 {
			series = seriesID
		}
	}
	var err error

	m := it.meta
	title := m.Title
	if title == "" {
		title = it.pi.Title
	}
	if title == "" {
		title = Stem(filepath.Base(it.path))
	}
	number := m.Number
	if number == nil {
		number = it.pi.Number
	} else if it.pi.NumberExplicit && it.pi.Number != nil && *number != *it.pi.Number {
		w.s.log().Info("scan: embedded number disagrees with the file name, using the file name",
			"path", it.path, "embedded", *number, "file_name", *it.pi.Number)
		number = it.pi.Number
	}
	if pinned {
		number = nil
		if pinnedNumber.Valid {
			n := pinnedNumber.Float64
			number = &n
		}
	}
	year := m.Year
	if year == 0 {
		year = it.pi.Year
	}
	pages, pagesSource := PageColumns(m, it.err)
	var scanErr any
	if it.err != nil {
		scanErr = it.err.Error()
	}
	hasCover := 0
	if it.thumb != nil {
		hasCover = 1
	}
	format := string(it.format)

	if it.bookID == 0 {
		err = w.tx.QueryRowContext(ctx, `
			INSERT INTO books (id, library_id, series_id, path, format, title, number, page_count, page_count_source,
			                   size_bytes, file_hash, mtime, summary, year, release_date, publisher, language, isbn,
			                   age_rating, has_cover, scan_error)
			VALUES (`+db.NextBookID+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			RETURNING id`,
			w.lib.ID, series, it.path, format, title, number, pages, pagesSource, it.size,
			nullStr(it.hash), it.mtime, nullStr(m.Summary), nullInt(year), nullStr(m.ReleaseDate),
			nullStr(m.Publisher), nullStr(m.Language), nullStr(m.ISBN), nullStr(m.AgeRating),
			hasCover, scanErr,
		).Scan(&it.bookID)
	} else {
		_, err = w.tx.ExecContext(ctx, `
			UPDATE books SET series_id = ?, path = ?, format = ?, title = ?, number = ?, page_count = ?,
			       page_count_source = ?, size_bytes = ?, file_hash = ?, mtime = ?, summary = ?, year = ?, release_date = ?,
			       publisher = ?, language = ?, isbn = ?, age_rating = ?, has_cover = ?, scan_error = ?,
			       cover_url = NULL, metadata_refreshed_at = NULL, updated_at = datetime('now'),
			       writeback_fp = NULL, writeback_spec = NULL, duplicate_cover = NULL
			WHERE id = ?`,
			series, it.path, format, title, number, pages, pagesSource, it.size,
			nullStr(it.hash), it.mtime, nullStr(m.Summary), nullInt(year), nullStr(m.ReleaseDate),
			nullStr(m.Publisher), nullStr(m.Language), nullStr(m.ISBN), nullStr(m.AgeRating),
			hasCover, scanErr, it.bookID,
		)
	}
	if err != nil {
		return 0, err
	}

	if it.bookID != 0 {
		// The file's values replaced everything a metadata provider had written for this volume.
		if _, err := w.tx.ExecContext(ctx, `DELETE FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ?`, it.bookID); err != nil {
			return 0, err
		}
		if pinned && pinnedNumber.Valid {
			if _, err := w.tx.ExecContext(ctx, `
				INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('book', ?, 'number', '', 'manual')`,
				it.bookID); err != nil {
				return 0, err
			}
		}
	}

	// Creators: embedded metadata first, else the author folder.
	people := m.Authors
	if len(people) == 0 && it.pi.Author != "" {
		people = []media.Person{{Name: it.pi.Author, Role: "author"}}
	}
	if _, err := w.tx.ExecContext(ctx, `DELETE FROM book_authors WHERE book_id = ?`, it.bookID); err != nil {
		return 0, err
	}
	for _, p := range people {
		aid, err := w.authorID(ctx, p.Name)
		if err != nil {
			return 0, err
		}
		if _, err := w.tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO book_authors (book_id, author_id, role) VALUES (?, ?, ?)`,
			it.bookID, aid, p.Role); err != nil {
			return 0, err
		}
	}

	cover := BookCoverPath(w.s.DataDir, it.bookID)
	os.Remove(BookOriginalCoverPath(w.s.DataDir, it.bookID)) // the file's cover replaces any other
	if it.thumb != nil {
		if err := media.WriteFileAtomic(cover, it.thumb); err != nil {
			return 0, fmt.Errorf("write thumbnail: %w", err)
		}
		if _, err := w.tx.ExecContext(ctx, `UPDATE books SET cover_color = ? WHERE id = ?`, it.color, it.bookID); err != nil {
			return 0, err
		}
	} else {
		if _, err := w.tx.ExecContext(ctx, `UPDATE books SET cover_color = '' WHERE id = ?`, it.bookID); err != nil {
			return 0, err
		}
		os.Remove(cover)
	}
	return it.bookID, nil
}

// removeOrphans deletes series without books in this library and authors nobody references. Wanted series
// (see wanted.go) stay; one that has books now is a series like every other from here on.
func (w *writer) removeOrphans(ctx context.Context) error {
	if _, err := w.tx.ExecContext(ctx, `UPDATE series SET wanted = 0 WHERE library_id = ? AND wanted <> 0
		AND EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, w.lib.ID); err != nil {
		return err
	}
	rows, err := w.tx.QueryContext(ctx, `
		DELETE FROM series WHERE library_id = ?
		  AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)
		  AND NOT `+keptWanted+`
		RETURNING id`, w.lib.ID)
	if err != nil {
		return err
	}
	var gone []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		gone = append(gone, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range gone {
		os.Remove(SeriesCoverPath(w.s.DataDir, id))
		os.Remove(SeriesBannerPath(w.s.DataDir, id))
	}
	_, err = w.tx.ExecContext(ctx, OrphanAuthorsSQL)
	return err
}

var seriesCoverNames = []string{
	"cover.jpg", "cover.jpeg", "cover.png", "cover.webp",
	"folder.jpg", "folder.png", "poster.jpg", "poster.png",
}

// seriesBannerNames are the file names of a series picture in the series folder, in order of preference.
var seriesBannerNames = func() []string {
	var out []string
	for _, n := range []string{"banner", "fanart", "background"} {
		for _, e := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			out = append(out, n+e)
		}
	}
	return out
}()

// FindSeriesBanner returns the series picture in a series folder (banner.*, fanart.*, background.*; jpg, png or
// webp) and its modification time, or "" if there is none.
func FindSeriesBanner(folder string) (string, int64) {
	for _, n := range seriesBannerNames {
		if st, err := os.Stat(filepath.Join(folder, n)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(folder, n), st.ModTime().UnixNano()
		}
	}
	return "", 0
}

// bannerState is what the database knows about a series picture.
type bannerState struct {
	source string // '' (none), "file" or a provider id
	mtime  int64
}

// applySeriesBanner stores the picture from the series folder as the series' banner, or drops a picture that came
// from a file which is gone. An upload stays; a picture from a provider or one made from a cover is replaced.
func (w *writer) applySeriesBanner(ctx context.Context, id int64, folder string, st bannerState, force bool) error {
	return applyBannerFile(ctx, w.tx, w.s.DataDir, w.s.log(), id, folder, st, force)
}

func applyBannerFile(ctx context.Context, db bannerDB, dataDir string, log *slog.Logger, id int64, folder string, st bannerState, force bool) error {
	if st.source == BannerUpload {
		return nil
	}
	file, mt := FindSeriesBanner(folder)
	dst := SeriesBannerPath(dataDir, id)
	switch {
	case file != "":
		if !force && st.source == "file" && st.mtime == mt {
			return nil
		}
		data, err := os.ReadFile(file)
		if err == nil {
			var thumb []byte
			if thumb, err = media.ThumbnailAt(data, BannerWidth); err == nil {
				err = media.WriteFileAtomic(dst, thumb)
			}
		}
		if err != nil {
			log.Warn("scan: unusable series picture", "path", file, "err", err)
			return nil
		}
		_, err = db.ExecContext(ctx, `UPDATE series SET banner_source = 'file', banner_mtime = ?, banner_url = NULL,
			banner_version = ? WHERE id = ?`, mt, bannerVersion(), id)
		return err
	case st.source == "file":
		os.Remove(dst)
		_, err := db.ExecContext(ctx, `UPDATE series SET banner_source = '', banner_mtime = NULL, banner_url = NULL,
			banner_version = 0 WHERE id = ?`, id)
		return err
	}
	return nil
}

// generateBanners makes pictures from the covers of manga and comic series that have none.
func (w *writer) generateBanners(ctx context.Context) error {
	if w.lib.Kind != KindManga && w.lib.Kind != KindComic {
		return nil
	}
	_, err := generateBanners(ctx, w.s.DB, w.s.DataDir, w.lib.ID, w.s.log(), func(fn func(bannerDB) error) error {
		return w.run(ctx, func() error { return fn(w.tx) })
	})
	return err
}

// focusBanners works out the focal point of new or changed series pictures of the library (file pictures and made ones).
func (w *writer) focusBanners(ctx context.Context) error {
	_, err := refreshBannerFocus(ctx, w.s.DB, w.s.DataDir, 0, w.lib.ID, w.s.log(), func(fn func(bannerDB) error) error {
		return w.run(ctx, func() error { return fn(w.tx) })
	})
	return err
}

// applySeriesNFOs reads series.nfo and cover images of series folders that changed since the
// last scan. With inScope set, only the folders it accepts are looked at.
func (w *writer) applySeriesNFOs(ctx context.Context, force bool, inScope func(folder string) bool) error {
	type row struct {
		id                   int64
		key, folder          string
		nfoMtime, coverMtime int64
		nfoHash              string
		banner               bannerState
	}
	rows, err := w.s.DB.QueryContext(ctx, `
		SELECT id, scan_key, folder, COALESCE(nfo_mtime, 0), COALESCE(cover_mtime, 0), COALESCE(nfo_hash, ''),
		       banner_source, COALESCE(banner_mtime, 0)
		FROM series WHERE library_id = ? AND folder IS NOT NULL`, w.lib.ID)
	if err != nil {
		return err
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.key, &r.folder, &r.nfoMtime, &r.coverMtime, &r.nfoHash, &r.banner.source, &r.banner.mtime); err != nil {
			rows.Close()
			return err
		}
		if inScope == nil || inScope(r.folder) {
			list = append(list, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// In small transactions: every series touches the file system.
	for len(list) > 0 {
		chunk := list[:min(len(list), seriesChunk)]
		list = list[len(chunk):]
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.run(ctx, func() error {
			for _, r := range chunk {
				if err := w.applySeriesNFOOf(ctx, r.id, r.key, r.folder, r.nfoMtime, r.coverMtime, r.nfoHash, r.banner, force); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// applySeriesNFOOf applies series.nfo and the cover image of one series folder (inside a transaction).
func (w *writer) applySeriesNFOOf(ctx context.Context, id int64, key, folder string, nfoMtime, coverMtime int64, nfoHash string, banner bannerState, force bool) error {
	r := struct {
		id                   int64
		key, folder          string
		nfoMtime, coverMtime int64
		nfoHash              string
	}{id, key, folder, nfoMtime, coverMtime, nfoHash}
	{
		// series.nfo
		var mt int64
		if st, err := os.Stat(filepath.Join(r.folder, nfo.SeriesFile)); err == nil {
			mt = st.ModTime().UnixNano()
		}
		if force || mt != r.nfoMtime {
			if err := w.applySeriesNFO(ctx, r.id, r.folder, mt, r.nfoHash); err != nil {
				if isBusy(err) || ctx.Err() != nil {
					return err
				}
				w.s.log().Warn("scan: invalid series.nfo", "folder", r.folder, "err", err)
			}
		}

		// cover.jpg & co.
		var coverFile string
		var cmt int64
		for _, n := range seriesCoverNames {
			if st, err := os.Stat(filepath.Join(r.folder, n)); err == nil && st.Mode().IsRegular() {
				coverFile, cmt = filepath.Join(r.folder, n), st.ModTime().UnixNano()
				break
			}
		}
		if err := w.applySeriesBanner(ctx, r.id, r.folder, banner, force); err != nil {
			return err
		}
		if !force && cmt == r.coverMtime {
			return nil
		}
		dst := SeriesCoverPath(w.s.DataDir, r.id)
		var stored any
		if coverFile != "" {
			data, err := os.ReadFile(coverFile)
			if err == nil {
				err = media.WriteThumbnail(data, dst)
			}
			if err != nil {
				w.s.log().Warn("scan: unusable series cover", "path", coverFile, "err", err)
			} else {
				stored = cmt
			}
		}
		if stored == nil && r.coverMtime != 0 {
			// The folder's cover.jpg is gone. (Without one before, dst may be a provider's cover.)
			os.Remove(dst)
		}
		if _, err := w.tx.ExecContext(ctx, `UPDATE series SET cover_mtime = ? WHERE id = ?`, stored, r.id); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) applySeriesNFO(ctx context.Context, id int64, folder string, mtime int64, ownHash string) error {
	if mtime == 0 {
		// series.nfo was removed: fall back to the folder name.
		title, year := splitYear(filepath.Base(folder))
		_, err := w.tx.ExecContext(ctx,
			`UPDATE series SET title = ?, sort_title = ?, year = COALESCE(?, year), nfo_mtime = NULL, nfo_hash = NULL WHERE id = ?`,
			title, sortTitle(title), nullInt(year), id)
		return err
	}
	s, raw, err := nfo.ReadSeriesRaw(folder)
	if err != nil || s == nil {
		return err
	}
	if sum := sha1.Sum(raw); ownHash != "" && hex.EncodeToString(sum[:]) == ownHash {
		// Our own write (a touched file, a forced scan): the database already has these values, with
		// their origins. Reading them as NFO values would turn provider values into NFO values.
		_, err := w.tx.ExecContext(ctx, `UPDATE series SET nfo_mtime = ? WHERE id = ?`, mtime, id)
		return err
	}
	title := strings.TrimSpace(s.Title)
	sort := strings.TrimSpace(s.SortTitle)
	if sort == "" && title != "" {
		sort = sortTitle(title)
	}
	var authorID any
	if len(s.Authors) > 0 && strings.TrimSpace(s.Authors[0]) != "" {
		aid, err := w.authorID(ctx, strings.TrimSpace(s.Authors[0]))
		if err != nil {
			return err
		}
		authorID = aid
	}
	// Values from the NFO win; empty NFO fields keep what the files said.
	_, err = w.tx.ExecContext(ctx, `
		UPDATE series SET
			title             = COALESCE(?, title),
			sort_title        = COALESCE(?, sort_title),
			summary           = COALESCE(?, summary),
			status            = COALESCE(?, status),
			year              = COALESCE(?, year),
			publisher         = COALESCE(?, publisher),
			language          = COALESCE(?, language),
			reading_direction = COALESCE(?, reading_direction),
			age_rating        = COALESCE(?, age_rating),
			total_volumes     = COALESCE(?, total_volumes),
			author_id         = COALESCE(?, author_id),
			original_title    = COALESCE(?, original_title),
			metadata_refreshed_at = NULL,
			nfo_hash          = NULL,
			nfo_mtime         = ?
		WHERE id = ?`,
		nullStr(title), nullStr(sort), nullStr(s.Summary), nullStr(s.Status), nullInt(s.Year),
		nullStr(s.Publisher), nullStr(s.Language), nullStr(s.ReadingDirection), nullStr(s.AgeRating),
		nullInt(s.TotalVolumes), authorID, nullStr(s.OriginalTitle), mtime, id)
	if err != nil {
		return err
	}
	// What the NFO sets is no longer a provider's value: metadata providers must not replace it. The
	// rows stay, with kind "nfo", so the UI can tell the NFO from the files and from manual edits.
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"title", title != ""}, {"sort_title", sort != ""}, {"summary", strings.TrimSpace(s.Summary) != ""},
		{"status", strings.TrimSpace(s.Status) != ""}, {"year", s.Year != 0},
		{"publisher", strings.TrimSpace(s.Publisher) != ""}, {"language", strings.TrimSpace(s.Language) != ""},
		{"age_rating", strings.TrimSpace(s.AgeRating) != ""}, {"total_volumes", s.TotalVolumes != 0},
		{"authors", authorID != nil}, {"original_title", strings.TrimSpace(s.OriginalTitle) != ""},
		{"genres", len(s.Genres) > 0}, {"tags", len(s.Tags) > 0},
	} {
		if !f.set {
			continue
		}
		if _, err := w.tx.ExecContext(ctx, `
			INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('series', ?, ?, '', 'nfo')
			ON CONFLICT (target_type, target_id, field) DO UPDATE SET provider = '', kind = 'nfo'`, id, f.name); err != nil {
			return err
		}
	}

	for _, q := range []string{
		`DELETE FROM series_tags WHERE series_id = ?`,
		`DELETE FROM series_provider_ids WHERE series_id = ?`,
		`DELETE FROM series_locked_fields WHERE series_id = ?`,
	} {
		if _, err := w.tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	insert := func(q string, args ...any) error {
		_, err := w.tx.ExecContext(ctx, q, args...)
		return err
	}
	for _, g := range s.Genres {
		if g = strings.TrimSpace(g); g != "" {
			if err := insert(`INSERT OR IGNORE INTO series_tags VALUES (?, 'genre', ?)`, id, g); err != nil {
				return err
			}
		}
	}
	for _, t := range s.Tags {
		if t = strings.TrimSpace(t); t != "" {
			if err := insert(`INSERT OR IGNORE INTO series_tags VALUES (?, 'tag', ?)`, id, t); err != nil {
				return err
			}
		}
	}
	for _, pid := range s.IDs {
		if pid.Type != "" && strings.TrimSpace(pid.Value) != "" {
			if err := insert(`INSERT OR REPLACE INTO series_provider_ids VALUES (?, ?, ?)`,
				id, strings.ToLower(pid.Type), strings.TrimSpace(pid.Value)); err != nil {
				return err
			}
		}
	}
	for _, f := range s.Locked {
		if f = strings.TrimSpace(f); f != "" {
			if err := insert(`INSERT OR IGNORE INTO series_locked_fields VALUES (?, ?)`, id, f); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyAuthorNFOs copies author.nfo data to the author rows. The NFO's <name> already replaced the
// folder name while reading files, so the row is found by that name.
func (w *writer) applyAuthorNFOs(ctx context.Context, nfos map[string]*nfo.Author, force bool) error {
	for dir, a := range nfos {
		if a == nil {
			continue
		}
		name := a.Name
		if name == "" {
			name = dir
		}
		st, err := os.Stat(filepath.Join(w.authorDirs[dir], filepath.FromSlash(dir), nfo.AuthorFile))
		if err != nil {
			continue
		}
		mt := st.ModTime().UnixNano()
		sort := strings.TrimSpace(a.SortName)
		if sort == "" {
			sort = sortName(name)
		}
		// An author that was renamed or merged is found by any of its spellings; its name stays, and so does its sort name if the NFO carries another spelling.
		id, ok, err := ResolveAuthor(ctx, w.tx, name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		q := `UPDATE authors SET sort_name = CASE WHEN name = ? THEN ? ELSE sort_name END, biography = COALESCE(?, biography), born = COALESCE(?, born),
		             died = COALESCE(?, died), website = COALESCE(?, website), nfo_mtime = ?, external_ids = COALESCE(?, external_ids)
		      WHERE id = ?`
		if !force {
			q += ` AND COALESCE(nfo_mtime, 0) <> ?`
		}
		args := []any{name, sort, nullStr(a.Biography), nullStr(a.Born), nullStr(a.Died), nullStr(a.Website), mt, externalIDs(a.IDs), id}
		if !force {
			args = append(args, mt)
		}
		if _, err := w.tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return nil
}

// externalIDs turns the <uniqueid> entries of author.nfo into a JSON object (type -> value), nil if there are none.
func externalIDs(ids []nfo.ProviderID) any {
	m := map[string]string{}
	for _, id := range ids {
		if t, v := strings.ToLower(strings.TrimSpace(id.Type)), strings.TrimSpace(id.Value); t != "" && v != "" {
			m[t] = v
		}
	}
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return string(b)
}
