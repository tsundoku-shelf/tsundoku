package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Sources of a series picture (series.banner_source), best first: an upload from the series editor, a picture file in the
// series folder, a provider (its ID: "anilist", "kitsu"), and last one cut from a cover of the series. A picture is only
// replaced by a better source; the scan and the metadata jobs obey that order.
const (
	BannerFile      = "file"
	BannerUpload    = "upload"
	BannerGenerated = "generated"
)

// Errors of the banner functions that the API answers with 400.
var (
	ErrBannerKind  = errors.New("a picture can only be made from a cover in manga and comic libraries")
	ErrBannerCover = errors.New("the volume has no cover to make a picture from")
)

type bannerDB interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// bannerVersion is the cache buster of a new picture; it differs from the one before even within a second.
func bannerVersion() int64 { return time.Now().UnixMilli() }

// BannerFileName is the picture file that is written into a series folder (manage mode with write-back).
const BannerFileName = "banner.jpg"

// generated is a picture cut from a cover, ready to be stored.
type generated struct {
	id    int64
	key   string // banner_url of the series: the cover it was made from, to notice a changed cover
	data  []byte
	clear bool // the cover is gone: drop the picture
}

// coverFile is the best image of a book's cover: the original resolution where Tsundoku has it, else the thumbnail.
func coverFile(dataDir string, bookID int64) (path string, st os.FileInfo) {
	for _, p := range []string{BookOriginalCoverPath(dataDir, bookID), BookCoverPath(dataDir, bookID)} {
		if s, err := os.Stat(p); err == nil && s.Mode().IsRegular() {
			return p, s
		}
	}
	return "", nil
}

// generatorVersion is part of the key of a generated picture: raising it makes the next scan or startup backfill make
// all generated pictures again (never uploads, files or provider pictures). v2: bands chosen by colour, not edges.
const generatorVersion = "v2"

func coverKey(tag string, st os.FileInfo) string {
	return fmt.Sprintf("gen:%s:%d:%d:%s", tag, st.ModTime().UnixNano(), st.Size(), generatorVersion)
}

