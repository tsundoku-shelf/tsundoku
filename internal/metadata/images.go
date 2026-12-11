package metadata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/time/rate"
)

// Candidate and lookup covers live on CDNs (m.media-amazon.com, covers.openlibrary.org ...), not on
// the page or API hosts the provider clients are rate limited for. They are therefore fetched by a
// dedicated fetcher: its own HTTP client, a generous limiter per host, a cap on parallel downloads,
// and a database cache so reopening a dialog costs no requests.

const (
	imageCacheProvider = "images" // pseudo provider in metadata_cache
	imageTTL           = 7 * 24 * time.Hour
	imageMissTTL       = time.Hour // how long "no such cover" is remembered
	imageTimeout       = 15 * time.Second
	imageMaxRedirects  = 5
	imageMaxParallel   = 8
	imageHostRate      = 5  // requests per second and host
	imageHostBurst     = 10 // burst per host
	// imageBrowserUA is what the page providers send as well (see package scrape, which cannot be
	// imported from here); some CDNs refuse anything that looks like a bot.
	imageBrowserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// ImageHeaderProvider can be implemented by a provider whose images need extra request headers
// (a Referer, a key). The headers are added to every image request for that provider's covers.
type ImageHeaderProvider interface {
	ImageHeader(rawURL string) http.Header
}

type imageFetcher struct {
	once    sync.Once
	svc     *Service
	client  *http.Client
	sem     chan struct{}
	mu      sync.Mutex
	hosts   map[string]*rate.Limiter
	flights map[string]*imageFlight
}

type imageFlight struct {
	done chan struct{}
	data []byte
	err  error
}

func (f *imageFetcher) init(s *Service) {
	f.once.Do(func() {
		f.svc = s
		f.sem = make(chan struct{}, imageMaxParallel)
		f.hosts = map[string]*rate.Limiter{}
		f.flights = map[string]*imageFlight{}
		f.client = &http.Client{
			Timeout:   imageTimeout,
			Transport: f.transport(),
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= imageMaxRedirects {
					return errors.New("too many redirects")
				}
				return f.checkURL(req.Context(), req.URL)
			},
		}
	})
}

// transport returns a transport whose dialer refuses non-public addresses. The check runs on the
// address that is actually dialled, after name resolution, so DNS rebinding cannot get around it.
// Proxies from the environment are not used: the dial target would be the proxy, not the host.
func (f *imageFetcher) transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	d := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			if f.svc.AllowPrivateHosts {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || isNonPublicIP(ip) {
				return bad("url", "the cover URL points to a private address")
			}
			return nil
		},
	}
	t.DialContext = d.DialContext
	return t
}

// checkURL allows http(s) URLs of public hosts (any host with AllowPrivateHosts).
func (f *imageFetcher) checkURL(ctx context.Context, u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return bad("url", "the cover URL must be an http or https address")
	}
	if f.svc.AllowPrivateHosts {
		return nil
	}
	return publicHost(ctx, u.Hostname())
}

func (f *imageFetcher) limiter(host string) *rate.Limiter {
	f.mu.Lock()
	defer f.mu.Unlock()
	l := f.hosts[host]
	if l == nil {
		l = rate.NewLimiter(imageHostRate, imageHostBurst)
		f.hosts[host] = l
	}
	return l
}

// fetch returns the image at rawURL, from the cache if possible. Concurrent calls for the same URL
// share one download.
func (f *imageFetcher) fetch(ctx context.Context, p Provider, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, bad("url", "the cover URL must be an http or https address")
	}
	if err := f.checkURL(ctx, u); err != nil {
		return nil, err
	}
	key := CacheKey("GET", u.String(), nil, nil, "")
	cache := f.svc.Registry.Cache()
	if e, ok, err := cache.Get(ctx, imageCacheProvider, key); err == nil && ok {
		if e.Status == http.StatusOK && IsImage(e.Body) {
			return e.Body, nil
		}
		if e.Status == http.StatusNotFound {
			return nil, fmt.Errorf("download cover (cached miss): %w", ErrNotFound)
		}
	}

	f.mu.Lock()
	fl := f.flights[key]
	if fl == nil {
		fl = &imageFlight{done: make(chan struct{})}
		f.flights[key] = fl
		go func() {
			// The download is shared, so it must not die with the first caller's request.
			dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageTimeout+5*time.Second)
			defer cancel()
			fl.data, fl.err = f.download(dctx, p, u, key)
			f.mu.Lock()
			delete(f.flights, key)
			f.mu.Unlock()
			close(fl.done)
		}()
	}
	f.mu.Unlock()
	select {
	case <-fl.done:
		return fl.data, fl.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *imageFetcher) download(ctx context.Context, p Provider, u *url.URL, key string) ([]byte, error) {
	cache := f.svc.Registry.Cache()
	select {
	case f.sem <- struct{}{}:
		defer func() { <-f.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := f.limiter(strings.ToLower(u.Hostname())).Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, bad("url", "the cover URL must be an http or https address")
	}
	req.Header.Set("User-Agent", imageBrowserUA)
	req.Header.Set("Accept", "image/avif,image/webp,image/*")
	if hp, ok := p.(ImageHeaderProvider); ok {
		for k, vs := range hp.ImageHeader(u.String()) {
			req.Header[k] = vs
		}
	}
	resp, err := f.client.Do(req)
	if err != nil {
		var inv *InvalidError
		if errors.As(err, &inv) {
			return nil, inv
		}
		return nil, fmt.Errorf("download cover: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests:
		// The host refuses the image (placeholder, removed): there is no cover to show.
		_ = cache.Put(ctx, imageCacheProvider, key, cacheEntry{Status: http.StatusNotFound, Body: []byte{}}, imageMissTTL)
		return nil, fmt.Errorf("download cover (HTTP %d): %w", resp.StatusCode, ErrNotFound)
	default:
		return nil, &HTTPError{Status: resp.StatusCode, URL: u.String()}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxCoverBytes+1))
	if err != nil {
		return nil, fmt.Errorf("download cover: %w", err)
	}
	if len(data) > MaxCoverBytes {
		return nil, bad("url", "the image is too large (at most %d MiB)", MaxCoverBytes>>20)
	}
	if !IsImage(data) {
		// A bot-check or error page: remember that there is no image, so it is not asked again at once.
		_ = cache.Put(ctx, imageCacheProvider, key, cacheEntry{Status: http.StatusNotFound, Body: []byte{}}, imageMissTTL)
		return nil, bad("url", "the address does not deliver a JPEG, PNG or WebP image")
	}
	_ = cache.Put(ctx, imageCacheProvider, key, cacheEntry{Status: http.StatusOK, Body: data}, imageTTL)
	return data, nil
}
