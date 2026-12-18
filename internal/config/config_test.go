package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	// Ensure neither variable leaks in from the developer's environment.
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("PORT", "")
	t.Setenv("SIGNUP_ENABLED", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.WorkerCount != 4 {
		t.Fatalf("WorkerCount = %d, want 4", cfg.WorkerCount)
	}
	if !cfg.SignupEnabled {
		t.Fatal("SignupEnabled = false, want true by default for the public demo")
	}
}

func TestLoadCanDisableSignup(t *testing.T) {
	t.Setenv("SIGNUP_ENABLED", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SignupEnabled {
		t.Fatal("SignupEnabled = true, want false")
	}
}

func TestLoadUsesPORTWhenHTTPAddrUnset(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("PORT", "10000")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":10000" {
		t.Fatalf("HTTPAddr = %q, want :10000", cfg.HTTPAddr)
	}
}

func TestLoadPrefersHTTPAddrOverPORT(t *testing.T) {
	t.Setenv("HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("PORT", "10000")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Fatalf("HTTPAddr = %q, want 127.0.0.1:9090", cfg.HTTPAddr)
	}
}
