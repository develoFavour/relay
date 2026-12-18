package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/chaos"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/metrics"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/internal/worker"
)

func newHandler(t *testing.T) http.Handler {
	t.Helper()
	h, _ := newHandlerWithMetrics(t)
	return h
}

func newHandlerWithMetrics(t *testing.T) (http.Handler, *metrics.Metrics) {
	t.Helper()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	eng := engine.New(st, reg, log, engine.Config{Metrics: m})
	return api.New(eng, st, log, api.Config{Chaos: chaos.New(), Metrics: m}), m
}

func serve(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestStartAndFetchExecution(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodPost, "/api/v1/executions",
		`{"workflow":"hello","version":1,"input":{"name":"api"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body)
	}

	var started struct {
		Data struct {
			ID       string `json:"id"`
			Workflow string `json:"workflow"`
			Status   string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	if started.Data.ID == "" || started.Data.Workflow != "hello" {
		t.Fatalf("unexpected start response: %+v", started.Data)
	}

	rec = serve(t, h, http.MethodGet, "/api/v1/executions/"+started.Data.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body = %s", rec.Code, rec.Body)
	}
	var fetched struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("decode get response: %v", err)
	}
	if fetched.Data.ID != started.Data.ID {
		t.Fatalf("id mismatch: %s != %s", fetched.Data.ID, started.Data.ID)
	}

	rec = serve(t, h, http.MethodGet, "/api/v1/executions/"+started.Data.ID+"/events", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("events status = %d, body = %s", rec.Code, rec.Body)
	}
	var events struct {
		Data []struct {
			Seq  int64  `json:"seq"`
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &events); err != nil {
		t.Fatalf("decode events response: %v", err)
	}
	if len(events.Data) != 1 || events.Data[0].Type != "ExecutionStarted" {
		t.Fatalf("unexpected events: %+v", events.Data)
	}
}

func TestStartRejectsBadRequests(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	tests := []struct{ name, body string }{
		{"invalid json", `{"workflow":`},
		{"unknown field", `{"workflow":"hello","version":1,"bogus":true}`},
		{"unregistered workflow", `{"workflow":"nope","version":1}`},
		{"missing workflow", `{"version":1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, h, http.MethodPost, "/api/v1/executions", tt.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body)
			}
		})
	}
}

func TestGetUnknownExecution(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodGet, "/api/v1/executions/99999999-9999-9999-9999-999999999999", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestCancelExecution(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodPost, "/api/v1/executions",
		`{"workflow":"hello","version":1,"input":{"name":"api"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}

	rec = serve(t, h, http.MethodPost, "/api/v1/executions/"+started.Data.ID+"/cancel", `{"reason":"test"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, body = %s", rec.Code, rec.Body)
	}
	var cancelled struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelled); err != nil {
		t.Fatalf("decode cancel response: %v", err)
	}
	if cancelled.Data.Status != "cancelling" {
		t.Fatalf("status = %q, want cancelling", cancelled.Data.Status)
	}
}

func TestSignalExecution(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodPost, "/api/v1/executions", `{"workflow":"hello","version":1}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	path := "/api/v1/executions/" + started.Data.ID + "/signals/approval"

	rec = serve(t, h, http.MethodPost, path, `{"approved":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("signal status = %d, body = %s", rec.Code, rec.Body)
	}
	rec = serve(t, h, http.MethodGet, "/api/v1/executions/"+started.Data.ID+"/events", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SignalReceived") {
		t.Fatalf("events = %d %s, want SignalReceived", rec.Code, rec.Body)
	}

	// Invalid JSON payloads are rejected.
	rec = serve(t, h, http.MethodPost, path, `not-json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid signal status = %d, want 400", rec.Code)
	}

	// Unknown executions are 404.
	rec = serve(t, h, http.MethodPost, "/api/v1/executions/99999999-9999-9999-9999-999999999999/signals/x", `{}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown execution status = %d, want 404", rec.Code)
	}
}

func TestStreamExecution(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{})

	// Run the workers so the execution actually advances while streaming.
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "sse-worker",
		Concurrency:  1,
		Lease:        time.Minute,
		PollInterval: 5 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	srv := httptest.NewServer(api.New(eng, st, log, api.Config{}))
	t.Cleanup(srv.Close)

	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: hello.WorkflowName,
		Version:  hello.WorkflowVersion,
		Input:    json.RawMessage(`{"name":"sse"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+"/api/v1/executions/"+exec.ID.String()+"/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"ExecutionStarted", "ActivityScheduled", "ActivityCompleted",
		"WorkflowCompleted", "event: end",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("stream is missing %q:\n%s", want, text)
		}
	}
}

func TestCORS(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := api.New(engine.New(st, reg, log, engine.Config{}), st, log,
		api.Config{AllowedOrigins: []string{"http://localhost:3000"}})

	// A preflight from an allowed origin is answered with CORS headers.
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/executions", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("allow-origin = %q", got)
	}

	// A different origin gets no CORS grant.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("allow-origin = %q for a disallowed origin", got)
	}
}

func TestStatsEndpoint(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	// Start one execution so the counts are non-zero.
	rec := serve(t, h, http.MethodPost, "/api/v1/executions", `{"workflow":"hello","version":1}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body)
	}

	rec = serve(t, h, http.MethodGet, "/api/v1/stats", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d, body = %s", rec.Code, rec.Body)
	}
	var stats struct {
		Data struct {
			ExecutionsByStatus map[string]int64 `json:"executionsByStatus"`
			PendingTasksByKind map[string]int64 `json:"pendingTasksByKind"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Data.ExecutionsByStatus["pending"] != 1 {
		t.Fatalf("executions by status = %v, want one pending", stats.Data.ExecutionsByStatus)
	}
	if stats.Data.PendingTasksByKind["workflow"] != 1 {
		t.Fatalf("pending tasks = %v, want one workflow", stats.Data.PendingTasksByKind)
	}
}

func TestChaosEndpoints(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodGet, "/api/v1/chaos", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get chaos status = %d, body = %s", rec.Code, rec.Body)
	}

	rec = serve(t, h, http.MethodPost, "/api/v1/chaos", `{"failActivities":2,"activityDelayMs":100}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set chaos status = %d, body = %s", rec.Code, rec.Body)
	}
	var got struct {
		Data struct {
			FailActivities  int   `json:"failActivities"`
			ActivityDelayMs int64 `json:"activityDelayMs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode chaos response: %v", err)
	}
	if got.Data.FailActivities != 2 || got.Data.ActivityDelayMs != 100 {
		t.Fatalf("unexpected chaos state: %+v", got.Data)
	}

	// Unknown fields are rejected like every other endpoint.
	rec = serve(t, h, http.MethodPost, "/api/v1/chaos", `{"bogus":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid chaos body status = %d, want 400", rec.Code)
	}
}

func TestHealth(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodGet, "/api/v1/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestWorkflowsListsRegisteredVersions(t *testing.T) {
	t.Parallel()

	h := newHandler(t)
	rec := serve(t, h, http.MethodGet, "/api/v1/workflows", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("workflows status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data []struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode workflows: %v", err)
	}
	if len(body.Data) != 1 || body.Data[0].Name != "hello" || body.Data[0].Version != 1 {
		t.Fatalf("unexpected workflows: %+v", body.Data)
	}
}
