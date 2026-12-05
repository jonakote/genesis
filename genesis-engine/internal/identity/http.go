package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jonakote/genesis/genesis-engine/internal/taskgraph"
)

const (
	sessionCookieName = "genesis_session"
	csrfCookieName    = "genesis_csrf"
	maxHTTPBody       = 32 << 10
)

type Mailer interface {
	SendVerification(context.Context, string, string) error
	SendPasswordReset(context.Context, string, string) error
	SendInvitation(context.Context, string, string, string) error
}

type HandlerOptions struct {
	Mailer                    Mailer
	OIDC                      *OIDCService
	AllowRegistration         bool
	AllowInsecureLoopbackHTTP bool
	DemoMode                  bool
	DemoUser                  User
	// TaskGraphExecutor runs validated linear task-graph plans when configured.
	// CommandAdapter is an operator-trusted subprocess, not a security sandbox:
	// it shares the engine's OS-user filesystem/network access. Do not configure
	// it for untrusted or multi-tenant workloads. Durable run history is stored
	// in the org database. Demo mode always rejects runs regardless of this field.
	TaskGraphExecutor taskgraph.Executor
}

type httpHandler struct {
	store     *Store
	opts      HandlerOptions
	rate      *requestLimiter
	oidc      *OIDCService
	startedAt string
}

