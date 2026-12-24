package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
)

// AndroidPackage is the package name of the official Tsundoku Android app.
const AndroidPackage = "io.github.tsundoku_shelf.tsundoku"

// officialAndroidFingerprints are the SHA-256 fingerprints of the official app's signing
// certificates. /.well-known/assetlinks.json lists them, so that the app may use this server's passkeys in
// its web view and Chrome shows the older 1.x app (a Trusted Web Activity) without an address bar. The same
// list decides which app origins passkey ceremonies accept.
//
// TODO: add the Google Play app-signing key (Play Console > Test and release > App signing) once the
// app is set up there. Format: 32 colon-separated uppercase hex bytes, e.g. "AA:BB:CC:...:FF".
var officialAndroidFingerprints = []string{
	// Release upload key (GitHub releases of tsundoku-shelf/tsundoku-android).
	"32:6F:7A:18:79:37:69:2F:27:A2:5A:69:11:31:7E:F2:8B:20:BB:EC:48:E3:06:24:31:29:E3:C5:50:9E:72:49",
}

// androidFingerprints returns the official fingerprints and the configured extra ones (already
// normalised), without duplicates.
func androidFingerprints(extra []string) []string {
	var fps []string
	seen := map[string]bool{}
	for _, f := range append(append([]string{}, officialAndroidFingerprints...), extra...) {
		if !seen[f] {
			seen[f] = true
			fps = append(fps, f)
		}
	}
	return fps
}

// androidOrigins returns the origin an Android app signed with one of the fingerprints puts into the
// WebAuthn client data: "android:apk-key-hash:" and the unpadded base64url SHA-256 certificate digest.
// Values that are not a SHA-256 fingerprint are left out.
func androidOrigins(fingerprints []string) []string {
	var origins []string
	for _, f := range fingerprints {
		digest, err := hex.DecodeString(strings.ReplaceAll(f, ":", ""))
		if err != nil || len(digest) != sha256.Size {
			continue
		}
		origins = append(origins, protocol.OpaqueOriginPrefixAndroidAPKKeyHash+base64.RawURLEncoding.EncodeToString(digest))
	}
	return origins
}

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
	fps := androidFingerprints(extra)
	stmt := func(pkg string) assetLinkStatement {
		return assetLinkStatement{
			// handle_all_urls: fullscreen 1.x app; get_login_creds: passkeys in the app's web view.
			Relation: []string{"delegate_permission/common.handle_all_urls", "delegate_permission/common.get_login_creds"},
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
