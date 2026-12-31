// Package config reads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"github.com/tsundoku-shelf/tsundoku/internal/dictionary"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config holds the server settings.
type Config struct {
	Addr         string        // TSUNDOKU_ADDR, default ":8080"
	DataDir      string        // TSUNDOKU_DATA_DIR, default "./data"
	ScanInterval time.Duration // TSUNDOKU_SCAN_INTERVAL, default "1h"; "0" disables periodic scans
	// MetadataRefreshInterval is how old automatically fetched metadata gets before it is refreshed
	// (TSUNDOKU_METADATA_REFRESH_INTERVAL, default "168h" = 7 days; "0" disables the periodic refresh).
	// Accepts Go durations and whole days ("7d").
	MetadataRefreshInterval time.Duration
	// TSUNDOKU_TRUSTED_PROXIES: comma-separated addresses or CIDR ranges of reverse proxies whose
	// X-Forwarded-For header is believed. Empty by default: the client address is the TCP peer.
	TrustedProxies []netip.Prefix
	// TSUNDOKU_PUBLIC_URL: the address users open, e.g. "https://books.example.com". Passkeys are
	// bound to its host name. If empty, the host of each request is used.
	PublicURL *url.URL
	// AndroidCertFingerprints (TSUNDOKU_ANDROID_CERT_FINGERPRINTS, default empty) are extra SHA-256
	// signing-certificate fingerprints, comma-separated, for self-built or forked Android apps. They are
	// added to the official ones in /.well-known/assetlinks.json. Normalised to upper case "AA:BB:...".
	AndroidCertFingerprints []string
	// AndroidPackage (TSUNDOKU_ANDROID_PACKAGE, default empty) is the package name of a forked Android
	// app. It gets its own statement in assetlinks.json next to the official app.
	AndroidPackage string
	// OIDC configures single sign-on; nil if TSUNDOKU_OIDC_ISSUER is not set.
	OIDC *OIDC
	// ConvertWorkers is the number of format conversions that run at the same time
	// (TSUNDOKU_CONVERT_WORKERS, default 1). Conversions are CPU and memory hungry.
	ConvertWorkers int
	// ConvertTimeout bounds each run of an external conversion tool (TSUNDOKU_CONVERT_TIMEOUT, default
	// "10m"; accepts Go durations and whole days).
	ConvertTimeout time.Duration
	// KoboStoreProxy lets Kobo sync pass the device's store requests on to the real Kobo store
	// (TSUNDOKU_KOBO_STORE_PROXY, default true; "false" or "0" turns it off).
	KoboStoreProxy bool
	// VoiceURL (TSUNDOKU_VOICE_URL, default empty = off) is the address of the voice service that reads
	// books aloud, e.g. "http://voice:8000". VoiceKey (TSUNDOKU_VOICE_KEY) is its token.
	VoiceURL string
	VoiceKey string
	// VoiceCacheMB limits the cache of generated audio (TSUNDOKU_VOICE_CACHE_MB, default 2048).
	VoiceCacheMB int
	// DictionaryURLs overrides where the offline dictionaries are downloaded from, by language code
	// (TSUNDOKU_DICTIONARY_URL_DE, TSUNDOKU_DICTIONARY_URL_EN). An http(s) URL or file:// path of a
	// Wiktextract JSONL dump, optionally gzipped. Languages without a variable use the built-in source.
	DictionaryURLs map[string]string
	// WordfreqURLs overrides where the word frequency lists (wordfreq, used for word hints) are
	// downloaded from, by language code (TSUNDOKU_WORDFREQ_URL_DE, TSUNDOKU_WORDFREQ_URL_EN). An
	// http(s) URL or file:// path of a gzipped wordfreq .msgpack.gz file.
	WordfreqURLs map[string]string
	// HintsURLs overrides where the word hint annotations (level and hint per word sense) are downloaded
	// from, by language code (TSUNDOKU_HINTS_URL_DE, TSUNDOKU_HINTS_URL_EN). An http(s) URL or file://
	// path of a JSONL file, optionally gzipped.
	HintsURLs map[string]string
}

