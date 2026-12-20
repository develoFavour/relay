package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

// SessionCookieName is the cookie carrying a dashboard session token.
// The dashboard BFF sets it and forwards it to this API.
const SessionCookieName = "relay_session"

// principal is the authenticated caller of a request.
type principal struct {
	kind    string // "session", "api_key" or "token"
	session domain.Session
	apiKey  domain.APIKey
}

type principalKey struct{}

func withPrincipal(ctx context.Context, p principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func principalFrom(ctx context.Context) (principal, bool) {
	p, ok := ctx.Value(principalKey{}).(principal)
	return p, ok
}

// userScope returns the account whose executions a request may touch. Nil
// means operator scope (deployment bearer token or auth disabled), which
// spans every owner. Dashboard sessions and per-account API keys both map
// to their user's scope.
func userScope(r *http.Request) *uuid.UUID {
	p, ok := principalFrom(r.Context())
	if !ok {
		return nil
	}
	switch p.kind {
	case "session":
		id := p.session.UserID
		return &id
	case "api_key":
		id := p.apiKey.UserID
		return &id
	default:
		return nil
	}
}

// executionOwner is the owner assigned to executions started by a request.
// Machine/unauthenticated starts are unowned (zero UUID).
func executionOwner(r *http.Request) uuid.UUID {
	if id := userScope(r); id != nil {
		return *id
	}
	return uuid.Nil
}

// canAccessExecution reports whether the caller may read or control exec.
// Sessions see only their own executions; operator scopes see all.
func canAccessExecution(r *http.Request, exec domain.Execution) bool {
	owner := userScope(r)
	return owner == nil || exec.OwnerID == *owner
}

// loadVisibleExecution fetches an execution and hides foreign-owned ones
// as 404 so callers cannot probe which IDs exist for other accounts.
func (s *Server) loadVisibleExecution(w http.ResponseWriter, r *http.Request, id uuid.UUID) (domain.Execution, bool) {
	exec, err := s.store.GetExecution(r.Context(), id)
	if err != nil {
		s.writeEngineError(w, err)
		return domain.Execution{}, false
	}
	if !canAccessExecution(r, exec) {
		writeError(w, http.StatusNotFound, "not_found", domain.ErrNotFound.Error())
		return domain.Execution{}, false
	}
	return exec, true
}

// requireAuth guards the API surface. Health, metrics and the auth entry
// points remain public. It accepts a dashboard session cookie, a deployment
// operator bearer token, or a per-account API key.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/health", "GET /metrics", "POST /api/v1/auth/login", "POST /api/v1/auth/signup":
			next.ServeHTTP(w, r)
			return
		}

		// Machine clients (CLI, scripts) present a bearer token. The
		// deployment token is the operator scope; account API keys resolve
		// to their owner and only see that account's executions.
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			provided := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if s.apiToken != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(s.apiToken)) == 1 {
				next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), principal{kind: "token"})))
				return
			}
			if s.auth != nil && auth.IsAPIKeyToken(provided) {
				key, err := s.auth.AuthenticateAPIKey(r.Context(), provided)
				if err == nil {
					next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), principal{kind: "api_key", apiKey: key})))
					return
				}
				if !errors.Is(err, auth.ErrInvalidAPIKey) {
					s.writeEngineError(w, err)
					return
				}
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid API token")
			return
		}

		// The dashboard presents a session cookie.
		if cookie, err := r.Cookie(SessionCookieName); err == nil && s.auth != nil {
			session, err := s.auth.Authenticate(r.Context(), cookie.Value)
			if err == nil {
				// Cookie-authenticated mutations must come from an allowed
				// origin: defense in depth on top of SameSite.
				if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.originAllowed(r) {
					writeError(w, http.StatusForbidden, "forbidden", "origin not allowed")
					return
				}
				next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), principal{kind: "session", session: session})))
				return
			}
		}

		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	})
}

// originAllowed reports whether a browser origin may perform a mutation.
func (s *Server) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser cross-origin request
	}
	for _, allowed := range s.allowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// handleLogin verifies credentials and returns a session token. It does not
// set a cookie: the dashboard BFF owns the browser cookie.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req loginRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}

	result, err := s.auth.Login(r.Context(), req.Email, req.Password, r.UserAgent())
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "email or password is incorrect")
		return
	case errors.Is(err, auth.ErrTooManyAttempts):
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many login attempts, try again later")
		return
	case err != nil:
		s.writeEngineError(w, err)
		return
	}

	writeAuthResult(w, http.StatusOK, result)
}

// handleSignup creates a self-serve account and starts its session. It
// returns the same token payload as login so the BFF can set the cookie.
func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	if !s.signupEnabled {
		writeError(w, http.StatusForbidden, "signup_disabled", "self-serve signup is disabled on this server")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req loginRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON: "+err.Error())
		return
	}

	result, err := s.auth.Signup(r.Context(), req.Email, req.Password, r.UserAgent())
	switch {
	case errors.Is(err, auth.ErrTooManyAttempts):
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many signup attempts, try again later")
		return
	case err != nil:
		s.writeEngineError(w, err)
		return
	}
	writeAuthResult(w, http.StatusCreated, result)
}

func writeAuthResult(w http.ResponseWriter, status int, result auth.LoginResult) {
	writeData(w, status, map[string]any{
		"token":             result.Token,
		"expiresAt":         result.Session.ExpiresAt,
		"absoluteExpiresAt": result.Session.AbsoluteExpiresAt,
		"user":              userResponse{ID: result.User.ID.String(), Email: result.User.Email},
	})
}

// handleLogout revokes the session in the cookie. Always 204: logging out
// should never fail from the caller's point of view.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var token string
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		token = cookie.Value
	}
	if err := s.auth.Logout(r.Context(), token); err != nil {
		s.writeEngineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleMe describes the authenticated caller.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if p.kind == "token" {
		writeData(w, http.StatusOK, map[string]any{"kind": "token"})
		return
	}
	if p.kind == "api_key" {
		user, err := s.auth.UserByID(r.Context(), p.apiKey.UserID)
		if err != nil {
			s.writeEngineError(w, err)
			return
		}
		writeData(w, http.StatusOK, map[string]any{
			"kind":   "api_key",
			"user":   userResponse{ID: user.ID.String(), Email: user.Email},
			"apiKey": toAPIKeyResponse(p.apiKey),
		})
		return
	}

	user, err := s.auth.UserByID(r.Context(), p.session.UserID)
	if err != nil {
		s.writeEngineError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"kind":              "session",
		"user":              userResponse{ID: user.ID.String(), Email: user.Email},
		"expiresAt":         p.session.ExpiresAt,
		"absoluteExpiresAt": p.session.AbsoluteExpiresAt,
	})
}
