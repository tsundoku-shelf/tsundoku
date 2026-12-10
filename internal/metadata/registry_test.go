package metadata_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

func TestRegistryCredentialsAreSealed(t *testing.T) {
	conn, dir := openDB(t)
	box, _ := secrets.Load(dir)
	r := metadata.NewRegistry(conn, box)
	f := metadatatest.New("hardcover")
	f.NeedsCredentials = true
	r.Register(f.Factory())
	ctx := context.Background()
	on := true

	var inv *metadata.InvalidError
	if err := r.Update(ctx, "hardcover", metadata.ConfigUpdate{Enabled: &on}); !errors.As(err, &inv) {
		t.Fatalf("enabling without credentials: %v", err)
	}
	if err := r.Update(ctx, "nope", metadata.ConfigUpdate{}); !errors.Is(err, metadata.ErrUnknownProvider) {
		t.Fatalf("unknown: %v", err)
	}
	key := "secret-api-key-123"
	if err := r.Update(ctx, "hardcover", metadata.ConfigUpdate{Enabled: &on, Credentials: &key,
		Settings: map[string]any{"rate_per_second": 2.0}}); err != nil {
		t.Fatal(err)
	}

	var raw []byte
	conn.QueryRow(`SELECT credentials FROM metadata_providers WHERE id = 'hardcover'`).Scan(&raw)
	if len(raw) == 0 || bytes.Contains(raw, []byte(key)) {
		t.Fatalf("credentials stored as %q", raw)
	}
	if plain, err := box.Open(raw, "metadata:hardcover"); err != nil || string(plain) != key {
		t.Fatalf("open: %q %v", plain, err)
	}
	if _, err := box.Open(raw, "metadata:other"); err == nil {
		t.Error("sealed value can be moved to another provider")
	}

	// A fresh registry (restart) finds everything and hands the plain key to the factory only.
	r2 := metadata.NewRegistry(conn, box)
	f2 := metadatatest.New("hardcover")
	f2.NeedsCredentials = true
	r2.Register(f2.Factory())
	cfg, err := r2.Config(ctx, "hardcover")
	if err != nil || !cfg.Enabled || !cfg.CredentialsSet || cfg.Settings["rate_per_second"] != 2.0 {
		t.Fatalf("%+v %v", cfg, err)
	}
	act, err := r2.Active(ctx, metadata.MediaManga)
	if err != nil || len(act) != 1 || f2.Credentials != key {
		t.Fatalf("active %v %v, credentials %q", act, err, f2.Credentials)
	}

	// Removing the credentials disables nothing by itself, but the provider is no longer usable.
	empty := ""
	if err := r2.Update(ctx, "hardcover", metadata.ConfigUpdate{Credentials: &empty}); !errors.As(err, &inv) {
		t.Fatalf("clearing credentials of an enabled provider: %v", err)
	}
	off := false
	if err := r2.Update(ctx, "hardcover", metadata.ConfigUpdate{Enabled: &off, Credentials: &empty}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := r2.Config(ctx, "hardcover"); cfg.CredentialsSet || cfg.Enabled {
		t.Errorf("%+v", cfg)
	}
	if act, _ := r2.Active(ctx, metadata.MediaManga); len(act) != 0 {
		t.Errorf("disabled provider is active")
	}

	for _, bad := range []map[string]any{{"rate_per_second": "fast"}, {"burst": 0.0}, {"cache_ttl_hours": -1.0}} {
		if err := r2.Update(ctx, "hardcover", metadata.ConfigUpdate{Settings: bad}); !errors.As(err, &inv) {
			t.Errorf("settings %v accepted: %v", bad, err)
		}
	}
}

func TestRegistryPriority(t *testing.T) {
	conn, dir := openDB(t)
	box, _ := secrets.Load(dir)
	r := metadata.NewRegistry(conn, box)
	ctx := context.Background()
	mangaOnly := metadatatest.New("mangadex")
	mangaOnly.Media = []metadata.MediaType{metadata.MediaManga}
	for _, f := range []*metadatatest.Fake{metadatatest.New("a"), mangaOnly, metadatatest.New("c")} {
		r.Register(f.Factory())
		on := true
		r.Update(ctx, f.ID, metadata.ConfigUpdate{Enabled: &on})
	}
	order := func(mt metadata.MediaType) []string {
		o, err := r.Priority(ctx, mt)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if got := order(metadata.MediaBook); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Errorf("default book order %v", got)
	}
	if err := r.SetPriority(ctx, metadata.MediaManga, []string{"c", "mangadex"}); err != nil {
		t.Fatal(err)
	}
	if got := order(metadata.MediaManga); len(got) != 3 || got[0] != "c" || got[1] != "mangadex" || got[2] != "a" {
		t.Errorf("manga order %v", got)
	}
	if got := order(metadata.MediaBook); got[0] != "a" {
		t.Errorf("another media type changed: %v", got)
	}
	var inv *metadata.InvalidError
	if err := r.SetPriority(ctx, metadata.MediaBook, []string{"mangadex"}); !errors.As(err, &inv) {
		t.Errorf("a provider without book support in the book list: %v", err)
	}
	if err := r.SetPriority(ctx, metadata.MediaBook, []string{"a", "a"}); !errors.As(err, &inv) {
		t.Errorf("duplicate: %v", err)
	}
	if err := r.SetPriority(ctx, "audiobook", nil); !errors.As(err, &inv) {
		t.Errorf("media type: %v", err)
	}
	// Persisted.
	r2 := metadata.NewRegistry(conn, box)
	for _, f := range []*metadatatest.Fake{metadatatest.New("a"), mangaOnly, metadatatest.New("c")} {
		r2.Register(f.Factory())
	}
	if o, _ := r2.Priority(ctx, metadata.MediaManga); o[0] != "c" {
		t.Errorf("after restart: %v", o)
	}
	act, _ := r.Active(ctx, metadata.MediaManga)
	if len(act) != 3 || act[0].Info.ID != "c" {
		t.Errorf("active order: %v", act)
	}
}

func TestRegistryDefaultEnabled(t *testing.T) {
	conn, dir := openDB(t)
	box, _ := secrets.Load(dir)
	ctx := context.Background()
	newRegistry := func() *metadata.Registry {
		r := metadata.NewRegistry(conn, box)
		open := metadatatest.New("open")
		open.EnabledByDefault = true
		keyed := metadatatest.New("keyed")
		keyed.NeedsCredentials, keyed.EnabledByDefault = true, true // never on without a key
		r.Register(open.Factory())
		r.Register(keyed.Factory())
		r.Register(metadatatest.New("off").Factory())
		return r
	}
	r := newRegistry()
	for id, want := range map[string]bool{"open": true, "keyed": false, "off": false} {
		if cfg, err := r.Config(ctx, id); err != nil || cfg.Enabled != want {
			t.Errorf("%s: enabled %v, want %v (%v)", id, cfg.Enabled, want, err)
		}
	}
	act, err := r.Active(ctx, metadata.MediaBook)
	if err != nil || len(act) != 1 || act[0].Info.ID != "open" {
		t.Fatalf("active %v %v", act, err)
	}

	// Changing another setting keeps the default; switching it off sticks, also after a restart.
	if err := r.Update(ctx, "open", metadata.ConfigUpdate{Settings: map[string]any{"burst": 2.0}}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := r.Config(ctx, "open"); !cfg.Enabled {
		t.Error("a settings change must not switch the provider off")
	}
	off := false
	if err := r.Update(ctx, "open", metadata.ConfigUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := newRegistry().Config(ctx, "open"); cfg.Enabled {
		t.Error("an admin's choice to switch it off was forgotten")
	}
	if act, _ := newRegistry().Active(ctx, metadata.MediaBook); len(act) != 0 {
		t.Errorf("active %v", act)
	}
}

func TestRegistryValidatesSettingFields(t *testing.T) {
	conn, dir := openDB(t)
	box, _ := secrets.Load(dir)
	r := metadata.NewRegistry(conn, box)
	fac := metadatatest.New("shop").Factory()
	fac.Info.SettingFields = []metadata.SettingField{{Name: "domain", Default: "a.com",
		Options: []metadata.SettingOption{{Value: "a.com"}, {Value: "b.de"}}}}
	r.Register(fac)
	ctx := context.Background()
	var inv *metadata.InvalidError
	for _, bad := range []any{"evil.com", 3.0, nil} {
		if err := r.Update(ctx, "shop", metadata.ConfigUpdate{Settings: map[string]any{"domain": bad}}); !errors.As(err, &inv) {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
	if err := r.Update(ctx, "shop", metadata.ConfigUpdate{Settings: map[string]any{"domain": "b.de", "burst": 2.0}}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := r.Config(ctx, "shop"); cfg.Settings["domain"] != "b.de" {
		t.Errorf("%v", cfg.Settings)
	}
}
