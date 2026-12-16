package server

import "net/http"

// AndroidPackage is the package name of the official Tsundoku Android app (a Trusted Web Activity).
const AndroidPackage = "io.github.tsundoku_shelf.tsundoku"

// officialAndroidFingerprints are the SHA-256 fingerprints of the official app's signing
// certificates, which /.well-known/assetlinks.json lists so Chrome shows the app without an address bar.
//
// TODO: add the fingerprint of the release upload key and of the Google Play app-signing key here
// (Play Console > Test and release > App signing). Format: 32 colon-separated uppercase hex bytes,
// e.g. "AA:BB:CC:...:FF". While the list is empty (and none is configured through
// TSUNDOKU_ANDROID_CERT_FINGERPRINTS) the endpoint answers 404.
var officialAndroidFingerprints = []string{}

type assetLinkTarget struct {
	Namespace    string   `json:"namespace"`
	PackageName  string   `json:"package_name"`
	Fingerprints []string `json:"sha256_cert_fingerprints"`
}

type assetLinkStatement struct {
	Relation []string        `json:"relation"`
	Target   assetLinkTarget `json:"target"`
}

// assetLinksHandler serves the Digital Asset Links file. extra are configured fingerprints (already
// normalised); extraPackage, if set, gets its own statement with the same fingerprints.
func assetLinksHandler(extra []string, extraPackage string) http.HandlerFunc {
	var fps []string
	seen := map[string]bool{}
	for _, f := range append(append([]string{}, officialAndroidFingerprints...), extra...) {
		if !seen[f] {
			seen[f] = true
			fps = append(fps, f)
		}
	}
	stmt := func(pkg string) assetLinkStatement {
		return assetLinkStatement{
			Relation: []string{"delegate_permission/common.handle_all_urls"},
			Target:   assetLinkTarget{Namespace: "android_app", PackageName: pkg, Fingerprints: fps},
		}
	}
	statements := []assetLinkStatement{stmt(AndroidPackage)}
	if extraPackage != "" && extraPackage != AndroidPackage {
		statements = append(statements, stmt(extraPackage))
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		if len(fps) == 0 {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		writeJSON(w, http.StatusOK, statements)
	}
}
