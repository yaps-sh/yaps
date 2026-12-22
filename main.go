package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/policy"
	"github.com/yaps-sh/yaps/internal/web"
)

const shutdownTimeout = 10 * time.Second

const githubOwner = "yaps-sh"
const githubRepo = "yaps"

//go:embed CHANGELOG.md
var changelog string

func main() {
	if err := run(); err != nil {
		slog.Error("application failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "config.toml", "Path to TOML config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	switch cmd := flag.Arg(0); cmd {
	case "":
	case "healthcheck":
		return web.CheckHealth(context.Background(), cfg.HTTP.ListenAddr)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	slog.SetDefault(
		slog.New(
			slog.NewTextHandler(
				os.Stdout, &slog.HandlerOptions{
					Level: cfg.LogLevel(),
				},
			),
		),
	)

	bld := build.Current()

	slog.Info(
		"starting yaps",
		"version", bld.Version,
		"commit", bld.Commit,
		"date", bld.Date,
	)

	slog.Info(
		"config",
		"database.path", cfg.Database.Path,
		"http.listen_addr", cfg.HTTP.ListenAddr,
		"http.base_url", cfg.HTTP.BaseURL,
		"http.site_name", cfg.SiteName(),
		"http.ratelimits.create.max_requests", cfg.HTTP.RateLimits.Create.MaxRequests,
		"http.ratelimits.create.window", cfg.HTTP.RateLimits.Create.Window,
		"http.ratelimits.signup.max_requests", cfg.HTTP.RateLimits.Signup.MaxRequests,
		"http.ratelimits.signup.window", cfg.HTTP.RateLimits.Signup.Window,
		"http.ratelimits.signin.max_requests", cfg.HTTP.RateLimits.Signin.MaxRequests,
		"http.ratelimits.signin.window", cfg.HTTP.RateLimits.Signin.Window,
		"accounts.signups", cfg.Accounts.Signups,
		"policies.enabled", cfg.Policies.Enabled,
		"policies.version", cfg.Policies.Version,
		"paste.id_length", cfg.Paste.IDLength,
		"paste.defaults.anonymous.expiry_length", cfg.Paste.Defaults.Anonymous.ExpiryLength,
		"paste.defaults.anonymous.max_size", cfg.Paste.Defaults.Anonymous.MaxSize,
		"paste.defaults.authenticated.expiry_length", cfg.Paste.Defaults.Authenticated.ExpiryLength,
		"paste.defaults.authenticated.max_size", cfg.Paste.Defaults.Authenticated.MaxSize,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var latestVersion string
	if !build.IsDev() {
		checkCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		latest, outdated, err := build.CheckLatest(checkCtx, http.DefaultClient, githubOwner, githubRepo, bld)
		cancel()
		latestVersion = latest
		switch {
		case err != nil:
			// The update check is informational only. A failure here (no outbound network,
			// GitHub outage, API rate limit) must never prevent the server from starting.
			slog.Warn("version check failed, continuing without it", "error", err)
		case outdated:
			slog.Warn(
				"newer version available",
				"current", bld.Version,
				"latest", latest,
				"url", "https://github.com/"+githubOwner+"/"+githubRepo+"/releases/latest",
			)
		default:
			slog.Info("version check ok", "version", bld.Version, "latest", latest)
		}
	} else {
		slog.Info("dev build, skipping version check")
	}

	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("create database: %w", err)
	}
	defer closeWithTimeout("database", db.Close)

	ogCache, err := ogimage.NewCache("data/ogimages", cfg.SiteName())
	if err != nil {
		return fmt.Errorf("create og image cache: %w", err)
	}

	pasteSvc := paste.New(db)
	deleteImages := func(id string) {
		if err := ogCache.Delete(id); err != nil {
			slog.Warn("ogimage: cache delete failed", "id", id, "err", err)
		}
	}
	pasteSvc.SetDeleteHook(deleteImages)
	go pasteSvc.StartReaper(ctx, 0)

	// Buffered view counts must be flushed after the HTTP server has drained (so
	// views recorded by in-flight requests aren't lost) and before the database
	// closes. The flusher gets its own context, cancelled by this defer, which
	// runs after srv.Shutdown has returned and before the database defer.
	flushCtx, stopFlusher := context.WithCancel(context.Background())
	viewsFlushed := make(chan struct{})
	go func() {
		defer close(viewsFlushed)
		pasteSvc.RunViewFlusher(flushCtx, 0)
	}()
	defer func() {
		stopFlusher()
		<-viewsFlushed
	}()

	accounts, err := newAccounts(ctx, db, cfg)
	if err != nil {
		return fmt.Errorf("set up accounts: %w", err)
	}
	if accounts != nil {
		accounts.SetPasteDeleteHook(deleteImages)
		go accounts.RunSweeper(ctx)
	}

	var policies *policy.Service
	if cfg.Policies.Enabled {
		if policies, err = policy.New(ctx, db, cfg, accounts != nil); err != nil {
			return fmt.Errorf("set up policies: %w", err)
		}
	}

	webHandler := web.NewHandler(pasteSvc, accounts, policies, cfg, bld, latestVersion, ogCache)

	srv := &http.Server{
		Addr:              cfg.HTTP.ListenAddr,
		Handler:           webHandler.Router(changelog, db.Ping),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("starting server", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("server failed: %w", err)
		}
	case <-ctx.Done():
		slog.Info("shutdown signal received, draining connections")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("server shutdown: %w", err)
		}
	}

	return nil
}

// newAccounts returns nil when nobody can have an account. Closing sign-ups
// doesn't lock out the people who already have one.
func newAccounts(ctx context.Context, db *database.Database, cfg *config.Config) (*account.Service, error) {
	if cfg.Accounts.Signups != config.SignupsOpen {
		exist, err := account.Exist(ctx, db)
		if err != nil || !exist {
			return nil, err
		}
		if err := cfg.PasskeySupport(); err != nil {
			slog.Warn("nobody can sign in, because passkeys don't work on this http.base_url", "err", err)
			return nil, nil
		}
	}
	return account.New(db, cfg.HTTP.BaseURL, cfg.SiteName())
}

func closeWithTimeout(name string, close func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := close(ctx); err != nil {
		slog.Error("error during shutdown", slog.String("component", name), slog.Any("err", err))
	}
}
