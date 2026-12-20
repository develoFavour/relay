package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

// apiKeyResponse is the safe dashboard view of a key: the plaintext token and
// its hash are never included after creation.
type apiKeyResponse struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

func toAPIKeyResponse(key domain.APIKey) apiKeyResponse {
	return apiKeyResponse{
		ID:         key.ID.String(),
		Name:       key.Name,
		Prefix:     key.Prefix,
		CreatedAt:  key.CreatedAt,
		ExpiresAt:  key.ExpiresAt,
		LastUsedAt: key.LastUsedAt,
	}
}

type createdAPIKeyResponse struct {
	apiKeyResponse
	Token string `json:"token"`
}

// sessionUserID returns the account behind a dashboard session. API key
// management is deliberately unavailable to API keys and the operator token.
func (s *Server) sessionUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	p, ok := principalFrom(r.Context())
	if !ok || p.kind != "session" {
		writeError(w, http.StatusForbidden, "session_required", "API key management requires a dashboard session")
		return uuid.Nil, false
	}
	return p.session.UserID, true
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.sessionUserID(w, r)
	if !ok {
		return
	}
	keys, err := s.auth.ListAPIKeys(r.Context(), userID)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	out := make([]apiKeyResponse, len(keys))
	for i, key := range keys {
		out[i] = toAPIKeyResponse(key)
	}
	writeData(w, http.StatusOK, out)
}

type createAPIKeyRequest struct {
	Name          string `json:"name"`
	ExpiresInDays int    `json:"expiresInDays"`
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.sessionUserID(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req createAPIKeyRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}

	key, token, err := s.auth.CreateAPIKey(r.Context(), userID, req.Name, req.ExpiresInDays)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusCreated, createdAPIKeyResponse{
		apiKeyResponse: toAPIKeyResponse(key),
		Token:          token,
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.sessionUserID(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.auth.RevokeAPIKey(r.Context(), userID, id); err != nil {
		s.writeEngineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
