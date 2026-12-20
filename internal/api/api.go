// Package api exposes Relay over HTTP using the standard library router.
package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/chaos"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/metrics"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
)

const (
	maxBodyBytes = 1 << 20 // 1 MiB

	// ssePollInterval is how often an idle stream checks for new events.
	// Postgres LISTEN/NOTIFY can replace this behind the same endpoint.
	ssePollInterval = 250 * time.Millisecond
	// sseBatchSize caps events per poll.
	sseBatchSize = 200
	// sseKeepAlive keeps proxies from closing an idle stream.
	sseKeepAlive = 15 * time.Second
)

// Server holds the HTTP dependencies.
type Server struct {
	engine         *engine.Engine
	store          store.Store
	chaos          *chaos.Controller
	auth           *auth.Service
	signupEnabled  bool
	apiToken       string
	allowedOrigins []string
	log            *slog.Logger
	metrics        *metrics.Metrics
}

// Config tunes the HTTP server.
type Config struct {
	// AllowedOrigins enables CORS for browser clients when non-empty.
	AllowedOrigins []string
	// Chaos enables the chaos control endpoints when non-nil.
	Chaos *chaos.Controller
	// Auth enables session authentication when non-nil.
	Auth *auth.Service
	// SignupEnabled allows POST /api/v1/auth/signup when Auth is set.
	SignupEnabled bool
	// APIToken authenticates machine clients via a bearer token.
	APIToken string
	// Metrics receives HTTP and execution metrics. When nil, the API
	// builds a private registry so /metrics still works for this server.
	Metrics *metrics.Metrics
}

// New builds the HTTP handler with all routes and middleware.
func New(eng *engine.Engine, st store.Store, log *slog.Logger, cfg Config) http.Handler {
	m := cfg.Metrics
	if m == nil {
		m = metrics.New()
	}
	s := &Server{
		engine:         eng,
		store:          st,
		log:            log,
		chaos:          cfg.Chaos,
		auth:           cfg.Auth,
		signupEnabled:  cfg.SignupEnabled,
		apiToken:       cfg.APIToken,
		allowedOrigins: cfg.AllowedOrigins,
		metrics:        m,
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.Handler())
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/stats", s.handleStats)
	mux.HandleFunc("GET /api/v1/workflows", s.handleWorkflows)
	mux.HandleFunc("POST /api/v1/executions", s.handleStart)
	mux.HandleFunc("GET /api/v1/executions", s.handleList)
	mux.HandleFunc("GET /api/v1/executions/{id}", s.handleGet)
	mux.HandleFunc("GET /api/v1/executions/{id}/events", s.handleEvents)
	mux.HandleFunc("POST /api/v1/executions/{id}/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/v1/executions/{id}/signals/{name}", s.handleSignal)
	mux.HandleFunc("GET /api/v1/executions/{id}/stream", s.handleStream)
	if s.auth != nil {
		mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
		mux.HandleFunc("POST /api/v1/auth/signup", s.handleSignup)
		mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
		mux.HandleFunc("GET /api/v1/auth/me", s.handleMe)
		mux.HandleFunc("GET /api/v1/auth/api-keys", s.handleListAPIKeys)
		mux.HandleFunc("POST /api/v1/auth/api-keys", s.handleCreateAPIKey)
		mux.HandleFunc("DELETE /api/v1/auth/api-keys/{id}", s.handleRevokeAPIKey)
	}
	if s.chaos != nil {
		mux.HandleFunc("GET /api/v1/chaos", s.handleGetChaos)
		mux.HandleFunc("POST /api/v1/chaos", s.handleSetChaos)
	}

	var handler http.Handler = mux
	if s.auth != nil || s.apiToken != "" {
		handler = s.requireAuth(handler)
	}
	if len(cfg.AllowedOrigins) > 0 {
		handler = withCORS(cfg.AllowedOrigins, handler)
	}
	return s.withMiddleware(handler)
}

// withCORS allows browser clients from the configured origins. Only
// listed origins get a header; others are treated as cross-origin
// requests the browser will block.
func withCORS(origins []string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		allowed[strings.TrimSpace(o)] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; ok && origin != "" {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Idempotency-Key")
			h.Set("Access-Control-Expose-Headers", "X-Request-Id, X-Next-Cursor")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "database unreachable")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.Stats(r.Context(), userScope(r))
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusOK, stats)
}

// handleWorkflows lists the workflows this server can start.
func (s *Server) handleWorkflows(w http.ResponseWriter, _ *http.Request) {
	writeData(w, http.StatusOK, s.engine.Workflows())
}