// OIDC is a single sign-on provider (Authelia, Authentik, Keycloak, ...).
type OIDC struct {
	Issuer         string   // TSUNDOKU_OIDC_ISSUER, e.g. https://auth.example.com
	ClientID       string   // TSUNDOKU_OIDC_CLIENT_ID
	ClientSecret   string   // TSUNDOKU_OIDC_CLIENT_SECRET (empty for public clients; PKCE is always used)
	Name           string   // TSUNDOKU_OIDC_NAME: button label, default "SSO"
	Scopes         []string // TSUNDOKU_OIDC_SCOPES, default "openid profile email groups"
	AutoRegister   bool     // TSUNDOKU_OIDC_AUTO_REGISTER: create accounts on first sign-in, default true
	GroupsClaim    string   // TSUNDOKU_OIDC_GROUPS_CLAIM, default "groups"
	AdminGroup     string   // TSUNDOKU_OIDC_ADMIN_GROUP: members become admins
	LibrarianGroup string   // TSUNDOKU_OIDC_LIBRARIAN_GROUP: members become librarians
	PasswordLogin  bool     // TSUNDOKU_OIDC_PASSWORD_LOGIN: keep password sign-in, default true
	// SessionLifetime is how long a session created through SSO (or a passkey sign-in of an
	// SSO-only account) lasts at most, from TSUNDOKU_OIDC_SESSION_HOURS (default 24). Afterwards
	// the provider is asked again, which re-checks the disabled state and groups.
	SessionLifetime time.Duration
}

// FromEnv builds a Config from the environment, applying defaults.
func FromEnv() (Config, error) {
	cfg := Config{
		Addr:    getenv("TSUNDOKU_ADDR", ":8080"),
		DataDir: getenv("TSUNDOKU_DATA_DIR", "./data"),
	}
	proxies, err := ParsePrefixes(os.Getenv("TSUNDOKU_TRUSTED_PROXIES"))
	if err != nil {
		return cfg, fmt.Errorf("TSUNDOKU_TRUSTED_PROXIES: %w", err)
	}
	cfg.TrustedProxies = proxies
	if v := os.Getenv("TSUNDOKU_PUBLIC_URL"); v != "" {
		u, err := url.Parse(strings.TrimRight(v, "/"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return cfg, fmt.Errorf("TSUNDOKU_PUBLIC_URL: want an http(s) URL like https://books.example.com, got %q", v)
		}
		cfg.PublicURL = u
	}

	for _, f := range strings.Split(os.Getenv("TSUNDOKU_ANDROID_CERT_FINGERPRINTS"), ",") {
		if strings.TrimSpace(f) == "" {
			continue
		}
		fp, err := NormalizeFingerprint(f)
		if err != nil {
			return cfg, fmt.Errorf("TSUNDOKU_ANDROID_CERT_FINGERPRINTS: %w", err)
		}
		cfg.AndroidCertFingerprints = append(cfg.AndroidCertFingerprints, fp)
	}
	if v := strings.TrimSpace(os.Getenv("TSUNDOKU_ANDROID_PACKAGE")); v != "" {
		if !javaPackage.MatchString(v) {
			return cfg, fmt.Errorf("TSUNDOKU_ANDROID_PACKAGE: want a Java package name like com.example.tsundoku, got %q", v)
		}
		cfg.AndroidPackage = v
	}

	if iss := os.Getenv("TSUNDOKU_OIDC_ISSUER"); iss != "" {
		o := &OIDC{
			Issuer:         strings.TrimRight(iss, "/"),
			ClientID:       os.Getenv("TSUNDOKU_OIDC_CLIENT_ID"),
			ClientSecret:   os.Getenv("TSUNDOKU_OIDC_CLIENT_SECRET"),
			Name:           getenv("TSUNDOKU_OIDC_NAME", "SSO"),
			Scopes:         strings.Fields(strings.ReplaceAll(getenv("TSUNDOKU_OIDC_SCOPES", "openid profile email groups"), ",", " ")),
			GroupsClaim:    getenv("TSUNDOKU_OIDC_GROUPS_CLAIM", "groups"),
			AdminGroup:     os.Getenv("TSUNDOKU_OIDC_ADMIN_GROUP"),
			LibrarianGroup: os.Getenv("TSUNDOKU_OIDC_LIBRARIAN_GROUP"),
		}
		if o.ClientID == "" {
			return cfg, errors.New("TSUNDOKU_OIDC_CLIENT_ID is required with TSUNDOKU_OIDC_ISSUER")
		}
		if o.AutoRegister, err = getbool("TSUNDOKU_OIDC_AUTO_REGISTER", true); err != nil {
			return cfg, err
		}
		if o.PasswordLogin, err = getbool("TSUNDOKU_OIDC_PASSWORD_LOGIN", true); err != nil {
			return cfg, err
		}
		o.SessionLifetime = 24 * time.Hour
		if v := os.Getenv("TSUNDOKU_OIDC_SESSION_HOURS"); v != "" {
			h, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || h < 1 || h > 24*365 {
				return cfg, fmt.Errorf("TSUNDOKU_OIDC_SESSION_HOURS: want a positive number of hours, got %q", v)
			}
			o.SessionLifetime = time.Duration(h) * time.Hour
		}
		cfg.OIDC = o
	}

	cfg.MetadataRefreshInterval = 168 * time.Hour
	if v := os.Getenv("TSUNDOKU_METADATA_REFRESH_INTERVAL"); v != "" {
		d, err := ParseDuration(v)
		if err != nil || d < 0 {
			return cfg, fmt.Errorf("TSUNDOKU_METADATA_REFRESH_INTERVAL: invalid duration %q (e.g. 168h, 7d, 0)", v)
		}
		cfg.MetadataRefreshInterval = d
	}

	cfg.ConvertWorkers = 1
	if v := os.Getenv("TSUNDOKU_CONVERT_WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 32 {
			return cfg, fmt.Errorf("TSUNDOKU_CONVERT_WORKERS: want a number from 1 to 32, got %q", v)
		}
		cfg.ConvertWorkers = n
	}
	cfg.ConvertTimeout = 10 * time.Minute
	if v := os.Getenv("TSUNDOKU_CONVERT_TIMEOUT"); v != "" {
		d, err := ParseDuration(v)
		if err != nil || d <= 0 {
			return cfg, fmt.Errorf("TSUNDOKU_CONVERT_TIMEOUT: invalid duration %q (e.g. 10m, 1h)", v)
		}
		cfg.ConvertTimeout = d
	}

	if cfg.KoboStoreProxy, err = getbool("TSUNDOKU_KOBO_STORE_PROXY", true); err != nil {
		return cfg, err
	}

	if v := strings.TrimSpace(os.Getenv("TSUNDOKU_VOICE_URL")); v != "" {
		u, err := url.Parse(v)
		// The value is not repeated: it could hold a password.
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" {
			return cfg, errors.New("TSUNDOKU_VOICE_URL: want an http(s) URL like http://voice:8000 without user or query")
		}
		cfg.VoiceURL = v
	}
	cfg.VoiceKey = os.Getenv("TSUNDOKU_VOICE_KEY")
	cfg.VoiceCacheMB = 2048
	if v := os.Getenv("TSUNDOKU_VOICE_CACHE_MB"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 1<<30 {
			return cfg, fmt.Errorf("TSUNDOKU_VOICE_CACHE_MB: want a number of megabytes, got %q", v)
		}
		cfg.VoiceCacheMB = n
	}

	if cfg.DictionaryURLs, err = languageURLs("TSUNDOKU_DICTIONARY_URL_"); err != nil {
		return cfg, err
	}
	if cfg.WordfreqURLs, err = languageURLs("TSUNDOKU_WORDFREQ_URL_"); err != nil {
		return cfg, err
	}
	if cfg.HintsURLs, err = languageURLs("TSUNDOKU_HINTS_URL_"); err != nil {
		return cfg, err
	}

	iv := getenv("TSUNDOKU_SCAN_INTERVAL", "1h")
	if iv == "0" {
		return cfg, nil
	}
	d, err := time.ParseDuration(iv)
	if err != nil || d < 0 {
		return cfg, fmt.Errorf("TSUNDOKU_SCAN_INTERVAL: invalid duration %q (e.g. 30m, 6h, 0)", iv)
	}
	cfg.ScanInterval = d
	return cfg, nil
}

