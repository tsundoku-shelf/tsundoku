package metadata

// A series that is not in a library yet: read from the providers for the requests page, and stored when
// somebody creates it. See docs/requests.md, "Creating a series from the search".

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

// MaxSeriesRefs is how many provider entries one series is read from at most.
const MaxSeriesRefs = 5

// MaxPreviewTotal caps the volume count of a preview, like the volume plan of the requests does.
const MaxPreviewTotal = 1000

// PreviewVolume is one volume the providers list.
type PreviewVolume struct {
	Number              float64
	Title, Author, Date string
}

// SeriesPreview is what the providers know about a series, merged: every value is that of the first
// entry that has it.
type SeriesPreview struct {
	MediaType               MediaType
	Title                   string
	Authors                 []string
	Year                    int
	Summary                 string
	CoverURL, CoverProvider string
	Status                  string
	Total                   int // 0: unknown
	// Volumes are the listed volumes, one per number (see saveKnownVolumes).
	Volumes []PreviewVolume
	// Refs are the entries that could be read, Sources their providers, Failed the names of those that
	// did not answer.
	Refs    []EntryRef
	Sources []ProviderRef
	Failed  []string

	// Who gave the values that are stored as provider values.
	summaryFrom, yearFrom, statusFrom, totalFrom string
	lists                                        []providerVolumes
	externalIDs                                  map[string]string
}

// ReadSeries reads the entries (best first) in parallel and merges them. It returns ErrNotFound if none
// of them exists and a *SearchError if none could be read and at least one failed for the time being.
func (s *Service) ReadSeries(ctx context.Context, mt MediaType, refs []EntryRef, lang string) (*SeriesPreview, error) {
	if !mt.Valid() {
		return nil, bad("type", "unknown media type")
	}
	if len(refs) == 0 || len(refs) > MaxSeriesRefs {
		return nil, bad("refs", "give 1 to %d entries", MaxSeriesRefs)
	}
	asked := make([]Active, len(refs))
	for i, r := range refs {
		if r.ID == "" || utf8.RuneCountInString(r.ID) > 200 {
			return nil, bad("refs", "invalid entry")
		}
		a, err := s.activeProvider(ctx, &targetInfo{Media: mt}, r.Provider)
		var inv *InvalidError
		if errors.As(err, &inv) {
			return nil, bad("refs", "%s", inv.Msg)
		}
		if err != nil {
			return nil, err
		}
		if !searchesSeries(a.Info.Capabilities, mt) {
			return nil, bad("refs", "%s has no series", a.Info.Name)
		}
		asked[i] = a
	}

	type answer struct {
		md  *SeriesMetadata
		err error
	}
	answers := make([]answer, len(refs))
	var wg sync.WaitGroup
	for i := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(WithLanguage(ctx, lang), 20*time.Second)
			defer cancel()
			md, err := asked[i].Provider.GetSeries(cctx, refs[i].ID)
			if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrUnsupported) {
				s.suspendFor(asked[i], err)
			}
			answers[i] = answer{md, err}
		}()
	}
	wg.Wait()

	p := &SeriesPreview{MediaType: mt, externalIDs: map[string]string{}}
	var temporary *SearchError
	for i, a := range asked {
		md, err := answers[i].md, answers[i].err
		if err != nil || md == nil {
			if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnsupported) {
				continue
			}
			if !slices.Contains(p.Failed, a.Info.Name) {
				p.Failed = append(p.Failed, a.Info.Name)
			}
			if IsTemporary(err) || errors.Is(err, context.DeadlineExceeded) || authRejected(a, err) {
				temporary = &SearchError{Provider: a.Info.Name, Err: err}
			} else {
				s.log().Warn("metadata: fetch failed", "provider", a.Info.ID, "id", logsafe.String(refs[i].ID), "err", logsafe.String(err.Error()))
			}
			continue
		}
		p.add(a, refs[i], md)
	}
	if len(p.Refs) == 0 || p.Title == "" {
		if temporary != nil {
			return nil, temporary
		}
		return nil, ErrNotFound
	}
	for _, v := range mergeVolumeLists(p.Title, p.lists, lang) {
		p.Volumes = append(p.Volumes, PreviewVolume{Number: v.number, Title: v.title, Author: v.author, Date: v.date})
	}
	return p, nil
}

