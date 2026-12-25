package metadata

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Localizing the volumes of a series: the volumes that are not in the library should show their title and
// release date in the language of the series (a German series identified through AniList lists English
// volume titles). For each such volume one book search asks the providers that know books of that
// language; the result is kept in series_volume_lookups. See docs/metadata.md.

const (
	// maxVolumeLookups bounds the lookups of one series per run.
	maxVolumeLookups = 30
	// volumeLookupAge is how long a lookup, found or not, is not repeated.
	volumeLookupAge = 30 * 24 * time.Hour

	lookupTimeFormat = "2006-01-02 15:04:05"
)

// languageProviders are providers whose volume data is in that language; their volumes need no lookup.
var languageProviders = map[string][]string{
	"de": {"dnb", "buecherserien"},
}

// lookupOrder puts the providers that are best for a language first.
var lookupOrder = map[string][]string{
	"de": {"dnb", "buecherserien", "googlebooks", "openlibrary"},
}

// needsLocalization tells whether a known volume still has to be looked up in the language lang: it has
// no title, or the provider gave it in another language, or did not say and is not a provider of that
// language.
func needsLocalization(provider, title, volLang, lang string) bool {
	switch {
	case lang == "":
		return false
	case title == "":
		return true
	case volLang != "":
		return volLang != lang
	}
	return !slices.Contains(languageProviders[lang], provider) && GuessLanguage(title) != lang
}

// pickLocalized chooses the candidate for volume number in language lang from the results of a book
// search: its position in the series must be the number, its language the one wanted (or, where the
// provider does not say, its ISBN group), it must belong to the series, and it is no box set or audio edition.
func pickLocalized(cands []Candidate, number float64, lang, seriesTitle string) (Candidate, bool) {
	best, bestScore := Candidate{}, 0
	for _, c := range cands {
		if c.SeriesIndex == nil || *c.SeriesIndex != number || reJunkVolume.MatchString(c.Title) {
			continue
		}
		if strings.Contains(strings.ToLower(c.Format), "audio") {
			continue
		}
		score := 1
		if cl := LanguageCode(c.Language); cl != "" {
			if cl != lang {
				continue
			}
			score += 2
		} else {
			var il string
			for _, i := range c.ISBNs {
				if il = ISBNLanguage(i); il != "" {
					break
				}
			}
			if il != lang {
				continue
			}
			score++
		}
		if c.Series != "" {
			if !sameSeriesName(c.Series, seriesTitle) {
				continue
			}
			score++
		} else if !strings.Contains(NormalizeTitle(c.Title), NormalizeTitle(seriesTitle)) {
			continue
		}
		if score > bestScore {
			best, bestScore = c, score
		}
	}
	return best, bestScore > 0
}

// sameSeriesName tells whether two series titles name the same series: equal, or one contains the other.
func sameSeriesName(a, b string) bool {
	a, b = NormalizeTitle(a), NormalizeTitle(b)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.Contains(a, b) || strings.Contains(b, a)
}

// volumeLookup is the stored result for one volume; provider is empty if nothing was found.
type volumeLookup struct {
	title, date, isbn, cover, provider, author string
}

// LocalizeVolumes looks up the volumes of a series that are not in the library in the language of the series
// and stores the results (series_volume_lookups). At most maxVolumeLookups volumes are asked per call, and
// a volume looked up within volumeLookupAge is not asked again. It returns without error when the series has
// no language, no provider can be asked or there is nothing to do; a provider that is busy ends the run, and
// the volumes not yet asked are tried next time.
func (s *Service) LocalizeVolumes(ctx context.Context, seriesID int64) error {
	info, err := loadInfo(ctx, s.DB, Target{TargetSeries, seriesID})
	if errors.Is(err, ErrTargetGone) {
		return nil
	}
	if err != nil {
		return err
	}
	lang := info.Query.Language
	if lang == "" {
		return nil
	}
	todo, err := s.volumesToLocalize(ctx, seriesID, lang)
	if err != nil || len(todo) == 0 {
		return err
	}
	provs, err := s.lookupProviders(ctx, info.Media, lang)
	if err != nil || len(provs) == 0 {
		return err
	}
	for _, n := range todo {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, stop := s.lookupVolume(ctx, provs, info, n, lang)
		if stop {
			return nil
		}
		if err := s.storeLookup(ctx, seriesID, n, lang, res); err != nil {
			return err
		}
	}
	return nil
}

