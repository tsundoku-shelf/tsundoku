package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// ErrUnknownProvider is returned for provider IDs nobody registered.
var ErrUnknownProvider = errors.New("unknown metadata provider")

// InvalidError is a configuration the admin has to fix (answered with 400).
type InvalidError struct {
	Msg   string
	Field string // the input that is wrong, if there is one
}

func (e *InvalidError) Error() string { return e.Msg }

// Settings keys every provider understands; the rest is up to the provider.
const (
	SettingRatePerSecond = "rate_per_second" // requests per second (token bucket refill rate)
	SettingBurst         = "burst"           // bucket size
	SettingCacheTTLHours = "cache_ttl_hours" // how long responses are cached
)

// ProviderConfig is the stored configuration of one provider.
type ProviderConfig struct {
	Enabled        bool
	CredentialsSet bool
	Settings       map[string]any
}

// ConfigUpdate changes a provider's configuration; nil fields stay as they are.
type ConfigUpdate struct {
	Enabled  *bool
	Settings map[string]any
	// Credentials replaces the stored key; a pointer to "" removes it.
	Credentials *string
}

// Active is a provider that may be used now, with the client it uses (for downloading covers).
type Active struct {
	Provider Provider
	Info     Info
	Client   *Client
	// HasCredentials says that credentials are stored and sent. Only then does a 401 or 403 mean
	// "rejected credentials"; for a provider without any, it means blocked or forbidden.
	HasCredentials bool
}

type liveProvider struct {
	Active
	err error
}

// Registry holds the known providers and their configuration: enabled flag, credentials (sealed
// with the secrets box), settings and the priority per media type. Configuration is read from the
// database once and kept in memory until it changes through the registry.
type Registry struct {
	DB   *sql.DB
	Box  *secrets.Box
	HTTP *http.Client // shared by all providers; default has a 30 s timeout
	Now  func() time.Time
	Log  *slog.Logger

	mu        sync.Mutex
	factories []Factory
	loaded    bool
	cfg       map[string]storedConfig
	prio      map[MediaType][]string
	live      map[string]*liveProvider
	cache     *Cache
	suspended map[string]suspension
}

type storedConfig struct {
	enabled     bool
	credentials []byte // sealed
	settings    map[string]any
}

// NewRegistry creates an empty registry; add providers with Register.
func NewRegistry(db *sql.DB, box *secrets.Box) *Registry {
	return &Registry{DB: db, Box: box}
}

func (r *Registry) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// Register adds a provider. It panics for a duplicate ID, which is a programming error.
func (r *Registry) Register(f Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.factories {
		if o.Info.ID == f.Info.ID {
			panic("metadata: provider registered twice: " + f.Info.ID)
		}
	}
	r.factories = append(r.factories, f)
}

// Infos lists the registered providers in registration order.
func (r *Registry) Infos() []Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Info, len(r.factories))
	for i, f := range r.factories {
		out[i] = f.Info
	}
	return out
}

// Info returns the description of one provider.
func (r *Registry) Info(id string) (Info, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f := r.factory(id); f != nil {
		return f.Info, true
	}
	return Info{}, false
}

func (r *Registry) factory(id string) *Factory {
	for i := range r.factories {
		if r.factories[i].Info.ID == id {
			return &r.factories[i]
		}
	}
	return nil
}

