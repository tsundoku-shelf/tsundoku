package metadata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// The manual choice of the series picture: the editor asks the providers that know wide pictures for offers, shows
// them through our own server and stores the chosen one like an upload (SetBannerImage), so no later refresh replaces it.
// A picture is only ever fetched from an address a provider itself named in an offer: the offer is remembered under a
// token, and the token is all the browser sends back.

const (
	maxBannerOffers   = 24
	bannerOfferTTL    = 30 * time.Minute
	maxRememberedOffs = 1000
	bannerOfferBudget = 40 * time.Second
	bannerProbes      = 6 // pictures probed (downloaded for their size) in parallel
)

// BannerOffer is a picture a provider offers for a series.
type BannerOffer struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	ExternalID   string `json:"external_id"`
	Title        string `json:"title"`
	// Token names the picture in BannerOfferImage and ChooseBanner.
	Token  string `json:"token"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Matched marks the picture of the entry the series is matched with.
	Matched bool `json:"matched,omitempty"`
}

type bannerOffer struct {
	series   int64
	provider string
	url      string
	expires  time.Time
}

// bannerOffers remembers the addresses behind offer tokens for a while.
type bannerOffers struct {
	mu sync.Mutex
	m  map[string]bannerOffer
}

func bannerToken(series int64, provider, rawURL string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{strconv.FormatInt(series, 10), provider, rawURL}, "\x00")))
	return hex.EncodeToString(sum[:12])
}

func (o *bannerOffers) put(now time.Time, series int64, provider, rawURL string) string {
	tok := bannerToken(series, provider, rawURL)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[string]bannerOffer{}
	}
	if len(o.m) >= maxRememberedOffs {
		for k, v := range o.m {
			if now.After(v.expires) {
				delete(o.m, k)
			}
		}
		for k := range o.m { // still full: forget some, the editor searches again
			if len(o.m) < maxRememberedOffs/2 {
				break
			}
			delete(o.m, k)
		}
	}
	o.m[tok] = bannerOffer{series: series, provider: provider, url: rawURL, expires: now.Add(bannerOfferTTL)}
	return tok
}

func (o *bannerOffers) get(now time.Time, series int64, provider, token string) (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	v, ok := o.m[token]
	if !ok || now.After(v.expires) || v.series != series || v.provider != provider {
		return "", false
	}
	return v.url, true
}

type rawOffer struct {
	hit     BannerHit
	matched bool
}

// BannerOffers asks the enabled providers that know wide pictures for the offers for a series: the picture of the
// entry the series is matched with, and the pictures of the entries the title (or q, what the person typed) finds.
// Offers whose picture cannot be fetched are left out. A provider that fails only costs its own offers, unless no
// provider answered.
func (s *Service) BannerOffers(ctx context.Context, seriesID int64, q string) ([]BannerOffer, error) {
	t := Target{Type: TargetSeries, ID: seriesID}
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	query := info.Query
	if q = strings.TrimSpace(q); q != "" {
		if utf8.RuneCountInString(q) > 200 {
			return nil, bad("q", "the search text is too long")
		}
		query = Query{MediaType: info.Media, Title: q, Language: info.Query.Language}
	}
	active, err := s.Registry.Active(ctx, info.Media)
	if err != nil {
		return nil, err
	}
	if q == "" {
		query.AltTitles = loadAltTitles(ctx, s.DB, seriesID)
	}
	var matches map[string]MatchState
	if q == "" {
		if matches, err = loadMatches(ctx, s.DB, t); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, bannerOfferBudget)
	defer cancel()

	type result struct {
		offers []rawOffer
		err    error
		asked  bool
	}
	results := make([]result, len(active))
	var wg sync.WaitGroup
	for i, a := range active {
		lister, isLister := a.Provider.(BannerLister)
		m := matches[a.Info.ID]
		stored := m.ExternalID != "" && (m.Status == MatchAuto || m.Status == MatchConfirmed) && a.Info.Capabilities.SeriesSearch
		if !isLister && !stored {
			continue
		}
		results[i].asked = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out []rawOffer
			var firstErr error
			lq := query
			if stored && isLister {
				lq.ExternalID = m.ExternalID
			}
			if isLister {
				hits, err := lister.ListBanners(ctx, lq)
				switch {
				case err == nil:
					for _, h := range hits {
						out = append(out, rawOffer{hit: h, matched: h.Matched})
					}
				case errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnsupported):
				default:
					firstErr = err
				}
			}
			hasMatched := slices.ContainsFunc(out, func(o rawOffer) bool { return o.matched })
			if stored && !hasMatched {
				md, err := a.Provider.GetSeries(WithLanguage(ctx, preferredLanguage(ctx, s.DB, info)), m.ExternalID)
				switch {
				case err == nil && md != nil && md.BannerURL != "":
					out = append(out, rawOffer{hit: BannerHit{ExternalID: m.ExternalID, Title: md.Title, URL: md.BannerURL}, matched: true})
				case err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrUnsupported):
					firstErr = err
				}
			}
			results[i].offers, results[i].err = out, firstErr
		}()
	}
	wg.Wait()
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		return nil, ctx.Err()
	}

	type probe struct {
		provider, name string
		raw            rawOffer
		w, h           int
	}
	var probes []*probe
	seen := map[string]bool{}
	var failure error
	answered := false
	for i, r := range results {
		if !r.asked {
			continue
		}
		// "No match" is an answer, not a failure: the provider just has no picture for this title.
		if errors.Is(r.err, ErrNotFound) || errors.Is(r.err, ErrUnsupported) {
			r.err = nil
		}
		if r.err != nil {
			s.log().Warn("metadata: series picture offers failed", "provider", active[i].Info.ID, "series", seriesID, "err", r.err)
			var rl *RateLimitedError
			if errors.As(r.err, &rl) {
				s.suspendFor(active[i], r.err)
			}
			if failure == nil {
				failure = &SearchError{Provider: active[i].Info.Name, Err: r.err}
			}
			if len(r.offers) == 0 {
				continue
			}
		}
		answered = true
		for _, o := range r.offers {
			u := strings.TrimSpace(o.hit.URL)
			if u == "" || seen[u] || len(probes) >= maxBannerOffers {
				continue
			}
			seen[u] = true
			o.hit.URL = u
			probes = append(probes, &probe{provider: active[i].Info.ID, name: active[i].Info.Name, raw: o})
		}
	}
	if !answered && failure != nil {
		return nil, failure
	}

	// The matched entry's picture first, then in provider priority; probing also drops pictures that are gone.
	slices.SortStableFunc(probes, func(a, b *probe) int {
		switch {
		case a.raw.matched && !b.raw.matched:
			return -1
		case !a.raw.matched && b.raw.matched:
			return 1
		}
		return 0
	})
	sem := make(chan struct{}, bannerProbes)
	for _, p := range probes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			data, err := s.fetchImage(ctx, info, p.provider, p.raw.hit.URL)
			if err != nil {
				return
			}
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				p.w, p.h = cfg.Width, cfg.Height
			}
		}()
	}
	wg.Wait()

	out := []BannerOffer{}
	for _, p := range probes {
		if p.w == 0 || p.h == 0 {
			continue
		}
		out = append(out, BannerOffer{Provider: p.provider, ProviderName: p.name, ExternalID: p.raw.hit.ExternalID,
			Title: p.raw.hit.Title, Token: s.banners.put(s.now(), seriesID, p.provider, p.raw.hit.URL),
			Width: p.w, Height: p.h, Matched: p.raw.matched})
	}
	return out, nil
}

// BannerOfferImage returns the picture of an offer (see BannerOffers), from the image cache if it can.
func (s *Service) BannerOfferImage(ctx context.Context, seriesID int64, provider, token string) ([]byte, error) {
	u, ok := s.banners.get(s.now(), seriesID, provider, token)
	if !ok {
		return nil, ErrNotFound
	}
	info, err := loadInfo(ctx, s.DB, Target{Type: TargetSeries, ID: seriesID})
	if err != nil {
		return nil, err
	}
	return s.fetchImage(ctx, info, provider, u)
}

// ChooseBanner makes the picture of an offer the series picture. It ranks with an upload: a scan or a refresh never
// replaces it, only another choice, an upload or removing it does.
func (s *Service) ChooseBanner(ctx context.Context, seriesID int64, provider, token string) error {
	data, err := s.BannerOfferImage(ctx, seriesID, provider, token)
	if errors.Is(err, ErrNotFound) {
		return bad("token", "the picture is no longer on offer, search again")
	}
	if err != nil {
		return err
	}
	return s.SetBannerImage(ctx, seriesID, data)
}

// loadAltTitles reads the other titles of a series (the original and the alternative ones) for the title search.
func loadAltTitles(ctx context.Context, db db.Queryer, seriesID int64) []string {
	var orig, alt sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT original_title, alt_titles FROM series WHERE id = ?`, seriesID).Scan(&orig, &alt); err != nil {
		return nil
	}
	var out []string
	if o := strings.TrimSpace(orig.String); o != "" {
		out = append(out, o)
	}
	var list []string
	if alt.String != "" && json.Unmarshal([]byte(alt.String), &list) == nil {
		for _, t := range list {
			if t = strings.TrimSpace(t); t != "" && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}