type startRequest struct {
	Workflow       string          `json:"workflow"`
	Version        int             `json:"version"`
	Input          json.RawMessage `json:"input"`
	IdempotencyKey string          `json:"idempotencyKey"`
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req startRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}

	idempKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idempKey == "" {
		idempKey = strings.TrimSpace(req.IdempotencyKey)
	}
	if len(idempKey) > 256 {
		writeError(w, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be at most 256 characters")
		return
	}

	exec, created, err := s.engine.StartIdempotent(r.Context(), engine.StartRequest{
		Workflow:       req.Workflow,
		Version:        req.Version,
		Input:          req.Input,
		IdempotencyKey: idempKey,
		OwnerID:        executionOwner(r),
	})
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeData(w, status, toExecutionResponse(exec))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	storeQuery := store.ListExecutionsQuery{OwnerID: userScope(r)}

	if rawStatus := strings.TrimSpace(q.Get("status")); rawStatus != "" && rawStatus != "all" {
		st := domain.ExecutionStatus(rawStatus)
		if !isValidExecutionStatus(st) {
			writeError(w, http.StatusBadRequest, "invalid_query", "unknown status filter")
			return
		}
		storeQuery.Status = st
	}

	limit := 50
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_query", "limit must be a positive integer")
			return
		}
		if parsed > 200 {
			parsed = 200
		}
		limit = parsed
	}
	storeQuery.Limit = limit + 1

	if rawCursor := strings.TrimSpace(q.Get("cursor")); rawCursor != "" {
		createdAt, id, err := decodeListCursor(rawCursor)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_query", "invalid cursor")
			return
		}
		storeQuery.CursorCreatedAt = createdAt
		storeQuery.CursorID = id
	}

	execs, err := s.store.ListExecutions(r.Context(), storeQuery)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}

	var nextCursor string
	if len(execs) > limit {
		execs = execs[:limit]
		last := execs[len(execs)-1]
		nextCursor = encodeListCursor(last.CreatedAt, last.ID)
	}

	out := make([]executionResponse, len(execs))
	for i, e := range execs {
		out[i] = toExecutionResponse(e)
	}
	if nextCursor != "" {
		w.Header().Set("X-Next-Cursor", nextCursor)
		writeDataWithMeta(w, http.StatusOK, out, map[string]string{"nextCursor": nextCursor})
		return
	}
	writeData(w, http.StatusOK, out)
}

func isValidExecutionStatus(s domain.ExecutionStatus) bool {
	switch s {
	case domain.StatusPending, domain.StatusRunning, domain.StatusWaiting,
		domain.StatusCompensating, domain.StatusCancelling,
		domain.StatusCompleted, domain.StatusFailed, domain.StatusCancelled:
		return true
	default:
		return false
	}
}

func encodeListCursor(createdAt time.Time, id uuid.UUID) string {
	raw := createdAt.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeListCursor(cursor string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	tsStr, idStr, ok := strings.Cut(string(b), "|")
	if !ok {
		return time.Time{}, uuid.Nil, errors.New("malformed cursor")
	}
	ts, err := time.Parse(time.RFC3339Nano, tsStr)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	if ts.IsZero() {
		return time.Time{}, uuid.Nil, errors.New("cursor timestamp is zero")
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	if id == uuid.Nil {
		return time.Time{}, uuid.Nil, errors.New("cursor id is nil")
	}
	return ts, id, nil
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	exec, ok := s.loadVisibleExecution(w, r, id)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, toExecutionResponse(exec))
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, ok := s.loadVisibleExecution(w, r, id); !ok {
		return
	}
	events, err := s.store.LoadEvents(r.Context(), id)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	out := make([]eventResponse, len(events))
	for i, e := range events {
		out[i] = eventResponse{
			Seq:       e.Seq,
			Type:      string(e.Type),
			Payload:   e.Payload,
			CreatedAt: e.CreatedAt,
		}
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, ok := s.loadVisibleExecution(w, r, id); !ok {
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}
	if req.Reason == "" {
		req.Reason = "cancelled by request"
	}

	if err := s.engine.Cancel(r.Context(), id, req.Reason); err != nil {
		s.writeEngineError(w, err)
		return
	}
	exec, ok := s.loadVisibleExecution(w, r, id)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, toExecutionResponse(exec))
}

func (s *Server) handleSignal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, ok := s.loadVisibleExecution(w, r, id); !ok {
		return
	}
	name := r.PathValue("name")

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "read body: "+err.Error())
		return
	}
	payload = bytes.TrimSpace(payload)
	if len(payload) == 0 {
		payload = []byte("null")
	}
	if !json.Valid(payload) {
		writeError(w, http.StatusBadRequest, "invalid_body", "signal payload must be valid JSON")
		return
	}

	if err := s.engine.Signal(r.Context(), id, name, payload); err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// handleGetChaos reports the current chaos configuration.