// languageURLs reads the variables prefix + language code (e.g. prefix + "DE") of the dictionary languages; nil if
// none is set.
func languageURLs(prefix string) (map[string]string, error) {
	var urls map[string]string
	for _, l := range dictionary.Languages {
		name := prefix + strings.ToUpper(l.Code)
		v := strings.TrimSpace(os.Getenv(name))
		if v == "" {
			continue
		}
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "file://") {
			return nil, fmt.Errorf("%s: want an http(s) or file:// URL, got %q", name, v)
		}
		if urls == nil {
			urls = map[string]string{}
		}
		urls[l.Code] = v
	}
	return urls, nil
}

var (
	javaPackage = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	fingerprint = regexp.MustCompile(`^[0-9A-F]{2}(:[0-9A-F]{2}){31}$`)
)

// NormalizeFingerprint checks a SHA-256 certificate fingerprint (32 colon-separated hex bytes, any
// case) and returns it in upper case.
func NormalizeFingerprint(s string) (string, error) {
	fp := strings.ToUpper(strings.TrimSpace(s))
	if !fingerprint.MatchString(fp) {
		return "", fmt.Errorf("invalid SHA-256 fingerprint %q: want 32 colon-separated hex bytes like AA:BB:...:FF", s)
	}
	return fp, nil
}

// ParseDuration is time.ParseDuration that also accepts whole days like "7d".
func ParseDuration(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil {
			return 0, err
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// ParsePrefixes parses a comma-separated list of IP addresses and CIDR ranges.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.Contains(f, "/") {
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, err
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func getbool(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: want true or false, got %q", key, v)
	}
	return b, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
