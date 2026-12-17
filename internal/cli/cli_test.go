package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/cli"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(api.New(engine.New(st, reg, log, engine.Config{}), st, log, api.Config{}))
	t.Cleanup(srv.Close)
	return srv
}

func run(t *testing.T, srv *httptest.Server, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cli.Run(append([]string{"-api", srv.URL}, args...), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestStartGetSignalCancel(t *testing.T) {
	t.Parallel()

	srv := newServer(t)

	code, out, errOut := run(t, srv, "start", "-workflow", "hello", "-version", "1", "-input", `{"name":"cli"}`)
	if code != 0 {
		t.Fatalf("start exit = %d, stderr = %s", code, errOut)
	}
	var started struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &started); err != nil {
		t.Fatalf("decode start output %q: %v", out, err)
	}
	if started.ID == "" {
		t.Fatal("start output has no id")
	}

	code, out, errOut = run(t, srv, "get", started.ID)
	if code != 0 || !strings.Contains(out, `"hello"`) {
		t.Fatalf("get = %d %q %q", code, out, errOut)
	}

	code, _, errOut = run(t, srv, "signal", started.ID, "approval", `{"approved":true}`)
	if code != 0 {
		t.Fatalf("signal exit = %d, stderr = %s", code, errOut)
	}

	code, out, _ = run(t, srv, "events", started.ID)
	if code != 0 || !strings.Contains(out, "SignalReceived") {
		t.Fatalf("events = %d %q", code, out)
	}

	code, out, _ = run(t, srv, "list")
	if code != 0 || !strings.Contains(out, started.ID) {
		t.Fatalf("list = %d %q", code, out)
	}

	code, out, _ = run(t, srv, "cancel", started.ID, "test cleanup")
	if code != 0 || !strings.Contains(out, `"cancelling"`) {
		t.Fatalf("cancel = %d %q", code, out)
	}
}

func TestBearerToken(t *testing.T) {
	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(api.New(engine.New(st, reg, log, engine.Config{}), st, log, api.Config{
		APIToken: "cli-token",
	}))
	t.Cleanup(srv.Close)

	t.Setenv("RELAY_API_TOKEN", "cli-token")
	if code, _, errOut := run(t, srv, "list"); code != 0 {
		t.Fatalf("authenticated list exit = %d, stderr = %s", code, errOut)
	}

	t.Setenv("RELAY_API_TOKEN", "wrong-token")
	if code, _, _ := run(t, srv, "list"); code != 1 {
		t.Fatalf("unauthenticated list exit = %d, want 1", code)
	}
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()

	srv := newServer(t)
	if code, _, _ := run(t, srv); code != 2 {
		t.Fatalf("no command exit = %d, want 2", code)
	}
	if code, _, _ := run(t, srv, "start"); code != 2 {
		t.Fatalf("start without workflow exit = %d, want 2", code)
	}
	if code, _, _ := run(t, srv, "wat"); code != 2 {
		t.Fatalf("unknown command exit = %d, want 2", code)
	}
	if code, _, _ := run(t, srv, "signal", "only-one-arg"); code != 2 {
		t.Fatalf("signal without name exit = %d, want 2", code)
	}
}
