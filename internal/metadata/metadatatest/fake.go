// Package metadatatest provides an in-memory metadata provider for tests.
package metadatatest

import (
	"context"
	"sync"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Fake is a Provider that serves metadata from memory. Searching returns every entry whose title is
// at least a little similar to the query; override SearchSeriesFn / SearchBookFn for exact control.
type Fake struct {
	ID    string
	Name  string
	Media []metadata.MediaType
	Caps  metadata.Capabilities
	// NeedsCredentials makes the registry require credentials before the provider can be enabled.
	NeedsCredentials bool
	// EnabledByDefault is Info.DefaultEnabled.
	EnabledByDefault bool

	mu     sync.Mutex
	series map[string]*metadata.SeriesMetadata
	books  map[string]*metadata.BookMetadata
	calls  map[string]int
	err    error

	SearchSeriesFn func(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error)
	SearchBookFn   func(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error)
	// BannerFn answers FindBanner (the provider needs Caps.Banner to be asked); nil means "no picture".
	BannerFn func(ctx context.Context, q metadata.Query) (string, error)
	// BannersFn answers ListBanners (BannerLister); nil means "no pictures".
	BannersFn func(ctx context.Context, q metadata.Query) ([]metadata.BannerHit, error)
	// Credentials and Settings as the factory last received them.
	Credentials string
	Settings    map[string]any
}

// New creates a provider for manga, comics and books with series and book search.
func New(id string) *Fake {
	return &Fake{
		ID: id, Name: "Fake " + id,
		Media:  metadata.MediaTypes,
		Caps:   metadata.Capabilities{SeriesSearch: true, BookSearch: true, ISBNLookup: true, VolumeCovers: true},
		series: map[string]*metadata.SeriesMetadata{}, books: map[string]*metadata.BookMetadata{},
		calls: map[string]int{},
	}
}

// AddSeries registers a series under its ExternalID.
func (f *Fake) AddSeries(m metadata.SeriesMetadata) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.series[m.ExternalID] = &m
	return f
}

// AddBook registers a book under its ExternalID.
func (f *Fake) AddBook(m metadata.BookMetadata) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.books[m.ExternalID] = &m
	return f
}

// SetErr makes every call fail with err until it is set to nil.
func (f *Fake) SetErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

// Calls returns how often a method ("SearchSeries", "GetSeries", "SearchBook", "GetBook") was called.
func (f *Fake) Calls(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

// Factory returns the registration for a metadata.Registry.
func (f *Fake) Factory() metadata.Factory {
	return metadata.Factory{
		Info: f.Info(),
		New: func(env metadata.Env) (metadata.Provider, error) {
			f.mu.Lock()
			f.Credentials, f.Settings = env.Credentials, env.Settings
			f.mu.Unlock()
			return f, nil
		},
	}
}

// Info implements metadata.Provider.
func (f *Fake) Info() metadata.Info {
	return metadata.Info{ID: f.ID, Name: f.Name, MediaTypes: f.Media, Capabilities: f.Caps,
		RequiresCredentials: f.NeedsCredentials, DefaultEnabled: f.EnabledByDefault, Rate: metadata.Rate{PerSecond: 1000, Burst: 1000}}
}

func (f *Fake) enter(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	return f.err
}

// FindBanner implements metadata.BannerFinder.
func (f *Fake) FindBanner(ctx context.Context, q metadata.Query) (string, error) {
	if err := f.enter("FindBanner"); err != nil {
		return "", err
	}
	if f.BannerFn == nil {
		return "", nil
	}
	return f.BannerFn(ctx, q)
}

// ListBanners implements metadata.BannerLister.
func (f *Fake) ListBanners(ctx context.Context, q metadata.Query) ([]metadata.BannerHit, error) {
	if err := f.enter("ListBanners"); err != nil {
		return nil, err
	}
	if f.BannersFn == nil {
		return nil, nil
	}
	return f.BannersFn(ctx, q)
}

// SearchSeries implements metadata.Provider.
func (f *Fake) SearchSeries(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if err := f.enter("SearchSeries"); err != nil {
		return nil, err
	}
	if f.SearchSeriesFn != nil {
		return f.SearchSeriesFn(ctx, q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []metadata.Candidate
	for _, m := range f.series {
		if metadata.TitleSimilarity(q.Title, m.Title) > 0.3 {
			out = append(out, candidate(f.ID, &m.Common))
		}
	}
	return out, nil
}

// GetSeries implements metadata.Provider.
func (f *Fake) GetSeries(_ context.Context, id string) (*metadata.SeriesMetadata, error) {
	if err := f.enter("GetSeries"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.series[id]
	if !ok {
		return nil, metadata.ErrNotFound
	}
	c := *m
	return &c, nil
}

// SearchBook implements metadata.Provider.
func (f *Fake) SearchBook(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
	if err := f.enter("SearchBook"); err != nil {
		return nil, err
	}
	if f.SearchBookFn != nil {
		return f.SearchBookFn(ctx, q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []metadata.Candidate
	for _, m := range f.books {
		if (q.ISBN != "" && m.ISBN == q.ISBN) || metadata.TitleSimilarity(q.Title, m.Title) > 0.3 {
			c := candidate(f.ID, &m.Common)
			c.ISBNs = []string{m.ISBN}
			out = append(out, c)
		}
	}
	return out, nil
}

// GetBook implements metadata.Provider.
func (f *Fake) GetBook(_ context.Context, id string) (*metadata.BookMetadata, error) {
	if err := f.enter("GetBook"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.books[id]
	if !ok {
		return nil, metadata.ErrNotFound
	}
	c := *m
	return &c, nil
}

func candidate(provider string, c *metadata.Common) metadata.Candidate {
	cand := metadata.Candidate{Provider: provider, ExternalID: c.ExternalID, Title: c.Title, AltTitles: c.AltTitles, Year: c.Year}
	for _, p := range c.Authors {
		cand.Authors = append(cand.Authors, p.Name)
	}
	return cand
}
