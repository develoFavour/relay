package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/develoFavour/relay/internal/metrics"
	"github.com/google/uuid"
)

func TestRequestIDMiddleware(t *testing.T) {
	t.Parallel()

	h := newHandler(t)

	rec := do(t, h, http.MethodGet, "/api/v1/health", "", nil)
	generated := rec.Header().Get("X-Request-Id")
	if _, err := uuid.Parse(generated); err != nil {
		t.Fatalf("generated X-Request-Id = %q, want UUID: %v", generated, err)
	}
	second := do(t, h, http.MethodGet, "/api/v1/health", "", nil).Header().Get("X-Request-Id")
	if second == generated {
		t.Fatalf("two requests shared request ID %q", generated)
	}

	const provided = "trace-123.abc:def_ghi"
	rec = do(t, h, http.MethodGet, "/api/v1/health", "", func(r *http.Request) {
		r.Header.Set("X-Request-Id", provided)
	})
	if got := rec.Header().Get("X-Request-Id"); got != provided {
		t.Fatalf("supplied X-Request-Id = %q, want %q", got, provided)
	}

	for _, bad := range []string{"has space", "semi;colon", strings.Repeat("a", maxRequestIDLengthForTest+1)} {
		rec = do(t, h, http.MethodGet, "/api/v1/health", "", func(r *http.Request) {
			r.Header.Set("X-Request-Id", bad)
		})
		got := rec.Header().Get("X-Request-Id")
		if got == bad {
			t.Fatalf("unsafe X-Request-Id %q was echoed", bad)
		}
		if _, err := uuid.Parse(got); err != nil {
			t.Fatalf("replacement X-Request-Id = %q, want UUID: %v", got, err)
		}
	}
}

// maxRequestIDLengthForTest mirrors the middleware's 128-character bound.
const maxRequestIDLengthForTest = 128

func scrapeMetrics(t *testing.T, m *metrics.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics scrape status = %d", rec.Code)
	}
	return rec.Body.String()
}

func TestMetricsEndpointIsPublicAndRecordsRequests(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)

	// /metrics is scrapeable without a session or bearer token.
	rec := do(t, h, http.MethodGet, "/metrics", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("metrics content-type = %q, want text/plain", ct)
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("metrics response missing X-Request-Id")
	}

	// An unauthenticated health check and a rejected protected call are both
	// observed by the HTTP histogram using normalized route labels.
	if rec := do(t, h, http.MethodGet, "/api/v1/health", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated executions status = %d, want 401", rec.Code)
	}

	body := scrapeMetricsFromHandler(t, h)
	for _, line := range []string{
		`relay_http_requests_total{method="GET",route="/api/v1/health",status="200"} 1`,
		`relay_http_request_duration_seconds_count{method="GET",route="/api/v1/health",status="200"} 1`,
		`relay_http_requests_total{method="GET",route="/api/v1/executions",status="401"} 1`,
	} {
		if !containsLine(body, line) {
			t.Fatalf("missing %q in metrics:\n%s", line, body)
		}
	}
}

func TestMetricsRouteLabelsCollapseIDs(t *testing.T) {
	t.Parallel()

	h, m := newHandlerWithMetrics(t)
	id := uuid.NewString()

	if rec := do(t, h, http.MethodGet, "/api/v1/executions/"+id, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown execution status = %d, want 404", rec.Code)
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/executions/"+id+"/cancel", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown cancel status = %d, want 404", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/not/a/relay/route", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d, want 404", rec.Code)
	}

	body := scrapeMetrics(t, m)
	if strings.Contains(body, id) {
		t.Fatalf("raw execution ID leaked into metric labels:\n%s", body)
	}
	for _, line := range []string{
		`relay_http_requests_total{method="GET",route="/api/v1/executions/{id}",status="404"} 1`,
		`relay_http_requests_total{method="POST",route="/api/v1/executions/{id}/cancel",status="404"} 1`,
		`relay_http_requests_total{method="GET",route="other",status="404"} 1`,
	} {
		if !containsLine(body, line) {
			t.Fatalf("missing %q in metrics:\n%s", line, body)
		}
	}
}

func containsLine(body, want string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// scrapeMetricsFromHandler scrapes a handler whose metrics registry is
// private by going through its public /metrics route.
func scrapeMetricsFromHandler(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/metrics", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics scrape status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}
