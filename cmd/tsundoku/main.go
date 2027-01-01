// Command tsundoku starts the Tsundoku library server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/config"
	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/dictionary"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers"
	"github.com/tsundoku-shelf/tsundoku/internal/narration"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
	"github.com/tsundoku-shelf/tsundoku/internal/server"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
	"github.com/tsundoku-shelf/tsundoku/internal/version"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
	"github.com/tsundoku-shelf/tsundoku/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if len(os.Args) > 1 {
		if err := command(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("tsundoku stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	slog.Info("starting tsundoku", "version", version.Version)
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}

	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Authors spelled in another word order ("King, Stephen" and "Stephen King") are one author.
	if n, err := library.UnifyAuthorOrder(ctx, database, cfg.DataDir); err != nil {
		slog.Warn("unifying author names failed", "err", err)
	} else if n > 0 {
		slog.Info("authors unified", "merged", n)
	}

	// Scan all libraries at startup and then every ScanInterval. Scans only read new and changed
	// files, so this is cheap for libraries that did not change.
	gate := &library.Gate{} // keeps scans and file swaps of a conversion apart
	scanner := &library.Scanner{DB: database, DataDir: cfg.DataDir, Gate: gate}
	scans := library.NewManager(ctx, scanner, cfg.ScanInterval)

	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return err
	}

	// Offline dictionaries for the reader; installing one is a background download started by an admin.
	dicts := dictionary.New(ctx, cfg.DataDir, cfg.DictionaryURLs)
	dicts.SetFrequencyURLs(cfg.WordfreqURLs)
	dicts.SetAnnotationURLs(cfg.HintsURLs)
	dicts.StartAutoUpdate() // reinstalls dictionaries that a new version builds differently
	defer dicts.Close()

	// Metadata lookups run in background jobs once a scan has found something new. Providers
	// without a key start enabled; the others wait for an admin to set their key.
	meta := metadata.NewService(database, cfg.DataDir, box)
	providers.Register(meta.Registry)
	meta.RefreshInterval = cfg.MetadataRefreshInterval
	// Managed libraries get the metadata written into their EPUB and CBZ files and NFO files.
	wb := &writeback.Writer{DB: database, DataDir: cfg.DataDir}
	meta.Writeback = wb
	// Files of managed libraries are converted into the library's target format in the background:
	// new files found by a scan or imported from a download. Existing collections are not touched.
	conv := &convert.Service{
		DB: database, DataDir: cfg.DataDir, Gate: gate, Workers: cfg.ConvertWorkers, Timeout: cfg.ConvertTimeout,
		Writeback: func(ctx context.Context, bookID int64) error {
			if _, err := wb.WriteBook(ctx, bookID); err != nil && !writeback.IsSkipped(err) {
				return err
			}
			return nil
		},
	}
	scans.OnAdded = func(ctx context.Context, _ int64, ids []int64) {
		if _, err := conv.EnqueueBooks(ctx, ids); err != nil && ctx.Err() == nil {
			slog.Warn("queueing conversions failed", "err", err)
		}
	}
	if err := conv.Start(ctx); err != nil {
		return err
	}
	// New and changed files are checked for a duplicate cover in the background; nothing is removed by it.
	scans.AfterScan = func(ctx context.Context, libID int64) {
		meta.AfterScan(ctx, libID)
		conv.CheckAfterScan(ctx, libID)
	}
	// Organising a library (files moved to their template names, conversions queued) is started by hand.
	// Only the files of downloads are renamed by themselves, once their metadata is known.
	org := &organise.Service{DB: database, DataDir: cfg.DataDir, Gate: gate, Convert: conv, Context: ctx}
	// Approved requests are searched at the indexers, their releases handed to the download clients
	// and the downloads followed. Watched series get their new volumes requested once metadata says they are out.
	downloads := &requests.Service{Store: &requests.Store{DB: database, Box: box}, Scans: scans, Meta: meta, Convert: conv, DataDir: cfg.DataDir,
		Books: &library.BookService{DB: database, DataDir: cfg.DataDir, Gate: gate}}
	downloads.KickNaming = org.Kick
	meta.AfterSeriesRefresh = downloads.SeriesRefreshed
	meta.AfterLookup = func(context.Context, metadata.Target) { org.Kick() }
	meta.Start(ctx)
	var downloadsDone sync.WaitGroup
	downloadsDone.Add(1)
	go func() {
		defer downloadsDone.Done()
		downloads.Run(ctx)
	}()
	var namingDone sync.WaitGroup
	namingDone.Add(1)
	go func() {
		defer namingDone.Done()
		org.Run(ctx)
	}()
	go scans.Run(ctx)
	// Books scanned before cover colours existed get theirs in the background.
	go func() {
		if n, err := library.BackfillCoverColors(ctx, database, cfg.DataDir); err != nil && ctx.Err() == nil {
			slog.Warn("cover colours: backfill failed", "err", err)
		} else if n > 0 {
			slog.Info("cover colours: backfilled", "books", n)
		}
	}()
	// Manga and comic series without a picture get one cut from their cover.
	go func() {
		if n, err := library.BackfillGeneratedBanners(ctx, database, cfg.DataDir); err != nil && ctx.Err() == nil {
			slog.Warn("series pictures: backfill failed", "err", err)
		} else if n > 0 {
			slog.Info("series pictures: made from covers", "series", n)
		}
		// Pictures without a focal point (before it existed, or new) get one, so the shelf can crop around the motif.
		if n, err := library.RefreshBannerFocus(ctx, database, cfg.DataDir, 0, slog.Default()); err != nil && ctx.Err() == nil {
			slog.Warn("series pictures: focus backfill failed", "err", err)
		} else if n > 0 {
			slog.Info("series pictures: focal points worked out", "series", n)
		}
	}()
	// The page count comes from the file; books scanned before get it in the background.
	var pagesDone sync.WaitGroup
	pagesDone.Add(1)
	go func() {
		defer pagesDone.Done()
		n, skipped, err := library.BackfillPageCounts(ctx, database, slog.Default())
		if err != nil && ctx.Err() == nil {
			slog.Warn("page counts: backfill failed", "err", err)
		} else if n+skipped > 0 {
			slog.Info("page counts: read from files", "books", n, "skipped", skipped)
		}
	}()
	defer func() {
		stop() // cancel running scans and metadata jobs, also when the server failed to start
		scans.Wait()
		meta.Wait()
		conv.Wait()
		org.Wait()
		downloadsDone.Wait()
		namingDone.Wait()
		pagesDone.Wait()
		dicts.Wait()
	}()
	store := &auth.Store{DB: database, Box: box}
	setup := &auth.SetupToken{}
	hasUsers, err := store.HasUsers(ctx)
	if err != nil {
		return err
	}
	if !hasUsers {
		slog.Warn("no accounts yet: open Tsundoku in the browser and create the admin account with this setup token",
			"token", setup.Generate())
	}
	go purgeSessions(ctx, store)

	// Reading aloud with the optional voice service.
	var voice *speech.Service
	if cfg.VoiceURL != "" {
		voice = speech.New(cfg.VoiceURL, cfg.VoiceKey, cfg.DataDir, int64(cfg.VoiceCacheMB)<<20)
		slog.Info("voice service configured")
	}
	// Books read aloud ahead of time. Without a voice service the existing ones are only served.
	narrations := &narration.Service{DB: database, DataDir: cfg.DataDir, Speech: voice}
	if err := narrations.Start(ctx); err != nil {
		return err
	}
	defer func() {
		stop()
		narrations.Wait()
	}()

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Deps{
			DB: database, Dist: web.Dist(), Scans: scans, Metadata: meta, DataDir: cfg.DataDir,
			TrustedProxies: cfg.TrustedProxies, Setup: setup, Box: box, PublicURL: cfg.PublicURL,
			OIDC: cfg.OIDC, Downloads: downloads, Convert: conv, Organise: org, Gate: gate, Dictionaries: dicts,
			Speech:                  voice,
			Narration:               narrations,
			DisableKoboStoreProxy:   !cfg.KoboStoreProxy,
			AndroidCertFingerprints: cfg.AndroidCertFingerprints, AndroidPackage: cfg.AndroidPackage,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	slog.Info("tsundoku listening", "addr", cfg.Addr, "data", cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// purgeSessions deletes expired sessions once an hour.
func purgeSessions(ctx context.Context, store *auth.Store) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := store.PurgeExpiredSessions(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("purging expired sessions failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// command runs a maintenance subcommand instead of the server.
func command(args []string) error {
	switch args[0] {
	case "reset-password":
		if len(args) != 2 {
			return errors.New("usage: tsundoku reset-password <username>")
		}
		return resetPassword(args[1])
	case "reset-mfa":
		if len(args) != 2 {
			return errors.New("usage: tsundoku reset-mfa <username>")
		}
		return resetMFA(args[1])
	case "export-match-corpus":
		if len(args) > 2 {
			return errors.New("usage: tsundoku export-match-corpus [file]")
		}
		out := ""
		if len(args) == 2 {
			out = args[1]
		}
		return exportMatchCorpus(out)
	case "healthcheck":
		return healthcheck()
	case "version", "-v", "--version":
		fmt.Println("tsundoku", version.Version)
		return nil
	case "help", "-h", "--help":
		fmt.Println(`Usage:
  tsundoku                           start the server
  tsundoku reset-password <username> set a new random password and sign the user out everywhere
  tsundoku reset-mfa <username>      remove the user's passkeys, authenticator app and recovery codes
  tsundoku export-match-corpus [file] write the decided metadata matches as JSON (stdout by default)
  tsundoku healthcheck               exit 0 if the local server answers its health endpoint (for Docker)
  tsundoku version                   print the version`)
		return nil
	}
	return fmt.Errorf("unknown command %q (try: tsundoku help)", args[0])
}

// resetPassword is the way back in for an admin who lost their password.
func resetPassword(username string) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	store := &auth.Store{DB: database}
	ctx := context.Background()
	u, err := store.UserByName(ctx, username)
	if err != nil {
		return err
	}
	pw := auth.RandomPassword()
	if err := store.SetPassword(ctx, u.ID, pw, 0, true); err != nil {
		return err
	}
	fmt.Printf("New password for %s: %s\nAll sessions of this user were ended. Change the password after signing in.\n", u.Username, pw)
	return nil
}

// resetMFA removes all second factors of a user who lost them.
func resetMFA(username string) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	store := &auth.Store{DB: database}
	ctx := context.Background()
	u, err := store.UserByName(ctx, username)
	if err != nil {
		return err
	}
	if err := store.ResetMFA(ctx, u.ID); err != nil {
		return err
	}
	fmt.Printf("Removed all passkeys, the authenticator app and recovery codes of %s.\n", u.Username)
	return nil
}

// exportMatchCorpus writes the decided metadata matches with their queries and candidates as JSON,
// to replay the matching offline (see docs/metadata.md).
func exportMatchCorpus(file string) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	c, err := (&metadata.Service{DB: database}).ExportCorpus(context.Background(), 0)
	if err != nil {
		return err
	}
	w := os.Stdout
	if file != "" {
		if w, err = os.Create(file); err != nil {
			return err
		}
		defer w.Close()
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return err
	}
	if file != "" {
		fmt.Fprintf(os.Stderr, "Wrote %d cases to %s.\n", len(c.Cases), file)
	}
	return nil
}

// healthcheck probes the health endpoint of the server on this machine; the container image has no curl.
func healthcheck() error {
	addr := os.Getenv("TSUNDOKU_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("TSUNDOKU_ADDR %q: %w", addr, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/api/v1/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK || body.Status != "ok" {
		return fmt.Errorf("unhealthy: HTTP %d, status %q", resp.StatusCode, body.Status)
	}
	return nil
}
