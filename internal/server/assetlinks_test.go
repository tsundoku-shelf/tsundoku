package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func assetLinks(t *testing.T, ts *testServer) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, httptest.NewRequest("GET", "/.well-known/assetlinks.json", nil))
	return rec
}

// withoutOfficialFingerprints hides the built-in fingerprints so tests see only configured ones.
func withoutOfficialFingerprints(t *testing.T) {
	saved := officialAndroidFingerprints
	officialAndroidFingerprints = nil
	t.Cleanup(func() { officialAndroidFingerprints = saved })
}

func TestAssetLinksEmpty(t *testing.T) {
	withoutOfficialFingerprints(t)
	ts := newTestServer(t)
	rec := assetLinks(t, ts)
	if rec.Code != http.StatusNotFound || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("%d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestAssetLinksConfigured(t *testing.T) {
	withoutOfficialFingerprints(t)
	fp := strings.Repeat("AA:", 31) + "BB"
	ts := newTestServer(t)
	ts.h = New(Deps{
		DB: ts.db, Dist: ts.dist(), DataDir: ts.data, Setup: ts.setup, Box: ts.box, Guard: ts.guard,
		AndroidCertFingerprints: []string{fp, fp}, AndroidPackage: "com.example.fork",
	})
	rec := assetLinks(t, ts) // no cookies, no CSRF header: must work unauthenticated
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "public, max-age=3600" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	var got []assetLinkStatement
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Target.PackageName != AndroidPackage || got[1].Target.PackageName != "com.example.fork" {
		t.Fatalf("%+v", got)
	}
	for _, s := range got {
		if !slices.Equal(s.Relation, []string{"delegate_permission/common.handle_all_urls", "delegate_permission/common.get_login_creds"}) || s.Target.Namespace != "android_app" ||
			len(s.Target.Fingerprints) != 1 || s.Target.Fingerprints[0] != fp {
			t.Errorf("%+v", s)
		}
	}
}

func TestAssetLinksOnlyOfficialPackage(t *testing.T) {
	fp := strings.Repeat("AA:", 31) + "BB"
	old := officialAndroidFingerprints
	officialAndroidFingerprints = []string{fp}
	t.Cleanup(func() { officialAndroidFingerprints = old })
	ts := newTestServer(t)
	rec := assetLinks(t, ts)
	var got []assetLinkStatement
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || len(got) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
