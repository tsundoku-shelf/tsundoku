package dictionary

import (
	"context"
	"testing"
	"time"
)

func cacheTestStore(t *testing.T) *Store {
	return easyStore(t, "de", map[string]string{
		"regen": "", "mantel": "", "regenmantel": "", "freund": "", "freundlichkeit": "", "freundlich": "",
	}, map[string]float64{
		"regen": 4.6, "mantel": 4.2, "regenmantel": 2.8, "freund": 5.0, "freundlich": 4.6, "freundlichkeit": 2.9,
	})
}

func TestEasyCacheSkipsCancelledContext(t *testing.T) {
	s := cacheTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if z := s.easyZipf(ctx, "regenmantel"); z != 0 {
		t.Fatalf("cancelled context gave %v, want 0", z)
	}
	s.familyZipf(ctx, "regen", 0)
	if _, ok := s.eff.cache.getEasy("regenmantel"); ok {
		t.Error("easyZipf cached a result computed with a cancelled context")
	}
	if _, ok := s.eff.cache.getFamily(familyKey{"regen", 0}); ok {
		t.Error("familyZipf cached a result computed with a cancelled context")
	}
	if z := s.easyZipf(context.Background(), "regenmantel"); z <= 0 {
		t.Errorf("after the cancelled call: %v, want > 0", z)
	}
}

func TestEasyCacheSameResults(t *testing.T) {
	s := cacheTestStore(t)
	ctx := context.Background()
	for _, w := range []string{"regenmantel", "freundlichkeit", "regen", "mantel", "unbekannt"} {
		cold := s.easyZipf(ctx, w)
		if got := s.computeEasyZipf(ctx, w); got != cold {
			t.Errorf("%s: uncached %v, cached %v", w, got, cold)
		}
		if warm := s.easyZipf(ctx, w); warm != cold {
			t.Errorf("%s: warm %v, cold %v", w, warm, cold)
		}
		fc := s.familyZipf(ctx, w, 0)
		if got := s.computeFamilyZipf(ctx, w, 0); got != fc {
			t.Errorf("%s family: uncached %v, cached %v", w, got, fc)
		}
	}
}

func TestHintConcurrencyLimitRespectsContext(t *testing.T) {
	s := cacheTestStore(t)
	for range maxConcurrentHints {
		if err := s.acquireHints(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := s.hintTokens(ctx, []HintToken{{Word: "regenmantel"}}, nil, 3); err != context.DeadlineExceeded {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("waiting did not stop with the context")
	}
	s.releaseHints()
	if _, err := s.hintTokens(context.Background(), []HintToken{{Word: "regenmantel"}}, nil, 3); err != nil {
		t.Fatalf("after release: %v", err)
	}
}
