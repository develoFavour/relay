package postgres_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/worker"
	"github.com/develoFavour/relay/sdk"
)

// BenchmarkHTTPExecutionEndToEnd measures the full local pipeline: HTTP
// start request, workflow/activity tasks through Postgres and a live worker
// pool, then polling the execution endpoint until it completes. It runs the
// API handler in-process over loopback via httptest.
func BenchmarkHTTPExecutionEndToEnd(b *testing.B) {
	st := newTestStore(b)
	log := chaosLogger()
	reg := engine.NewRegistry()
	if err := reg.RegisterWorkflow("bench.e2e", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Activity("bench.e2e.work", nil).Get(nil); err != nil {
			return nil, err
		}
		return "ok", nil
	}); err != nil {
		b.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("bench.e2e.work", func(context.Context, sdk.ActivityInput) (any, error) {
		return "done", nil
	}); err != nil {
		b.Fatalf("register activity: %v", err)
	}

	eng := engine.New(st, reg, log, engine.Config{})
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "bench-http-worker",
		Concurrency:  2,
		Lease:        5 * time.Second,
		PollInterval: 500 * time.Microsecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	poolDone := make(chan struct{})
	go func() {
		defer close(poolDone)
		pool.Run(ctx)
	}()
	b.Cleanup(func() {
		cancel()
		<-poolDone
	})

	srv := httptest.NewServer(api.New(eng, st, log, api.Config{}))
	b.Cleanup(srv.Close)
	client := srv.Client()
	const startBody = `{"workflow":"bench.e2e","version":1}`

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		resp, err := client.Post(srv.URL+"/api/v1/executions", "application/json", strings.NewReader(startBody))
		if err != nil {
			b.Fatalf("start request: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			b.Fatalf("read start response: %v", err)
		}
		if resp.StatusCode != http.StatusCreated {
			b.Fatalf("start status = %d, body = %s", resp.StatusCode, body)
		}
		var started struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &started); err != nil {
			b.Fatalf("decode start response: %v", err)
		}

		deadline := time.Now().Add(10 * time.Second)
		for {
			getResp, err := client.Get(srv.URL + "/api/v1/executions/" + started.Data.ID)
			if err != nil {
				b.Fatalf("get request: %v", err)
			}
			getBody, err := io.ReadAll(getResp.Body)
			getResp.Body.Close()
			if err != nil {
				b.Fatalf("read get response: %v", err)
			}
			if getResp.StatusCode != http.StatusOK {
				b.Fatalf("get status = %d, body = %s", getResp.StatusCode, getBody)
			}
			var fetched struct {
				Data struct {
					Status string `json:"status"`
					Error  string `json:"error"`
				} `json:"data"`
			}
			if err := json.Unmarshal(getBody, &fetched); err != nil {
				b.Fatalf("decode get response: %v", err)
			}
			if fetched.Data.Status == "completed" {
				break
			}
			if fetched.Data.Status == "failed" {
				b.Fatalf("execution failed: %s", fetched.Data.Error)
			}
			if time.Now().After(deadline) {
				b.Fatalf("execution stuck in status %q", fetched.Data.Status)
			}
			time.Sleep(250 * time.Microsecond)
		}
	}
}