// add fills the gaps of the preview from one entry.
func (p *SeriesPreview) add(a Active, ref EntryRef, md *SeriesMetadata) {
	id := a.Info.ID
	p.Refs = append(p.Refs, ref)
	p.Sources = append(p.Sources, ProviderRef{ID: id, Name: a.Info.Name, Scraper: a.Info.Scraper})
	f := md.Fields()
	if p.Title == "" {
		p.Title = f.Title
	}
	if len(p.Authors) == 0 {
		for _, a := range f.Authors {
			if (a.Role == RoleAuthor || a.Role == RoleWriter) && !slices.Contains(p.Authors, a.Name) {
				p.Authors = append(p.Authors, a.Name)
			}
		}
	}
	if p.Year == 0 && f.Year != 0 {
		p.Year, p.yearFrom = f.Year, id
	}
	if p.Summary == "" {
		p.Summary, p.summaryFrom = f.Summary, id
	}
	if p.CoverURL == "" && f.Cover != "" {
		p.CoverURL, p.CoverProvider = f.Cover, id
	}
	if p.Status == "" && f.Status != "" {
		p.Status, p.statusFrom = f.Status, id
	}
	if p.Total == 0 && f.TotalVolumes > 0 {
		p.Total, p.totalFrom = min(f.TotalVolumes, MaxPreviewTotal), id
	}
	if len(md.Volumes) > 0 {
		p.lists = append(p.lists, providerVolumes{provider: id, series: md.Title, list: md.Volumes})
	}
	for k, v := range md.ExternalIDs {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" && v != "" && p.externalIDs[k] == "" {
			p.externalIDs[k] = v
		}
	}
}

// ProviderIDs are the IDs of the series at the providers: those of the entries read, else those the
// entries name for other services.
func (p *SeriesPreview) ProviderIDs() map[string]string {
	out := map[string]string{}
	for _, r := range p.Refs {
		if out[r.Provider] == "" {
			out[r.Provider] = r.ID
		}
	}
	for k, v := range p.externalIDs {
		if out[k] == "" {
			out[k] = v
		}
	}
	return out
}

// StoreSeries stores, for a series that was just created from p inside tx, the chosen provider entries
// as confirmed matches, their IDs and the known volumes. language is the language the user chose ("" =
// no matter): providers do not replace it, nor fill in one.
func (s *Service) StoreSeries(ctx context.Context, tx *sql.Tx, seriesID int64, p *SeriesPreview, language string) error {
	t := Target{TargetSeries, seriesID}
	var libID int64
	if err := tx.QueryRowContext(ctx, `SELECT library_id FROM series WHERE id = ?`, seriesID).Scan(&libID); err != nil {
		return err
	}
	for _, r := range p.Refs {
		if err := saveMatch(ctx, tx, t, libID, MatchState{Provider: r.Provider, ExternalID: r.ID, Score: 1, Status: MatchConfirmed}); err != nil {
			return err
		}
	}
	for k, v := range p.ProviderIDs() {
		if err := setProviderID(ctx, tx, t, k, v, false); err != nil {
			return err
		}
	}
	// Values without an origin count as local and would never change again: summary, year, status and total stay
	// the providers' to keep up to date (a total typed in by the user too, it is only a stopgap).
	var sources []struct {
		field          Field
		provider, kind string
	}
	mark := func(f Field, provider, kind string) {
		sources = append(sources, struct {
			field          Field
			provider, kind string
		}{f, provider, kind})
	}
	// The summary (cleaned by Fields) is shown right away; the refresh may take long to come.
	if p.Summary != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE series SET summary = ? WHERE id = ?`, p.Summary, seriesID); err != nil {
			return err
		}
		mark(FieldSummary, p.summaryFrom, "provider")
	}
	if p.Year != 0 {
		mark(FieldYear, p.yearFrom, "provider")
	}
	if p.Status != "" {
		mark(FieldStatus, p.statusFrom, "provider")
	}
	if p.Total != 0 {
		mark(FieldTotalVolumes, p.totalFrom, "provider")
	}
	if language != "" {
		mark(FieldLanguage, "", KindManual)
	} else {
		mark(FieldLanguage, "", KindKeep)
	}
	for _, m := range sources {
		if err := markSource(ctx, tx, t, m.field, m.provider, m.kind); err != nil {
			return err
		}
	}
	if len(p.lists) == 0 {
		return nil
	}
	return saveKnownVolumes(ctx, tx, seriesID, p.lists, language)
}

// QueueSeriesRefresh queues the lookup of a new series, which fetches cover, banner and the rest.
func (s *Service) QueueSeriesRefresh(ctx context.Context, seriesID int64) error {
	_, err := s.Queue.Enqueue(ctx, JobRefresh, PriorityRequest, true, Target{TargetSeries, seriesID})
	return err
}
