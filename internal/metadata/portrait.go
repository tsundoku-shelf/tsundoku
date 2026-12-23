package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Author portraits. A portrait found in the author folder (the scanner reads it) or uploaded by a librarian always
// wins; otherwise providers that implement PortraitProvider are asked, one after the other, until one has a picture of
// the author: Wikidata/Wikimedia Commons first, then the ones of the library's media type in their order of priority.
// The lookups run in one background worker and never block a page load. A lookup is remembered (image_checked_at),
// so an author nobody has a picture of is not asked about again at every refresh.

// AuthorQuery is what we know about an author.
type AuthorQuery struct {
	Name string
	// IDs are the <uniqueid> entries of author.nfo by lower-case type ("wikidata", "openlibrary" ...).
	IDs      map[string]string
	BornYear int // 0 if unknown
	Media    []MediaType
}

// Portrait is a picture of an author a provider offers.
type Portrait struct {
	// URL is an image of a reasonable size (a scaled thumbnail where the provider can make one).
	URL string
	// ExternalID is the author's entry at the provider (Wikidata Q-id, Open Library OL...A, AniList staff id).
	ExternalID string
}

// PortraitProvider is implemented by providers that know pictures of authors. It returns ErrNotFound when there is none,
// and must not guess: an ambiguous name is "none".
type PortraitProvider interface {
	FindPortrait(ctx context.Context, q AuthorQuery) (*Portrait, error)
}

// FoldName makes the names of people comparable for portrait lookups: lower case, no accents or punctuation, one
// space between words. It decides whether an entry of a provider is the author (a wrong face is worse than none),
// so it is stricter than the folding of titles.
func FoldName(s string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			sb.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

// Portrait lookups are remembered for this long before a library refresh asks again.
const portraitRecheck = 30 * 24 * time.Hour

// Portrait sources that are never replaced by a lookup.
func portraitFixed(source string) bool { return source == "local" || source == "upload" }

type portraitJob struct{ force bool }

// portraitQueue is the list of authors waiting for a lookup.
type portraitQueue struct {
	mu      sync.Mutex
	pending map[int64]portraitJob
	order   []int64
	wake    chan struct{}
}

func (q *portraitQueue) add(id int64, force bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = map[int64]portraitJob{}
		q.wake = make(chan struct{}, 1)
	}
	if j, ok := q.pending[id]; ok {
		q.pending[id] = portraitJob{force: j.force || force}
		return
	}
	q.pending[id] = portraitJob{force: force}
	q.order = append(q.order, id)
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *portraitQueue) next() (int64, portraitJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		return 0, portraitJob{}, false
	}
	id := q.order[0]
	q.order = q.order[1:]
	j := q.pending[id]
	delete(q.pending, id)
	return id, j, true
}

func (q *portraitQueue) channel() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.wake == nil {
		q.pending = map[int64]portraitJob{}
		q.wake = make(chan struct{}, 1)
	}
	return q.wake
}

// QueuePortrait asks for a lookup of the portrait of an author in the background. Without force, authors with a
// portrait or a recent lookup are left alone by the worker.
func (s *Service) QueuePortrait(authorID int64, force bool) { s.portraits.add(authorID, force) }

// portraitWorker runs the lookups, one at a time (the providers are rate limited anyway).
func (s *Service) portraitWorker(ctx context.Context) {
	wake := s.portraits.channel()
	for ctx.Err() == nil {
		id, job, ok := s.portraits.next()
		if !ok {
			select {
			case <-ctx.Done():
			case <-wake:
			}
			continue
		}
		if err := s.LookupPortrait(ctx, id, job.force); err != nil && ctx.Err() == nil {
			s.log().Warn("metadata: author portrait lookup failed", "author", id, "err", err)
			// A temporary failure (rate limit, network) is tried again later by the next refresh.
		}
	}
}

