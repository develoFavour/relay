package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

const maxRequestIDLength = 128

type requestIDKey struct{}

// requestIDFromContext returns the request ID attached by withMiddleware.
func requestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// resolveRequestID reuses a caller-supplied ID when it is short and safe,
// otherwise generates a fresh UUID. Validating the incoming header keeps
// newlines and oversized values out of response headers and structured logs.
func resolveRequestID(provided string) string {
	if validRequestID(provided) {
		return provided
	}
	return uuid.NewString()
}

func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > maxRequestIDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return true
}

// methodLabel bounds the HTTP method label to standard methods so arbitrary
// client tokens cannot explode metric cardinality.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

// routeLabel maps a request path to a bounded route pattern for metric
// labels. Dynamic segments (execution IDs, signal names) are collapsed so
// every UUID does not create a new time series.
func routeLabel(path string) string {
	switch path {
	case "/metrics",
		"/api/v1/health",
		"/api/v1/stats",
		"/api/v1/workflows",
		"/api/v1/executions",
		"/api/v1/chaos",
		"/api/v1/auth/login",
		"/api/v1/auth/signup",
		"/api/v1/auth/logout",
		"/api/v1/auth/me",
		"/api/v1/auth/api-keys":
		return path
	}

	rest, ok := strings.CutPrefix(path, "/api/v1/executions/")
	if !ok {
		if strings.HasPrefix(path, "/api/v1/auth/api-keys/") {
			return "/api/v1/auth/api-keys/{id}"
		}
		return "other"
	}
	segments := strings.Split(rest, "/")
	switch {
	case len(segments) == 1 && segments[0] != "":
		return "/api/v1/executions/{id}"
	case len(segments) == 2 && segments[0] != "" && segments[1] == "events":
		return "/api/v1/executions/{id}/events"
	case len(segments) == 2 && segments[0] != "" && segments[1] == "cancel":
		return "/api/v1/executions/{id}/cancel"
	case len(segments) == 2 && segments[0] != "" && segments[1] == "stream":
		return "/api/v1/executions/{id}/stream"
	case len(segments) == 3 && segments[0] != "" && segments[1] == "signals" && segments[2] != "":
		return "/api/v1/executions/{id}/signals/{name}"
	default:
		return "other"
	}
}