// load reads the configuration; the caller holds r.mu.
func (r *Registry) load(ctx context.Context) error {
	if r.loaded {
		return nil
	}
	cfg := map[string]storedConfig{}
	rows, err := r.DB.QueryContext(ctx, `SELECT id, enabled, credentials, settings FROM metadata_providers`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, settings string
		var c storedConfig
		if err := rows.Scan(&id, &c.enabled, &c.credentials, &settings); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal([]byte(settings), &c.settings); err != nil {
			r.log().Warn("metadata: ignoring invalid provider settings", "provider", id, "err", err)
			c.settings = nil
		}
		cfg[id] = c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	prio := map[MediaType][]string{}
	rows, err = r.DB.QueryContext(ctx, `SELECT media_type, provider FROM metadata_provider_priority ORDER BY media_type, position`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var mt, p string
		if err := rows.Scan(&mt, &p); err != nil {
			rows.Close()
			return err
		}
		prio[MediaType(mt)] = append(prio[MediaType(mt)], p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	r.cfg, r.prio, r.live, r.loaded = cfg, prio, map[string]*liveProvider{}, true
	return nil
}

// config returns the stored configuration of a provider, or the default of one nobody touched yet.
// The caller holds r.mu and has loaded the configuration.
func (r *Registry) config(id string) storedConfig {
	if c, ok := r.cfg[id]; ok {
		return c
	}
	f := r.factory(id)
	return storedConfig{enabled: f != nil && f.Info.DefaultEnabled && !f.Info.RequiresCredentials}
}

// Config returns the stored configuration of a provider.
func (r *Registry) Config(ctx context.Context, id string) (ProviderConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.factory(id) == nil {
		return ProviderConfig{}, ErrUnknownProvider
	}
	if err := r.load(ctx); err != nil {
		return ProviderConfig{}, err
	}
	c := r.config(id)
	return ProviderConfig{Enabled: c.enabled, CredentialsSet: len(c.credentials) > 0, Settings: c.settings}, nil
}

// Update changes the configuration of a provider.
func (r *Registry) Update(ctx context.Context, id string, u ConfigUpdate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.factory(id)
	if f == nil {
		return ErrUnknownProvider
	}
	if err := r.load(ctx); err != nil {
		return err
	}
	c := r.config(id)
	if u.Enabled != nil {
		c.enabled = *u.Enabled
	}
	if u.Settings != nil {
		if err := validateSettings(u.Settings); err != nil {
			return err
		}
		if err := validateFields(f.Info, u.Settings); err != nil {
			return err
		}
		c.settings = u.Settings
	}
	if u.Credentials != nil {
		if *u.Credentials == "" {
			c.credentials = nil
		} else {
			c.credentials = r.Box.Seal([]byte(*u.Credentials), credContext(id))
		}
	}
	if c.enabled && f.Info.RequiresCredentials && len(c.credentials) == 0 {
		return &InvalidError{Msg: f.Info.Name + " needs credentials before it can be enabled"}
	}
	settings := c.settings
	if settings == nil {
		settings = map[string]any{}
	}
	js, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `
		INSERT INTO metadata_providers (id, enabled, credentials, settings, updated_at)
		VALUES (?, ?, ?, ?, datetime('now'))
		ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, credentials = excluded.credentials,
		    settings = excluded.settings, updated_at = excluded.updated_at`,
		id, c.enabled, c.credentials, string(js))
	if err != nil {
		return err
	}
	r.cfg[id] = c
	delete(r.suspended, id)
	delete(r.live, id) // rebuilt with the new credentials and rate on next use
	return nil
}

func credContext(id string) string { return "metadata:" + id }

func validateSettings(s map[string]any) error {
	if len(s) > 50 {
		return &InvalidError{Msg: "too many settings"}
	}
	if b, err := json.Marshal(s); err != nil || len(b) > 16<<10 {
		return &InvalidError{Msg: "settings are too large"}
	}
	num := func(key string, lo, hi float64) error {
		v, ok := s[key]
		if !ok {
			return nil
		}
		n, ok := v.(float64)
		if !ok || n < lo || n > hi {
			return &InvalidError{Msg: fmt.Sprintf("setting %s must be a number between %g and %g", key, lo, hi)}
		}
		return nil
	}
	for _, c := range []struct {
		key    string
		lo, hi float64
	}{{SettingRatePerSecond, 0.01, 100}, {SettingBurst, 1, 100}, {SettingCacheTTLHours, 0, 24 * 365}} {
		if err := num(c.key, c.lo, c.hi); err != nil {
			return err
		}
	}
	return nil
}

// validateFields checks the options a provider declares: the value must be one of the listed ones.
func validateFields(info Info, s map[string]any) error {
	for _, f := range info.SettingFields {
		v, ok := s[f.Name]
		if !ok {
			continue
		}
		str, isStr := v.(string)
		if !isStr || !f.Valid(str) {
			return &InvalidError{Msg: fmt.Sprintf("setting %s is not one of the allowed values", f.Name)}
		}
	}
	return nil
}

// Priority returns the providers that serve the media type in the order they are consulted:
// the configured ones first, then the rest in registration order.
func (r *Registry) Priority(ctx context.Context, mt MediaType) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	return r.priority(mt), nil
}

func (r *Registry) priority(mt MediaType) []string {
	var out []string
	for _, id := range r.prio[mt] {
		if f := r.factory(id); f != nil && f.Info.Supports(mt) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, f := range r.factories {
		if f.Info.Supports(mt) && !slices.Contains(out, f.Info.ID) {
			out = append(out, f.Info.ID)
		}
	}
	return out
}

// SetPriority stores the order of providers for a media type. ids may name only some providers;
// the others follow.
func (r *Registry) SetPriority(ctx context.Context, mt MediaType, ids []string) error {
	if !mt.Valid() {
		return &InvalidError{Msg: "media type must be book, manga or comic"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(ctx); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range ids {
		f := r.factory(id)
		switch {
		case f == nil:
			return &InvalidError{Msg: "unknown provider " + id}
		case !f.Info.Supports(mt):
			return &InvalidError{Msg: f.Info.Name + " does not support " + string(mt)}
		case seen[id]:
			return &InvalidError{Msg: "provider listed twice: " + id}
		}
		seen[id] = true
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_provider_priority WHERE media_type = ?`, string(mt)); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO metadata_provider_priority (media_type, provider, position) VALUES (?, ?, ?)`,
			string(mt), id, i); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.prio[mt] = slices.Clone(ids)
	return nil
}

// Active returns the providers to ask for a media type, highest priority first: enabled, with
// credentials if they need any, and creatable. Providers that fail to start are skipped and logged.
func (r *Registry) Active(ctx context.Context, mt MediaType) ([]Active, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	var out []Active
	for _, id := range r.priority(mt) {
		c := r.config(id)
		if !c.enabled || r.now().Before(r.suspended[id].until) {
			continue
		}
		lp := r.liveProvider(id)
		if lp == nil || lp.err != nil {
			continue
		}
		a := lp.Active
		if needsSeriesFallback(a.Info) {
			a = withSeriesFallback(a)
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *Registry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// suspension is why and how long a provider is left out of Active.
type suspension struct {
	until   time.Time
	blocked bool
	status  int
}

// Suspend takes a provider out of Active for cause.RetryAfter, e.g. after it rejected the
// credentials, so that a whole library of jobs does not run into the same error one by one. Changing
// the provider's configuration lifts the suspension.
func (r *Registry) Suspend(id string, cause RateLimitedError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.suspended == nil {
		r.suspended = map[string]suspension{}
	}
	r.suspended[id] = suspension{until: r.now().Add(cause.RetryAfter), blocked: cause.Blocked, status: cause.Status}
}

// Paused returns why an enabled provider is suspended, with the time that is left, or nil if it is
// not.
func (r *Registry) Paused(ctx context.Context, id string) (*RateLimitedError, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	sp := r.suspended[id]
	left := sp.until.Sub(r.now())
	if !r.config(id).enabled || left <= 0 {
		return nil, nil
	}
	return &RateLimitedError{URL: id, RetryAfter: left, Blocked: sp.blocked, Status: sp.status}, nil
}

// ProviderFor returns the started provider with the given ID, e.g. to pass it to the image fetcher (which
// asks it for image headers). It fails for unknown providers and for ones that cannot start.
func (r *Registry) ProviderFor(ctx context.Context, id string) (Provider, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	lp := r.liveProvider(id)
	if lp == nil {
		return nil, ErrUnknownProvider
	}
	if lp.err != nil {
		return nil, lp.err
	}
	return lp.Provider, nil
}

// liveProvider creates the provider on first use; the caller holds r.mu.
func (r *Registry) liveProvider(id string) *liveProvider {
	if lp, ok := r.live[id]; ok {
		return lp
	}
	f := r.factory(id)
	if f == nil {
		return nil
	}
	c := r.config(id)
	lp := &liveProvider{}
	r.live[id] = lp
	lp.Info = f.Info
	var creds string
	if len(c.credentials) > 0 {
		b, err := r.Box.Open(c.credentials, credContext(id))
		if err != nil {
			lp.err = fmt.Errorf("open credentials: %w", err)
			r.log().Error("metadata: cannot open provider credentials", "provider", id, "err", err)
			return lp
		}
		creds = string(b)
	}
	if f.Info.RequiresCredentials && creds == "" {
		lp.err = errors.New("credentials missing")
		return lp
	}
	rt := f.Info.Rate
	if v, ok := c.settings[SettingRatePerSecond].(float64); ok {
		rt.PerSecond = v
	}
	if v, ok := c.settings[SettingBurst].(float64); ok {
		rt.Burst = int(v)
	}
	ttl := cmpOr(f.Info.CacheTTL, 24*time.Hour)
	if v, ok := c.settings[SettingCacheTTLHours].(float64); ok {
		ttl = time.Duration(v * float64(time.Hour))
	}
	if r.cache == nil {
		r.cache = &Cache{DB: r.DB, Now: r.Now}
	}
	hc := r.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	lp.Client = &Client{Provider: id, HTTP: hc, Limiter: NewLimiter(rt), Cache: r.cache, TTL: ttl, Now: r.Now}
	p, err := f.New(Env{Client: lp.Client, Credentials: creds, Settings: c.settings})
	if err != nil {
		lp.err = err
		r.log().Error("metadata: cannot start provider", "provider", id, "err", err)
		return lp
	}
	lp.Provider = p
	lp.HasCredentials = creds != ""
	return lp
}

// Cache returns the response cache (for pruning).
func (r *Registry) Cache() *Cache {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = &Cache{DB: r.DB, Now: r.Now}
	}
	return r.cache
}
