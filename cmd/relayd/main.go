// relayd is the Relay server: HTTP API plus the workflow/activity worker pool.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/examples/travel"
	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/chaos"
	"github.com/develoFavour/relay/internal/config"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/metrics"
	"github.com/develoFavour/relay/internal/store/postgres"
	"github.com/develoFavour/relay/internal/worker"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("relayd exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	handler, err := newLogHandler(os.Stdout, cfg.LogFormat, cfg.LogLevel)
	if err != nil {
		return err
	}
	log := slog.New(handler)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer db.Close()

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 30*time.Second)
	defer migrateCancel()
	if err := postgres.Migrate(migrateCtx, db); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	st := postgres.New(db)
	registry := engine.NewRegistry()
	if err := hello.Register(registry); err != nil {
		return fmt.Errorf("register example workflows: %w", err)
	}
	if err := travel.Register(registry); err != nil {
		return fmt.Errorf("register example workflows: %w", err)
	}
	// Create the chaos controller only when enabled: a nil *Controller
	// stored in the ChaosGate interface would not be nil.
	var chaosCtl *chaos.Controller
	if cfg.ChaosEnabled {
		chaosCtl = chaos.New()
	}

	m := metrics.New()
	engineCfg := engine.Config{ActivityTimeout: cfg.ActivityTimeout, Metrics: m}
	if chaosCtl != nil {
		engineCfg.Chaos = chaosCtl
	}
	eng := engine.New(st, registry, log, engineCfg)

	authSvc := auth.New(st, auth.Config{
		SessionTTL:  cfg.SessionTTL,
		AbsoluteTTL: cfg.SessionAbsoluteTTL,
	})
	if cfg.AdminEmail != "" && cfg.AdminPassword != "" {
		if _, err := authSvc.EnsureUser(ctx, cfg.AdminEmail, cfg.AdminPassword); err != nil {
			return fmt.Errorf("seed admin user: %w", err)
		}
		log.Info("admin account ready", "email", cfg.AdminEmail)
	}
	if cfg.APIToken == "" && cfg.AdminPassword == "" {
		log.Warn("no RELAY_API_TOKEN and no ADMIN_PASSWORD: the API is locked except for /health")
	}

	hostname, _ := os.Hostname()
	workerID := fmt.Sprintf("%s-%d", hostname, os.Getpid())
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     workerID,
		Concurrency:  cfg.WorkerCount,
		Lease:        cfg.LeaseDuration,
		PollInterval: cfg.PollInterval,
		Metrics:      m,
	})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		pool.Run(ctx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		runSessionHousekeeping(ctx, authSvc, log, time.Hour)
	}()

	apiCfg := api.Config{
		AllowedOrigins: cfg.CORSOrigins,
		Auth:           authSvc,
		SignupEnabled:  cfg.SignupEnabled,
		APIToken:       cfg.APIToken,
		Metrics:        m,
	}
	if chaosCtl != nil {
		apiCfg.Chaos = chaosCtl
	}
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.New(eng, st, log, apiCfg),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()

	log.Info("relayd started", "addr", cfg.HTTPAddr, "worker", workerID)

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
	case <-ctx.Done():
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "error", err)
	}
	wg.Wait()
	log.Info("relayd stopped")
	return nil
}

// runSessionHousekeeping periodically deletes expired auth sessions so the
// sessions table does not grow unboundedly.
func runSessionHousekeeping(ctx context.Context, authSvc *auth.Service, log *slog.Logger, interval time.Duration) {
	purge := func() {
		purgeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		n, err := authSvc.PurgeExpired(purgeCtx)
		if err != nil {
			if ctx.Err() == nil {
				log.Error("purge expired sessions", "error", err)
			}
			return
		}
		if n > 0 {
			log.Info("purged expired sessions", "count", n)
		}
	}

	purge()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}

// newLogHandler selects the log output format. JSON emits one object per
// line for log shippers; text stays readable for local development.
func newLogHandler(w io.Writer, format string, level slog.Level) (slog.Handler, error) {
	opts := &slog.HandlerOptions{Level: level}
	switch format {
	case "", "text":
		return slog.NewTextHandler(w, opts), nil
	case "json":
		return slog.NewJSONHandler(w, opts), nil
	default:
		return nil, fmt.Errorf("unknown log format %q", format)
	}
}