func (s *Server) handleGetChaos(w http.ResponseWriter, _ *http.Request) {
	writeData(w, http.StatusOK, s.chaos.Snapshot())
}

// handleSetChaos replaces the chaos configuration (demo/dev only).
func (s *Server) handleSetChaos(w http.ResponseWriter, r *http.Request) {
	var req chaos.Snapshot
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}
	s.chaos.Set(req)
	writeData(w, http.StatusOK, s.chaos.Snapshot())
}

// handleStream tails an execution's events over Server-Sent Events: it
// replays the existing history, streams new events, and ends when the
// execution reaches a terminal state.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, ok := s.loadVisibleExecution(w, r, id); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming is not supported by this server")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	var lastSeq int64
	lastWrite := time.Now()
	for {
		// Read the status first: if it is terminal, no further events can
		// be appended, so an empty read afterwards is final.
		exec, err := s.store.GetExecution(ctx, id)
		if err != nil {
			return
		}
		events, err := s.store.EventsAfter(ctx, id, lastSeq, sseBatchSize)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Error("stream events", "request_id", requestIDFromContext(ctx),
					"execution", id, "error", err)
			}
			return
		}
		if len(events) > 0 {
			for _, e := range events {
				writeSSE(w, "event", eventResponse{
					Seq: e.Seq, Type: string(e.Type), Payload: e.Payload, CreatedAt: e.CreatedAt,
				})
				lastSeq = e.Seq
			}
			flusher.Flush()
			lastWrite = time.Now()
			continue // there may be more
		}
		if exec.Status.Terminal() {
			writeSSE(w, "end", map[string]string{"status": string(exec.Status)})
			flusher.Flush()
			return
		}

		if time.Since(lastWrite) >= sseKeepAlive {
			fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
			lastWrite = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(ssePollInterval):
		}
	}
}

// writeSSE writes one Server-Sent Event. Errors are ignored: a failed
// write means the client is gone, and the request context ends the loop.
func writeSSE(w io.Writer, event string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

// writeEngineError maps domain errors to HTTP status codes. Unexpected
// errors are logged and hidden from clients.
func (s *Server) writeEngineError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrDuplicate):
		writeError(w, http.StatusConflict, "duplicate", err.Error())
	default:
		s.log.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

// --- response shapes -------------------------------------------------------

type executionResponse struct {
	ID        string          `json:"id"`
	Workflow  string          `json:"workflow"`
	Version   int             `json:"version"`
	Status    string          `json:"status"`
	Input     json.RawMessage `json:"input,omitempty"`
	Output    json.RawMessage `json:"output,omitempty"`
	Error     string          `json:"error,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func toExecutionResponse(e domain.Execution) executionResponse {
	return executionResponse{
		ID:        e.ID.String(),
		Workflow:  e.WorkflowName,
		Version:   e.WorkflowVersion,
		Status:    string(e.Status),
		Input:     e.Input,
		Output:    e.Output,
		Error:     e.Error,
		CreatedAt: e.CreatedAt,
		UpdatedAt: e.UpdatedAt,
	}
}

type eventResponse struct {
	Seq       int64           `json:"seq"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"createdAt"`
}

// --- envelope helpers ------------------------------------------------------

func writeData(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
}

func writeDataWithMeta(w http.ResponseWriter, status int, v any, meta any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": v, "meta": meta})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

// --- middleware ------------------------------------------------------------

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := resolveRequestID(r.Header.Get("X-Request-Id"))
		w.Header().Set("X-Request-Id", requestID)
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, requestID))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic serving request", "request_id", requestID,
					"panic", v, "method", r.Method, "path", r.URL.Path)
				writeError(rec, http.StatusInternalServerError, "internal", "internal server error")
			}
			elapsed := time.Since(start)
			route := routeLabel(r.URL.Path)
			s.metrics.ObserveHTTPRequest(methodLabel(r.Method), route, rec.status, elapsed)
			s.log.Info("request",
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"route", route,
				"status", rec.status,
				"duration", elapsed)
		}()
		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush preserves http.Flusher through the middleware wrapper, which SSE
// streaming depends on.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