// planGenerated works out the picture a series would get from its cover. bookID picks the volume (0: the volume of the
// picture already there if it still has a cover, else the first one with a cover). Without explicit it is the
// scan's automatic mode: it only runs where there is no better picture and stays quiet (nil) when nothing changed.
func planGenerated(ctx context.Context, db bannerDB, dataDir string, id, bookID int64, explicit bool) (*generated, error) {
	var kind, source, key string
	err := db.QueryRowContext(ctx, `SELECT l.kind, s.banner_source, COALESCE(s.banner_url, '') FROM series s
		JOIN libraries l ON l.id = s.library_id WHERE s.id = ?`, id).Scan(&kind, &source, &key)
	if err != nil {
		return nil, err
	}
	if kind != string(KindManga) && kind != string(KindComic) {
		if explicit {
			return nil, ErrBannerKind
		}
		return nil, nil
	}
	if !explicit && source != "" && source != BannerGenerated {
		return nil, nil
	}
	hasCover := func(book int64) bool {
		var n int
		return db.QueryRowContext(ctx, `SELECT COUNT(*) FROM books WHERE id = ? AND series_id = ? AND has_cover = 1`, book, id).Scan(&n) == nil && n > 0
	}
	if bookID == 0 && source == BannerGenerated {
		// The picture keeps the volume it was made from, as long as that volume has a cover.
		if parts := strings.Split(key, ":"); len(parts) >= 4 && parts[0] == "gen" {
			if n, err := strconv.ParseInt(parts[1], 10, 64); err == nil && n > 0 && hasCover(n) {
				bookID = n
			}
		}
	}
	if bookID != 0 && !hasCover(bookID) {
		if explicit {
			return nil, ErrBannerCover
		}
		bookID = 0
	}
	if bookID == 0 {
		err := db.QueryRowContext(ctx, `SELECT id FROM books WHERE series_id = ? AND has_cover = 1
			ORDER BY number IS NULL, number, id LIMIT 1`, id).Scan(&bookID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	var path string
	var st os.FileInfo
	tag := ""
	if bookID != 0 {
		if path, st = coverFile(dataDir, bookID); st != nil {
			tag = strconv.FormatInt(bookID, 10)
		}
	}
	if st == nil { // no volume cover: the cover of the series itself
		if s, err := os.Stat(SeriesCoverPath(dataDir, id)); err == nil && s.Mode().IsRegular() {
			path, st, tag = SeriesCoverPath(dataDir, id), s, "s"
		}
	}
	if st == nil {
		if explicit {
			return nil, ErrBannerCover
		}
		if source == BannerGenerated {
			return &generated{id: id, clear: true}, nil
		}
		return nil, nil
	}
	want := coverKey(tag, st)
	if !explicit && source == BannerGenerated && key == want {
		if _, err := os.Stat(SeriesBannerPath(dataDir, id)); err == nil {
			return nil, nil
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data, err := media.CoverBand(raw, BannerWidth)
	if err != nil {
		return nil, fmt.Errorf("series picture from cover: %w", err)
	}
	return &generated{id: id, key: want, data: data}, nil
}

// applyGenerated stores a planned picture. Automatic ones (not explicit) never replace a picture of a better source,
// also when one arrived since the plan was made.
func applyGenerated(ctx context.Context, db bannerDB, dataDir string, g *generated, explicit bool) error {
	dst := SeriesBannerPath(dataDir, g.id)
	guard := ` AND banner_source IN ('', 'generated')`
	if explicit {
		guard = ""
	}
	if g.clear {
		res, err := db.ExecContext(ctx, `UPDATE series SET banner_source = '', banner_url = NULL, banner_mtime = NULL,
			banner_version = 0 WHERE id = ? AND banner_source = 'generated'`, g.id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			os.Remove(dst)
		}
		return nil
	}
	if explicit {
		if err := media.WriteFileAtomic(dst, g.data); err != nil {
			return err
		}
	}
	res, err := db.ExecContext(ctx, `UPDATE series SET banner_source = 'generated', banner_url = ?, banner_mtime = NULL,
		banner_version = ? WHERE id = ?`+guard, g.key, bannerVersion(), g.id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 && !explicit {
		return media.WriteFileAtomic(dst, g.data)
	}
	return nil
}

// GenerateBanner makes the series picture from the cover of a volume of the series (bookID 0: the first volume with
// a cover) and replaces whatever picture the series has: this is the user's own request.
func GenerateBanner(ctx context.Context, db *sql.DB, dataDir string, seriesID, bookID int64) error {
	g, err := planGenerated(ctx, db, dataDir, seriesID, bookID, true)
	if err != nil {
		return err
	}
	return applyGenerated(ctx, db, dataDir, g, true)
}

// generateBanners makes the pictures of manga and comic series that have none (or a made one that is out of date).
// libraryID 0 means all libraries. write runs fn inside the caller's write transaction (the scanner) or directly.
func generateBanners(ctx context.Context, db bannerDB, dataDir string, libraryID int64, log *slog.Logger, write func(fn func(bannerDB) error) error) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT s.id FROM series s JOIN libraries l ON l.id = s.library_id
		WHERE l.kind IN ('manga', 'comic') AND (? = 0 OR s.library_id = ?) AND s.banner_source IN ('', 'generated')`, libraryID, libraryID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	done := 0
	for len(ids) > 0 {
		chunk := ids[:min(len(ids), 25)]
		ids = ids[len(chunk):]
		var plans []*generated
		for _, id := range chunk {
			if err := ctx.Err(); err != nil {
				return done, err
			}
			g, err := planGenerated(ctx, db, dataDir, id, 0, false)
			if err != nil {
				log.Warn("series picture from cover failed", "series", id, "err", err)
				continue
			}
			if g != nil {
				plans = append(plans, g)
			}
		}
		if len(plans) == 0 {
			continue
		}
		if err := write(func(ex bannerDB) error {
			for _, g := range plans {
				if err := applyGenerated(ctx, ex, dataDir, g, false); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return done, err
		}
		done += len(plans)
	}
	return done, nil
}

// BackfillGeneratedBanners gives manga and comic series that were scanned before series pictures existed one from their
// cover, in the background at startup.
func BackfillGeneratedBanners(ctx context.Context, db *sql.DB, dataDir string) (int, error) {
	return generateBanners(ctx, db, dataDir, 0, slog.Default(), func(fn func(bannerDB) error) error { return fn(db) })
}

// seriesBannerInfo is what the picture functions need to know about a series.
type seriesBannerInfo struct {
	source    string
	mtime     int64
	folder    string
	writeback bool // managed library with write-back: files in the folder may be written
}

func loadBannerInfo(ctx context.Context, db bannerDB, id int64) (seriesBannerInfo, error) {
	var in seriesBannerInfo
	var folder sql.NullString
	var mode string
	var wb bool
	err := db.QueryRowContext(ctx, `SELECT s.banner_source, COALESCE(s.banner_mtime, 0), s.folder, l.mode, l.writeback
		FROM series s JOIN libraries l ON l.id = s.library_id WHERE s.id = ?`, id).Scan(&in.source, &in.mtime, &folder, &mode, &wb)
	if err != nil {
		return in, err
	}
	in.folder = folder.String
	if st, err := os.Stat(in.folder); in.folder != "" && err == nil && st.IsDir() {
		in.writeback = mode == "managed" && wb
	} else {
		in.folder = ""
	}
	return in, nil
}

// SetUploadedBanner stores a picture the user uploaded as the series picture: the best source, never replaced by a scan
// or a metadata job. data is a JPEG already scaled to BannerWidth. In a managed library with write-back it is also written
// as banner.jpg into the series folder; elsewhere it stays inside Tsundoku.
func SetUploadedBanner(ctx context.Context, db bannerDB, dataDir string, seriesID int64, data []byte) error {
	in, err := loadBannerInfo(ctx, db, seriesID)
	if err != nil {
		return err
	}
	if err := media.WriteFileAtomic(SeriesBannerPath(dataDir, seriesID), data); err != nil {
		return err
	}
	var mtime any
	if in.writeback && in.folder != "" {
		p := filepath.Join(in.folder, BannerFileName)
		if err := media.WriteFileAtomic(p, data); err != nil {
			return fmt.Errorf("write %s: %w", BannerFileName, err)
		}
		if st, err := os.Stat(p); err == nil {
			mtime = st.ModTime().UnixNano() // tells our file from one the user put there
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE series SET banner_source = 'upload', banner_url = NULL, banner_mtime = ?,
		banner_version = ? WHERE id = ?`, mtime, bannerVersion(), seriesID)
	return err
}

// RemoveBanner drops the series picture and falls back to the next source right away: a picture file in the series
// folder, else (manga and comic) one cut from a cover, else none. A banner.jpg that Tsundoku itself wrote for an upload
// is removed from the folder; a file the user put there stays (and becomes the picture).
func RemoveBanner(ctx context.Context, db bannerDB, dataDir string, seriesID int64, log *slog.Logger) error {
	in, err := loadBannerInfo(ctx, db, seriesID)
	if err != nil {
		return err
	}
	if in.source == BannerUpload && in.writeback && in.mtime != 0 {
		p := filepath.Join(in.folder, BannerFileName)
		if st, err := os.Stat(p); err == nil && st.ModTime().UnixNano() == in.mtime {
			os.Remove(p)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE series SET banner_source = '', banner_url = NULL, banner_mtime = NULL,
		banner_version = 0 WHERE id = ?`, seriesID); err != nil {
		return err
	}
	os.Remove(SeriesBannerPath(dataDir, seriesID))
	if in.folder != "" {
		if err := applyBannerFile(ctx, db, dataDir, log, seriesID, in.folder, bannerState{}, false); err != nil {
			return err
		}
	}
	g, err := planGenerated(ctx, db, dataDir, seriesID, 0, false)
	if err != nil {
		log.Warn("series picture from cover failed", "series", seriesID, "err", err)
		return nil
	}
	if g != nil {
		return applyGenerated(ctx, db, dataDir, g, false)
	}
	return nil
}

// BannerInfo is what the series editor shows about the picture.
type BannerInfo struct {
	Version int64  `json:"version"`
	Source  string `json:"source"`
	// BookID is the volume the picture was made from (source "generated"); 0 if unknown.
	BookID int64 `json:"book_id"`
	// CanGenerate: a manga or comic series, whose cover can be cut into a picture.
	CanGenerate bool `json:"can_generate"`
	// Writeback: an upload is also written into the series folder.
	Writeback bool `json:"writeback"`
}

// LoadBannerInfo reads BannerInfo of a series.
func LoadBannerInfo(ctx context.Context, db bannerDB, id int64) (BannerInfo, error) {
	var b BannerInfo
	var key, kind string
	err := db.QueryRowContext(ctx, `SELECT s.banner_version, s.banner_source, COALESCE(s.banner_url, ''), l.kind
		FROM series s JOIN libraries l ON l.id = s.library_id WHERE s.id = ?`, id).Scan(&b.Version, &b.Source, &key, &kind)
	if err != nil {
		return b, err
	}
	b.CanGenerate = kind == string(KindManga) || kind == string(KindComic)
	if b.Source == BannerGenerated {
		if parts := strings.Split(key, ":"); len(parts) >= 4 {
			b.BookID, _ = strconv.ParseInt(parts[1], 10, 64)
		}
	}
	if in, err := loadBannerInfo(ctx, db, id); err == nil {
		b.Writeback = in.writeback && in.folder != ""
	}
	return b, nil
}

// RefreshBannerFocus works out the focal point of series pictures that have none yet for their current version (see
// media.FindFocus) and stores it. seriesID narrows it down (0: all series). A picture whose file cannot be read is marked
// as done without a focus, so it is not tried again until it changes. It returns how many it did.
func RefreshBannerFocus(ctx context.Context, db *sql.DB, dataDir string, seriesID int64, log *slog.Logger) (int, error) {
	return refreshBannerFocus(ctx, db, dataDir, seriesID, 0, log, func(fn func(bannerDB) error) error { return fn(db) })
}

// refreshBannerFocus reads and rates the pictures outside of write (the scanner's write transaction), a batch at a time.
func refreshBannerFocus(ctx context.Context, db bannerDB, dataDir string, seriesID, libraryID int64, log *slog.Logger, write func(fn func(bannerDB) error) error) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, banner_version FROM series
		WHERE banner_version != 0 AND banner_focus_version != banner_version AND (? = 0 OR id = ?) AND (? = 0 OR library_id = ?)`,
		seriesID, seriesID, libraryID, libraryID)
	if err != nil {
		return 0, err
	}
	type todo struct {
		id, version  int64
		x, y, aspect any
	}
	var list []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.id, &t.version); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, t)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	done := 0
	for len(list) > 0 {
		chunk := list[:min(len(list), 50)]
		list = list[len(chunk):]
		for i := range chunk {
			if err := ctx.Err(); err != nil {
				return done, err
			}
			t := &chunk[i]
			if data, err := os.ReadFile(SeriesBannerPath(dataDir, t.id)); err == nil {
				if f, err := media.FindFocus(data); err == nil {
					t.x, t.y, t.aspect = f.X, f.Y, f.Aspect
				} else {
					log.Warn("series picture focus failed", "series", t.id, "err", err)
				}
			}
		}
		if err := write(func(ex bannerDB) error {
			for _, t := range chunk {
				// Only if the picture is still the one that was rated.
				if _, err := ex.ExecContext(ctx, `UPDATE series SET banner_focus_x = ?, banner_focus_y = ?, banner_aspect = ?, banner_focus_version = ?
					WHERE id = ? AND banner_version = ?`, t.x, t.y, t.aspect, t.version, t.id, t.version); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return done, err
		}
		done += len(chunk)
	}
	return done, nil
}
