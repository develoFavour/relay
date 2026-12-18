package metrics_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/metrics"
)

func scrape(t *testing.T, m *metrics.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("scrape content-type = %q, want text/plain", ct)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read scrape: %v", err)
	}
	return string(body)
}

func assertLine(t *testing.T, body, line string) {
	t.Helper()
	for _, got := range strings.Split(body, "\n") {
		if strings.TrimSpace(got) == line {
			return
		}
	}
	t.Fatalf("missing metric line %q in exposition:\n%s", line, body)
}

func TestMetricsExposeRequiredSeries(t *testing.T) {
	t.Parallel()

	m := metrics.New()
	m.ExecutionFinished("hello", "completed")
	m.TaskClaimed("workflow")
	m.TaskClaimed("activity")
	m.ObserveTaskDuration("workflow", 25*time.Millisecond)
	m.TaskRetried("activity")
	m.AddLeasesExpired(2)
	m.AddLeasesExpired(1)
	m.AddLeasesExpired(0) // non-positive totals are ignored
	m.ObserveHTTPRequest("GET", "/api/v1/health", http.StatusOK, 10*time.Millisecond)

	body := scrape(t, m)
	lines := []string{
		`relay_executions_total{status="completed",workflow="hello"} 1`,
		`relay_tasks_claimed_total{kind="activity"} 1`,
		`relay_tasks_claimed_total{kind="workflow"} 1`,
		`relay_task_duration_seconds_count{kind="workflow"} 1`,
		`relay_task_retries_total{kind="activity"} 1`,
		`relay_leases_expired_total 3`,
		`relay_http_requests_total{method="GET",route="/api/v1/health",status="200"} 1`,
		`relay_http_request_duration_seconds_count{method="GET",route="/api/v1/health",status="200"} 1`,
		`go_goroutines`,
	}
	for _, line := range lines {
		if line == "go_goroutines" {
			if !strings.Contains(body, "\ngo_goroutines ") {
				t.Fatalf("missing go collector metric in exposition:\n%s", body)
			}
			continue
		}
		assertLine(t, body, line)
	}
}

func TestMetricsConcurrentRecordings(t *testing.T) {
	t.Parallel()

	m := metrics.New()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				m.TaskClaimed("workflow")
				m.ExecutionFinished("hello", "completed")
			}
		}()
	}
	wg.Wait()

	body := scrape(t, m)
	assertLine(t, body, `relay_tasks_claimed_total{kind="workflow"} 800`)
	assertLine(t, body, `relay_executions_total{status="completed",workflow="hello"} 800`)
}

func TestNilMetricsAreNoops(t *testing.T) {
	t.Parallel()

	var m *metrics.Metrics
	m.ExecutionFinished("hello", "completed")
	m.TaskClaimed("workflow")
	m.ObserveTaskDuration("workflow", time.Second)
	m.TaskRetried("workflow")
	m.AddLeasesExpired(3)
	m.ObserveHTTPRequest("GET", "/api/v1/health", http.StatusOK, time.Second)

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil metrics handler status = %d, want 404", rec.Code)
	}
}