func NewHandler(store *Store, opts HandlerOptions) http.Handler {
	h := &httpHandler{store: store, opts: opts, rate: newRequestLimiter(), startedAt: taskGraphRunTimestamp()}
	if opts.OIDC != nil {
		service := *opts.OIDC
		service.Store = store
		h.oidc = &service
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/auth/register", h.register)
	mux.HandleFunc("POST /api/v1/auth/verify", h.verify)
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
	mux.HandleFunc("GET /api/v1/auth/oidc/providers", h.oidcProviders)
	mux.HandleFunc("POST /api/v1/auth/oidc/start/{providerID}", h.oidcStart)
	mux.HandleFunc("POST /api/v1/auth/oidc/link/{providerID}", h.oidcLinkStart)
	mux.HandleFunc("GET /auth/oidc/{providerID}/callback", h.oidcCallback)
	mux.HandleFunc("POST /api/v1/auth/password-reset", h.startPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password-reset/complete", h.completePasswordReset)
	mux.HandleFunc("GET /api/v1/account", h.account)
	mux.HandleFunc("GET /api/v1/orgs", h.organizations)
	mux.HandleFunc("POST /api/v1/orgs", h.createOrganization)
	mux.HandleFunc("POST /api/v1/orgs/{orgID}/invitations", h.createInvitation)
	mux.HandleFunc("GET /api/v1/orgs/{orgID}/task-graphs", h.taskGraphs)
	mux.HandleFunc("POST /api/v1/orgs/{orgID}/task-graphs", h.taskGraphs)
	mux.HandleFunc("GET /api/v1/orgs/{orgID}/task-graphs/{graphID}", h.taskGraph)
	mux.HandleFunc("POST /api/v1/orgs/{orgID}/task-graphs/{graphID}/nodes", h.taskGraphNodes)
	mux.HandleFunc("POST /api/v1/orgs/{orgID}/task-graphs/{graphID}/runs", h.taskGraphRun)
	mux.HandleFunc("GET /api/v1/orgs/{orgID}/task-graphs/{graphID}/runs", h.taskGraphRunHistory)
	mux.HandleFunc("POST /api/v1/invitations/accept", h.acceptInvitation)
	return h.securityHeaders(mux)
}

func (h *httpHandler) register(w http.ResponseWriter, r *http.Request) {
	if !h.allowRequest(w, r) {
		return
	}
	if !h.opts.AllowRegistration || h.opts.Mailer == nil {
		http.Error(w, "registration is unavailable", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	token, err := h.store.StartRegistration(r.Context(), input.Email, input.Password)
	if err != nil {
		if !errors.Is(err, ErrRegistrationUnavailable) && !strings.Contains(err.Error(), "valid email") && !strings.Contains(err.Error(), "password must") {
			http.Error(w, "registration could not be completed", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"message": "If registration can proceed, a verification message will be sent."})
		return
	}
	if err := h.opts.Mailer.SendVerification(r.Context(), strings.TrimSpace(input.Email), token); err != nil {
		http.Error(w, "registration could not be completed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"message": "If registration can proceed, a verification message will be sent."})
}

func (h *httpHandler) verify(w http.ResponseWriter, r *http.Request) {
	if !h.allowRequest(w, r) {
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if _, err := h.store.CompleteRegistration(r.Context(), input.Token); err != nil {
		http.Error(w, "verification token is invalid or expired", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *httpHandler) login(w http.ResponseWriter, r *http.Request) {
	if !h.allowRequest(w, r) {
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := h.store.AuthenticatePassword(r.Context(), input.Email, input.Password)
	if err != nil {
		http.Error(w, "invalid email or password", http.StatusUnauthorized)
		return
	}
	if old, err := r.Cookie(sessionCookieName); err == nil {
		_ = h.store.RevokeSession(r.Context(), old.Value)
	}
	credentials, err := h.store.CreateSession(r.Context(), user.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}
	h.setSessionCookies(w, r, credentials)
	orgs, err := h.store.ListOrganizations(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "could not load account", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": credentials.CSRFToken, "organizations": orgs})
}

func (h *httpHandler) logout(w http.ResponseWriter, r *http.Request) {
	_, token, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, token) || !h.checkOrigin(w, r) {
		return
	}
	if err := h.store.RevokeSession(r.Context(), token); err != nil {
		http.Error(w, "could not end session", http.StatusInternalServerError)
		return
	}
	h.clearCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (h *httpHandler) startPasswordReset(w http.ResponseWriter, r *http.Request) {
	if !h.allowRequest(w, r) {
		return
	}
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if h.opts.Mailer != nil {
		token, err := h.store.StartPasswordReset(r.Context(), input.Email)
		if err == nil {
			_ = h.opts.Mailer.SendPasswordReset(r.Context(), strings.TrimSpace(input.Email), token)
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"message": "If the account is eligible, a password reset message will be sent."})
}

func (h *httpHandler) completePasswordReset(w http.ResponseWriter, r *http.Request) {
	if !h.allowRequest(w, r) {
		return
	}
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := h.store.CompletePasswordReset(r.Context(), input.Token, input.Password); err != nil {
		http.Error(w, "password reset token is invalid or expired", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *httpHandler) account(w http.ResponseWriter, r *http.Request) {
	user, _, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	orgs, err := h.store.ListOrganizations(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "could not load account", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "organizations": orgs, "demo_mode": h.opts.DemoMode})
}

func (h *httpHandler) organizations(w http.ResponseWriter, r *http.Request) {
	user, _, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	orgs, err := h.store.ListOrganizations(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "could not load organizations", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"organizations": orgs})
}

func (h *httpHandler) createOrganization(w http.ResponseWriter, r *http.Request) {
	user, token, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, token) || !h.checkOrigin(w, r) {
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	org, err := h.store.CreateOrganization(r.Context(), user.ID, input.Name)
	if err != nil {
		if errors.Is(err, ErrEmailUnverified) {
			http.Error(w, "verified email required", http.StatusForbidden)
		} else {
			http.Error(w, "could not create organization", http.StatusBadRequest)
		}
		return
	}
	writeJSON(w, http.StatusCreated, org)
}

func (h *httpHandler) createInvitation(w http.ResponseWriter, r *http.Request) {
	user, token, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, token) || !h.checkOrigin(w, r) {
		return
	}
	var input struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	orgID := r.PathValue("orgID")
	inv, secret, err := h.store.CreateInvitation(r.Context(), user.ID, orgID, input.Email, input.Role, 0)
	if err != nil {
		if errors.Is(err, ErrNotAuthorized) {
			http.Error(w, "not authorized", http.StatusForbidden)
		} else {
			http.Error(w, "could not create invitation", http.StatusBadRequest)
		}
		return
	}
	var orgName string
	if err := h.store.db.QueryRowContext(r.Context(), `SELECT name FROM org_registry WHERE id=?`, orgID).Scan(&orgName); err != nil {
		http.Error(w, "could not create invitation", http.StatusInternalServerError)
		return
	}
	if h.opts.DemoMode {
		writeJSON(w, http.StatusCreated, map[string]any{"id": inv.ID, "org_id": inv.OrgID, "email": inv.Email, "role": inv.Role, "expires_at": inv.ExpiresAt, "token": secret, "delivery": "local demo only; share this link manually"})
		return
	}
	if h.opts.Mailer == nil || h.opts.Mailer.SendInvitation(r.Context(), inv.Email, secret, orgName) != nil {
		_, _ = h.store.db.ExecContext(r.Context(), `UPDATE invitations SET revoked_at=? WHERE id=? AND accepted_at IS NULL`, formatTime(time.Now().UTC()), inv.ID)
		http.Error(w, "invitation delivery is unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": inv.ID, "org_id": inv.OrgID, "email": inv.Email, "role": inv.Role, "expires_at": inv.ExpiresAt})
}

func (h *httpHandler) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	user, token, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, token) || !h.checkOrigin(w, r) {
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := h.store.AcceptInvitation(r.Context(), user.ID, input.Token); err != nil {
		http.Error(w, "invitation is invalid or expired", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *httpHandler) authenticated(w http.ResponseWriter, r *http.Request) (User, string, bool) {
	if h.opts.DemoMode {
		if h.opts.DemoUser.ID == "" {
			http.Error(w, "local demo identity is not initialized", http.StatusServiceUnavailable)
			return User{}, "", false
		}
		return h.opts.DemoUser, "", true
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return User{}, "", false
	}
	user, err := h.store.ResolveSession(r.Context(), cookie.Value)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return User{}, "", false
	}
	return user, cookie.Value, true
}

func (h *httpHandler) requireCSRF(w http.ResponseWriter, r *http.Request, sessionToken string) bool {
	if h.opts.DemoMode {
		return true
	}
	if err := h.store.CheckCSRF(r.Context(), sessionToken, r.Header.Get("X-CSRF-Token")); err != nil {
		http.Error(w, "CSRF validation failed", http.StatusForbidden)
		return false
	}
	return true
}

func (h *httpHandler) checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !strings.EqualFold(u.Host, r.Host) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" && h.opts.AllowInsecureLoopbackHTTP && isLoopbackHost(r.Host) {
		return true
	}
	http.Error(w, "origin not allowed", http.StatusForbidden)
	return false
}

func (h *httpHandler) allowRequest(w http.ResponseWriter, r *http.Request) bool {
	if !h.checkOrigin(w, r) {
		return false
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !h.rate.Allow(r.URL.Path+"|"+ip, time.Now()) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return false
	}
	return true
}

func (h *httpHandler) setSessionCookies(w http.ResponseWriter, r *http.Request, c SessionCredentials) {
	secure := true
	if h.opts.AllowInsecureLoopbackHTTP && isLoopbackHost(r.Host) && r.TLS == nil {
		secure = false
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: c.Token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: int(DefaultAbsoluteSessionLifetime.Seconds())})
	http.SetCookie(w, &http.Cookie{Name: csrfCookieName, Value: c.CSRFToken, Path: "/", HttpOnly: false, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(DefaultAbsoluteSessionLifetime.Seconds())})
}
func (h *httpHandler) clearCookies(w http.ResponseWriter, r *http.Request) {
	secure := true
	if h.opts.AllowInsecureLoopbackHTTP && isLoopbackHost(r.Host) && r.TLS == nil {
		secure = false
	}
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", HttpOnly: name == sessionCookieName, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxHTTPBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (h *httpHandler) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type requestLimiter struct {
	mu      sync.Mutex
	buckets map[string]rateBucket
}
type rateBucket struct {
	start time.Time
	count int
}

func newRequestLimiter() *requestLimiter {
	return &requestLimiter{buckets: make(map[string]rateBucket)}
}
func (l *requestLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	const window = 15 * time.Minute
	if len(l.buckets) > 4096 {
		for k, b := range l.buckets {
			if now.Sub(b.start) > window {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) > 4096 {
			return false
		}
	}
	b, ok := l.buckets[key]
	if !ok || now.Sub(b.start) >= window {
		l.buckets[key] = rateBucket{start: now, count: 1}
		return true
	}
	if b.count >= 12 {
		return false
	}
	b.count++
	l.buckets[key] = b
	return true
}