// QueueLibraryPortraits queues the authors of a library that have no portrait and was not looked up recently
// (with force: not looked up within the last day). It returns the number of authors queued.
func (s *Service) QueueLibraryPortraits(ctx context.Context, libID int64, force bool) (int, error) {
	// A refresh asks about authors that were looked up a while ago; "a while" is shorter than for the automatic ones.
	recheck := portraitRecheck
	if force {
		recheck = 24 * time.Hour
	}
	q := `
		SELECT DISTINCT a.id FROM authors a JOIN book_authors ba ON ba.author_id = a.id JOIN books b ON b.id = ba.book_id
		WHERE b.library_id = ? AND a.image_source = '' AND a.image_locked = 0
		  AND (a.image_checked_at IS NULL OR a.image_checked_at < ?)`
	args := []any{libID, s.now().Add(-recheck).UTC().Format("2006-01-02 15:04:05")}
	rows, err := s.DB.QueryContext(ctx, q, args...)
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
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		s.portraits.add(id, false)
	}
	return len(ids), nil
}

// ErrPortraitFixed means the author has a portrait from a local file or an upload, which a lookup does not replace.
var ErrPortraitFixed = errors.New("the portrait comes from a file or an upload")

// LookupPortrait asks the providers for a portrait of the author and stores the first one found. It does nothing for
// authors whose portrait is fixed (local file, upload) or removed by a librarian. Without force it also skips authors
// that have a portrait from a provider already.
func (s *Service) LookupPortrait(ctx context.Context, authorID int64, force bool) error {
	var name, source string
	var born, ids sql.NullString
	var locked bool
	err := s.DB.QueryRowContext(ctx, `SELECT name, born, image_source, image_locked, external_ids FROM authors WHERE id = ?`, authorID).
		Scan(&name, &born, &source, &locked, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if portraitFixed(source) || locked || (source != "" && !force) {
		return nil
	}
	q := AuthorQuery{Name: name, IDs: map[string]string{}}
	if ids.Valid {
		_ = json.Unmarshal([]byte(ids.String), &q.IDs)
	}
	if len(born.String) >= 4 {
		_, _ = fmt.Sscanf(born.String[:4], "%d", &q.BornYear)
	}
	kinds, err := s.authorMedia(ctx, authorID)
	if err != nil {
		return err
	}
	q.Media = kinds

	var actives []Active
	for _, mt := range kinds {
		list, err := s.Registry.Active(ctx, mt)
		if err != nil {
			return err
		}
		for _, a := range list {
			a.Provider = unwrap(a.Provider)
			if _, ok := a.Provider.(PortraitProvider); ok && !slices.ContainsFunc(actives, func(x Active) bool { return x.Info.ID == a.Info.ID }) {
				actives = append(actives, a)
			}
		}
	}
	// Wikidata first: its pictures are portraits of the person; the others are what a book or comic database has.
	slices.SortStableFunc(actives, func(a, b Active) int { return portraitRank(a.Info.ID) - portraitRank(b.Info.ID) })

	for _, a := range actives {
		hit, err := a.Provider.(PortraitProvider).FindPortrait(ctx, q)
		if errors.Is(err, ErrNotFound) || (err == nil && (hit == nil || hit.URL == "")) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil || IsTemporary(err) {
				return err
			}
			s.log().Warn("metadata: portrait lookup", "provider", a.Info.ID, "author", name, "err", err)
			continue
		}
		s.images.init(s)
		data, err := s.images.fetch(ctx, a.Provider, hit.URL)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil || IsTemporary(err) {
				return err
			}
			s.log().Warn("metadata: portrait download", "provider", a.Info.ID, "author", name, "err", err)
			continue
		}
		_, hash, err := library.StoreAuthorPortrait(s.DataDir, authorID, data)
		if err != nil {
			s.log().Warn("metadata: unusable portrait", "provider", a.Info.ID, "author", name, "err", err)
			continue
		}
		// Not over a local file or an upload that arrived while we were looking.
		res, err := s.DB.ExecContext(ctx, `UPDATE authors SET image_source = ?, image_hash = ?, image_version = ?,
			image_url = ?, image_ref = ?, image_checked_at = datetime('now') WHERE id = ? AND image_source NOT IN ('local', 'upload') AND image_locked = 0`,
			a.Info.ID, hash, s.now().Unix(), hit.URL, hit.ExternalID, authorID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		s.log().Info("metadata: author portrait found", "author", name, "provider", a.Info.ID)
		s.QueuePortraitWriteback(ctx, authorID)
		return nil
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE authors SET image_checked_at = datetime('now') WHERE id = ?`, authorID)
	return err
}

func portraitRank(id string) int {
	if id == "wikipedia" {
		return 0
	}
	return 1
}

// authorMedia lists the media types of the libraries the author has works in.
func (s *Service) authorMedia(ctx context.Context, authorID int64) ([]MediaType, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT l.kind FROM libraries l JOIN books b ON b.library_id = l.id JOIN book_authors ba ON ba.book_id = b.id WHERE ba.author_id = ?
		UNION SELECT l.kind FROM libraries l JOIN series s ON s.library_id = l.id WHERE s.author_id = ?
		UNION SELECT l.kind FROM libraries l JOIN series s ON s.library_id = l.id JOIN series_authors sa ON sa.series_id = s.id WHERE sa.author_id = ?`,
		authorID, authorID, authorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaType
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		if m := MediaType(k); m.Valid() {
			out = append(out, m)
		}
	}
	slices.Sort(out)
	return out, rows.Err()
}

