package metadata_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

// slowProvider registers a provider with a page rate of 0.2/s and a Check hook that counts calls.
func (e *env) slowProvider(checks *atomic.Int32) {
	e.t.Helper()
	f := metadatatest.New("slow")
	fac := f.Factory()
	fac.Info.Rate = metadata.Rate{PerSecond: 0.2, Burst: 1}
	inner := fac.New
	fac.New = func(env metadata.Env) (metadata.Provider, error) {
		env.Client.Check = func(*metadata.Response) error { checks.Add(1); return errors.New("blocked") }
		return inner(env)
	}
	e.svc.Registry.Register(fac)
	on := true
	if err := e.svc.Registry.Update(context.Background(), "slow", metadata.ConfigUpdate{Enabled: &on}); err != nil {
		e.t.Fatal(err)
	}
}

func imageEnv(t *testing.T, h http.HandlerFunc) (*env, *httptest.Server, *atomic.Int32) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	var checks atomic.Int32
	e.slowProvider(&checks)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	e.svc.AllowPrivateHosts = true
	return e, srv, &checks
}

func TestImagesNotThrottledAndCached(t *testing.T) {
	var hits atomic.Int32
	img := pngBytes()
	e, srv, checks := imageEnv(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Accept") == "" || r.Header.Get("User-Agent") == "" {
			t.Error("missing headers")
		}
		w.Write(img)
	})
	ctx := context.Background()
	start := time.Now()
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.svc.FetchImage(ctx, series(1), "slow", fmt.Sprintf("%s/%d.png", srv.URL, i)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("10 covers took %s", d)
	}
	if checks.Load() != 0 {
		t.Error("provider Check hook ran on an image")
	}
	n := hits.Load()
	if _, err := e.svc.FetchImage(ctx, series(1), "slow", srv.URL+"/3.png"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != n {
		t.Error("cache hit went upstream")
	}
}

func TestImagesSingleflight(t *testing.T) {
	var hits atomic.Int32
	img := pngBytes()
	e, srv, _ := imageEnv(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(200 * time.Millisecond)
		w.Write(img)
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/same.png"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Errorf("%d upstream requests for one URL", hits.Load())
	}
}

func TestImagesNotFoundIsCached(t *testing.T) {
	var hits atomic.Int32
	e, srv, _ := imageEnv(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	})
	for range 2 {
		_, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/gone.png")
		if !errors.Is(err, metadata.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("miss not cached: %d requests", hits.Load())
	}
}

func TestImagesRejectNonImage(t *testing.T) {
	e, srv, _ := imageEnv(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) })
	if _, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/x"); err == nil {
		t.Error("HTML accepted")
	}
}

// With private hosts forbidden, neither the first hop nor a redirect target may be private.
func TestImagesPrivateHostsRefused(t *testing.T) {
	var secret atomic.Int32
	img := pngBytes()
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret.Add(1)
		w.Write(img)
	}))
	defer internal.Close()
	e, srv, _ := imageEnv(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/secret.png", http.StatusFound)
	})
	// Private hosts allowed (tests only): the redirect is followed.
	if _, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/a.png"); err != nil {
		t.Fatal(err)
	}
	secret.Store(0)
	e.svc.AllowPrivateHosts = false
	_, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/b.png")
	var inv *metadata.InvalidError
	if !errors.As(err, &inv) {
		t.Errorf("err = %v", err)
	}
	if secret.Load() != 0 {
		t.Error("private host was contacted")
	}
}

// A redirect hop is checked by itself: flipping AllowPrivateHosts off between the first request
// and the redirect is not possible, so exercise the hop check through a handler that flips it.
func TestImagesRedirectHopChecked(t *testing.T) {
	var e *env
	img := pngBytes()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img) }))
	defer target.Close()
	var srv *httptest.Server
	e, srv, _ = imageEnv(t, func(w http.ResponseWriter, r *http.Request) {
		e.svc.AllowPrivateHosts = false // the first hop was accepted; the redirect target must be checked again
		http.Redirect(w, r, target.URL+"/c.png", http.StatusFound)
	})
	_, err := e.svc.FetchImage(context.Background(), series(1), "slow", srv.URL+"/c.png")
	var inv *metadata.InvalidError
	if !errors.As(err, &inv) {
		t.Errorf("redirect to a private host followed: %v", err)
	}
}
