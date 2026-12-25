package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

func TestMetadataProviderErrorCodes(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	fake := metadatatest.New("prov")
	ts.meta.Registry.Register(fake.Factory())
	const search = "/api/v1/series/1/metadata/search?provider=prov&q=Berserk"

	for _, tc := range []struct {
		name       string
		err        error
		status     int
		code       string
		retryAfter int // seconds, 0 for none
	}{
		{"blocked", scrape.Blocked("Prov", "captcha", time.Hour), 503, "provider_blocked", 3600},
		{"rate limited", &metadata.RateLimitedError{URL: "u", RetryAfter: 10 * time.Minute}, 503, "provider_busy", 600},
		{"server error", &metadata.HTTPError{Status: 500, URL: "u"}, 503, "provider_unreachable", 0},
		{"network", errors.New("connection refused"), 503, "provider_unreachable", 0},
		{"bad answer", metadata.Permanent(errors.New("nonsense")), 502, "provider_failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Changing the configuration lifts the suspension of the case before.
			admin.mustDo("PUT", "/api/v1/metadata/providers/prov", `{"enabled":true}`, http.StatusOK)
			fake.SetErr(tc.err)
			check := func(status int, retryAfter int) {
				t.Helper()
				rec := librarian.mustDo("GET", search, "", status)
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body["code"] != tc.code || body["provider"] != fake.Name || body["error"] == "" {
					t.Errorf("body %v", body)
				}
				got, _ := strconv.Atoi(rec.Header().Get("Retry-After"))
				if got > retryAfter || got < retryAfter-5 || (retryAfter == 0 && got != 0) {
					t.Errorf("Retry-After %d, want %d", got, retryAfter)
				}
			}
			check(tc.status, tc.retryAfter)
			// A provider that asked for a pause is suspended now and answers the same, not "not enabled".
			if tc.retryAfter > 0 {
				calls := fake.Calls("SearchSeries")
				check(tc.status, tc.retryAfter)
				if fake.Calls("SearchSeries") != calls {
					t.Error("the suspended provider was asked again")
				}
			}
		})
	}

	// The field search names the code of each failed provider.
	admin.mustDo("PUT", "/api/v1/metadata/providers/prov", `{"enabled":true}`, http.StatusOK)
	fake.SetErr(scrape.Blocked("Prov", "captcha", time.Hour))
	rec := librarian.mustDo("GET", "/api/v1/series/1/metadata/field-search?field=summary", "", http.StatusOK)
	var res metadata.FieldSearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 1 || res.Failed[0].Code != "provider_blocked" || res.Failed[0].RetryAfter != 3600 {
		t.Errorf("failed: %+v", res.Failed)
	}
}