// QueuePortraitWriteback has the portrait written into the author folders of managed book libraries (as author.jpg),
// the way author.nfo is: through the write-back of a series of the author, which keeps the files of its folder up to date.
func (s *Service) QueuePortraitWriteback(ctx context.Context, authorID int64) {
	if s.Writeback == nil {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT DISTINCT s.id FROM series s JOIN libraries l ON l.id = s.library_id
		WHERE l.mode = 'managed' AND l.writeback = 1 AND l.kind = 'book' AND s.folder IS NOT NULL
		  AND (s.author_id = ? OR s.id IN (SELECT b.series_id FROM book_authors ba JOIN books b ON b.id = ba.book_id
		                                   WHERE ba.author_id = ? AND b.series_id IS NOT NULL))
		LIMIT 20`, authorID, authorID)
	if err != nil {
		s.log().Warn("metadata: portrait write-back", "author", authorID, "err", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			s.log().Warn("metadata: portrait write-back", "author", authorID, "err", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.log().Warn("metadata: portrait write-back", "author", authorID, "err", err)
		return
	}
	for _, id := range ids {
		if err := s.QueueWriteback(ctx, Target{Type: TargetSeries, ID: id}); err != nil {
			s.log().Warn("metadata: queue portrait write-back", "series", id, "err", err)
		}
	}
}

// QueueAuthorWriteback has the files that carry the name of an author written again after the author was renamed or
// merged: the series of managed libraries with write-back switched on (series.nfo, author.nfo and, through the series, the
// books in it) and their volumes without a series. Other libraries are never touched; the database holds the change.
// It does not move or rename anything: "Organise" does that.
func (s *Service) QueueAuthorWriteback(ctx context.Context, authorID int64) {
	if s.Writeback == nil {
		return
	}
	var targets []Target
	for _, q := range []struct {
		typ TargetType
		sql string
	}{
		{TargetSeries, `SELECT s.id FROM series s JOIN libraries l ON l.id = s.library_id
			WHERE l.mode = 'managed' AND l.writeback = 1 AND s.folder IS NOT NULL
			  AND (s.author_id = ?1 OR s.id IN (SELECT series_id FROM series_authors WHERE author_id = ?1)
			       OR s.id IN (SELECT b.series_id FROM book_authors ba JOIN books b ON b.id = ba.book_id
			                   WHERE ba.author_id = ?1 AND b.series_id IS NOT NULL))`},
		{TargetBook, `SELECT b.id FROM books b JOIN libraries l ON l.id = b.library_id
			WHERE l.mode = 'managed' AND l.writeback = 1 AND b.series_id IS NULL
			  AND b.id IN (SELECT book_id FROM book_authors WHERE author_id = ?1)`},
	} {
		rows, err := s.DB.QueryContext(ctx, q.sql, authorID)
		if err != nil {
			s.log().Warn("metadata: author write-back", "author", authorID, "err", err)
			return
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				s.log().Warn("metadata: author write-back", "author", authorID, "err", err)
				return
			}
			targets = append(targets, Target{Type: q.typ, ID: id})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			s.log().Warn("metadata: author write-back", "author", authorID, "err", err)
			return
		}
	}
	for _, t := range targets {
		if err := s.QueueWriteback(ctx, t); err != nil {
			s.log().Warn("metadata: queue author write-back", "target", t, "err", err)
		}
	}
}

// unwrap returns the provider behind the wrappers the registry puts around it (series search through books).
func unwrap(p Provider) Provider {
	for {
		u, ok := p.(interface{ Unwrap() Provider })
		if !ok {
			return p
		}
		p = u.Unwrap()
	}
}
