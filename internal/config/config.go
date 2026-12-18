// Package config loads Relay's runtime configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the relayd runtime configuration.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	WorkerCount     int
	LeaseDuration   time.Duration
	PollInterval    time.Duration
	ActivityTimeout time.Duration
	ShutdownTimeout time.Duration
	LogLevel        slog.Level
	// LogFormat is "text" (default) or "json" for structured log output.
	LogFormat string
	// CORSOrigins are browser origins allowed to call the API.
	CORSOrigins []string
	// ChaosEnabled exposes the chaos control endpoints.
	ChaosEnabled bool
	// APIToken authenticates machine clients (empty disables bearer auth).
	APIToken string
	// AdminEmail/AdminPassword seed the dashboard account on boot.
	AdminEmail    string
	AdminPassword string
	// SignupEnabled allows self-serve account registration. Defaults to
	// true for the public demo; set false on private deployments.
	SignupEnabled bool
	// SessionTTL is the sliding session lifetime; SessionAbsoluteTTL caps it.
	SessionTTL         time.Duration
	SessionAbsoluteTTL time.Duration
}

// Load reads configuration from the environment, applying dev defaults.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:    envHTTPAddr(),
		DatabaseURL: env("DATABASE_URL", "postgres://relay:relay@localhost:55433/relay?sslmode=disable"),
		CORSOrigins: envList("CORS_ORIGINS", []string{"http://localhost:3000"}),
	}
	var err error
	if cfg.WorkerCount, err = envInt("WORKER_COUNT", 4); err != nil {
		return Config{}, err
	}
	if cfg.LeaseDuration, err = envDuration("LEASE_DURATION", 30*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.PollInterval, err = envDuration("POLL_INTERVAL", 500*time.Millisecond); err != nil {
		return Config{}, err
	}
	if cfg.ActivityTimeout, err = envDuration("ACTIVITY_TIMEOUT", 30*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = envDuration("SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.LogLevel, err = envLogLevel("LOG_LEVEL", slog.LevelInfo); err != nil {
		return Config{}, err
	}
	if cfg.LogFormat, err = envLogFormat("LOG_FORMAT", "text"); err != nil {
		return Config{}, err
	}
	if cfg.ChaosEnabled, err = envBool("CHAOS_ENABLED", false); err != nil {
		return Config{}, err
	}
	cfg.APIToken = env("RELAY_API_TOKEN", "")
	cfg.AdminEmail = env("ADMIN_EMAIL", "")
	cfg.AdminPassword = env("ADMIN_PASSWORD", "")
	if cfg.SignupEnabled, err = envBool("SIGNUP_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = envDuration("SESSION_TTL", 24*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.SessionAbsoluteTTL, err = envDuration("SESSION_ABSOLUTE_TTL", 30*24*time.Hour); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// envHTTPAddr prefers HTTP_ADDR, then the PORT variable set by most PaaS
// providers (Render, Heroku, Cloud Run), and falls back to :8080.
func envHTTPAddr() string {
	if v := env("HTTP_ADDR", ""); v != "" {
		return v
	}
	if port := env("PORT", ""); port != "" {
		return ":" + port
	}
	return ":8080"
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// envList reads a comma-separated list, trimming entries and dropping
// empties.
func envList(key string, fallback []string) []string {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func envInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("config %s: %w", key, err)
	}
	return v, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("config %s: %w", key, err)
	}
	return v, nil
}

func envBool(key string, fallback bool) (bool, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("config %s: %w", key, err)
	}
	return v, nil
}

func envLogFormat(key, fallback string) (string, error) {
	raw := strings.ToLower(strings.TrimSpace(env(key, fallback)))
	switch raw {
	case "text", "json":
		return raw, nil
	default:
		return "", fmt.Errorf("config %s: unknown format %q (want text or json)", key, raw)
	}
}

func envLogLevel(key string, fallback slog.Level) (slog.Level, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("config %s: unknown level %q", key, raw)
	}
}