// volumesToLocalize returns the numbers of the volumes to look up, ascending and bounded.
func (s *Service) volumesToLocalize(ctx context.Context, seriesID int64, lang string) ([]float64, error) {
	type kv struct{ provider, title, lang string }
	known := map[float64]kv{}
	rows, err := s.DB.QueryContext(ctx, `SELECT number, provider, title, language FROM series_known_volumes WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n float64
		var k kv
		if err := rows.Scan(&n, &k.provider, &k.title, &k.lang); err != nil {
			rows.Close()
			return nil, err
		}
		known[n] = k
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(total_volumes, 0) FROM series WHERE id = ?`, seriesID).Scan(&total); err != nil {
		return nil, err
	}
	for n := 1; n <= min(total, 1000); n++ {
		if _, ok := known[float64(n)]; !ok {
			known[float64(n)] = kv{}
		}
	}
	owned := map[float64]bool{}
	rows, err = s.DB.QueryContext(ctx, `SELECT DISTINCT number FROM books WHERE series_id = ? AND number IS NOT NULL`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n float64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		owned[n] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// Volumes staff hid, or titled by hand, are not looked up (series_manual_volumes).
	skip := map[float64]bool{}
	rows, err = s.DB.QueryContext(ctx, `SELECT number FROM series_manual_volumes WHERE series_id = ? AND (hidden = 1 OR title <> '')`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n float64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		skip[n] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	recent := map[float64]bool{}
	rows, err = s.DB.QueryContext(ctx, `SELECT number, language, checked_at FROM series_volume_lookups WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for rows.Next() {
		var n float64
		var l, at string
		if err := rows.Scan(&n, &l, &at); err != nil {
			rows.Close()
			return nil, err
		}
		if t, err := time.Parse(lookupTimeFormat, at); err == nil && l == lang && now.Sub(t) < volumeLookupAge {
			recent[n] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var todo []float64
	for n, k := range known {
		if n <= 0 || math.IsNaN(n) || owned[n] || skip[n] || recent[n] || !needsLocalization(k.provider, k.title, k.lang, lang) {
			continue
		}
		todo = append(todo, n)
	}
	slices.Sort(todo)
	if len(todo) > maxVolumeLookups {
		todo = todo[:maxVolumeLookups]
	}
	return todo, nil
}

// lookupProviders are the enabled providers with book search, those best for lang first.
func (s *Service) lookupProviders(ctx context.Context, media MediaType, lang string) ([]Active, error) {
	var out []Active
	add := func(mt MediaType) error {
		list, err := s.Registry.Active(ctx, mt)
		if err != nil {
			return err
		}
		for _, a := range list {
			if a.Info.Capabilities.BookSearch && !slices.ContainsFunc(out, func(o Active) bool { return o.Info.ID == a.Info.ID }) {
				out = append(out, a)
			}
		}
		return nil
	}
	if err := add(MediaBook); err != nil {
		return nil, err
	}
	if media != MediaBook {
		if err := add(media); err != nil {
			return nil, err
		}
	}
	order := lookupOrder[lang]
	rank := func(a Active) int {
		if i := slices.Index(order, a.Info.ID); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(out, func(a, b Active) int { return rank(a) - rank(b) })
	return out, nil
}

// lookupVolume asks the providers in turn for volume n; stop is true when a provider is busy or the
// context ended, so the run should end without noting a result.
func (s *Service) lookupVolume(ctx context.Context, provs []Active, info *targetInfo, n float64, lang string) (res volumeLookup, stop bool) {
	q := info.Query
	q.SeriesTitle, q.Language, q.ISBN, q.AltTitles = q.Title, lang, "", nil
	q.VolumeNumber = &n
	for _, a := range provs {
		// Providers that know books are asked for a book, also for a manga or comic series.
		q.MediaType = info.Media
		if a.Info.Supports(MediaBook) {
			q.MediaType = MediaBook
		}
		cands, err := a.Provider.SearchBook(ctx, q)
		if err != nil {
			if ctx.Err() != nil || IsTemporary(err) || authRejected(a, err) {
				return res, true
			}
			continue
		}
		c, ok := pickLocalized(cands, n, lang, info.Query.Title)
		if !ok {
			continue
		}
		res = volumeLookup{
			title:    CleanVolumeTitle(c.Title, n, info.Query.Title, c.Series),
			isbn:     NormalizeISBN(firstOf(c.ISBNs)),
			cover:    c.CoverURL,
			provider: a.Info.ID,
			author:   strings.Join(cleanNames(c.Authors), ", "),
		}
		if c.Year > 0 {
			res.date = strconv.Itoa(c.Year)
		}
		// The search answer has the year only; the book itself may have the full date and an ISBN.
		b, err := a.Provider.GetBook(ctx, c.ExternalID)
		switch {
		case err != nil && (ctx.Err() != nil || IsTemporary(err)):
			return res, true
		case err == nil && b != nil:
			if b.ReleaseDate != "" && (res.date == "" || strings.HasPrefix(b.ReleaseDate, res.date)) {
				res.date = b.ReleaseDate
			}
			if res.isbn == "" {
				res.isbn = NormalizeISBN(b.ISBN)
			}
			if res.cover == "" && len(b.CoverURLs) > 0 {
				res.cover = b.CoverURLs[0]
			}
		}
		return res, false
	}
	return res, false
}

func firstOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// storeLookup stores the result for one volume. A lookup that finds nothing does not replace what a
// provider that is no longer built in had found: nothing could find it again, so only the date moves.
func (s *Service) storeLookup(ctx context.Context, seriesID int64, n float64, lang string, r volumeLookup) error {
	checked := s.now().UTC().Format(lookupTimeFormat)
	if r.provider == "" {
		var old string
		err := s.DB.QueryRowContext(ctx, `SELECT provider FROM series_volume_lookups WHERE series_id = ? AND number = ? AND language = ?`,
			seriesID, n, lang).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, known := s.Registry.Info(old); old != "" && !known {
			_, err = s.DB.ExecContext(ctx, `UPDATE series_volume_lookups SET checked_at = ? WHERE series_id = ? AND number = ?`,
				checked, seriesID, n)
			return err
		}
	}
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO series_volume_lookups
		(series_id, number, language, title, release_date, isbn, cover_url, provider, author, checked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		seriesID, n, lang, r.title, r.date, r.isbn, r.cover, r.provider, r.author, checked)
	return err
}

// localizer runs LocalizeVolumes in the background: one run at a time, never two for the same series.
type localizer struct {
	mu      sync.Mutex
	pending map[int64]bool
	sem     chan struct{}
}

// goLocalize starts a background lookup of the volumes of a series. It returns at once.
func (s *Service) goLocalize(ctx context.Context, seriesID int64) {
	l := &s.localize
	l.mu.Lock()
	if l.pending == nil {
		l.pending = map[int64]bool{}
		l.sem = make(chan struct{}, 1)
	}
	if l.pending[seriesID] {
		l.mu.Unlock()
		return
	}
	l.pending[seriesID] = true
	l.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			l.mu.Lock()
			delete(l.pending, seriesID)
			l.mu.Unlock()
		}()
		select {
		case l.sem <- struct{}{}:
			defer func() { <-l.sem }()
		case <-ctx.Done():
			return
		}
		if err := s.LocalizeVolumes(ctx, seriesID); err != nil && ctx.Err() == nil {
			s.log().Warn("metadata: localize volumes", "series", seriesID, "err", err)
		}
		if err := s.renumberAfterLookup(ctx, seriesID); err != nil && ctx.Err() == nil {
			s.log().Warn("metadata: renumber volumes", "series", seriesID, "err", err)
		}
	}()
}
