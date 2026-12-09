// Package api exposes Relay over HTTP using the standard library router.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// Server holds the HTTP dependencies.
type Server struct {
	engine *engine.Engine
	store  store.Store
	log    *slog.Logger
}

// New builds the HTTP handler with all routes and middleware.
func New(eng *engine.Engine, st store.Store, log *slog.Logger) http.Handler {
	s := &Server{engine: eng, store: st, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("POST /api/v1/executions", s.handleStart)
	mux.HandleFunc("GET /api/v1/executions", s.handleList)
	mux.HandleFunc("GET /api/v1/executions/{id}", s.handleGet)
	mux.HandleFunc("GET /api/v1/executions/{id}/events", s.handleEvents)
	mux.HandleFunc("POST /api/v1/executions/{id}/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/v1/executions/{id}/signals/{name}", s.handleSignal)
	return s.withMiddleware(mux)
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

type startRequest struct {
	Workflow string          `json:"workflow"`
	Version  int             `json:"version"`
	Input    json.RawMessage `json:"input"`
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

	exec, err := s.engine.Start(r.Context(), engine.StartRequest{
		Workflow: req.Workflow,
		Version:  req.Version,
		Input:    req.Input,
	})
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusCreated, toExecutionResponse(exec))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	execs, err := s.store.ListExecutions(r.Context(), 50)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	out := make([]executionResponse, len(execs))
	for i, e := range execs {
		out[i] = toExecutionResponse(e)
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	exec, err := s.store.GetExecution(r.Context(), id)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusOK, toExecutionResponse(exec))
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetExecution(r.Context(), id); err != nil {
		s.writeEngineError(w, err)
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
	exec, err := s.store.GetExecution(r.Context(), id)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusOK, toExecutionResponse(exec))
}

func (s *Server) handleSignal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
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
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic serving request", "panic", v, "method", r.Method, "path", r.URL.Path)
				writeError(rec, http.StatusInternalServerError, "internal", "internal server error")
			}
			s.log.Info("request", "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "duration", time.Since(start))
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
