package identity

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

type oidcProviderView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *httpHandler) oidcProviders(w http.ResponseWriter, _ *http.Request) {
	providers := make([]oidcProviderView, 0)
	if h.oidc != nil {
		for _, issuer := range h.oidc.Issuers {
			if validateOIDCIssuer(issuer) != nil {
				continue
			}
			name := issuer.Name
			if name == "" {
				name = issuer.ID
			}
			providers = append(providers, oidcProviderView{ID: issuer.ID, Name: name})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": providers})
}

func (h *httpHandler) oidcStart(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		http.NotFound(w, r)
		return
	}
	if !h.requireRequestOrigin(w, r) || !h.allowRequest(w, r) {
		return
	}
	if !requireJSONContentType(w, r) {
		return
	}
	var input struct{}
	if !decodeJSON(w, r, &input) {
		return
	}
	binding, err := newOpaqueToken(32)
	if err != nil {
		http.Error(w, "could not start sign-in", 500)
		return
	}
	login, err := h.oidc.BeginOIDCLogin(r.Context(), r.PathValue("providerID"), binding)
	if err != nil {
		if errors.Is(err, ErrOIDCProviderNotConfigured) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "could not start sign-in", http.StatusServiceUnavailable)
		}
		return
	}
	h.setOIDCBrowserCookie(w, r, binding)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"authorization_url": login.AuthorizationURL})
}

func (h *httpHandler) oidcLinkStart(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		http.NotFound(w, r)
		return
	}
	if !h.requireRequestOrigin(w, r) || !h.allowRequest(w, r) {
		return
	}
	user, sessionToken, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, sessionToken) || !requireJSONContentType(w, r) {
		return
	}
	var input struct{}
	if !decodeJSON(w, r, &input) {
		return
	}
	binding, err := newOpaqueToken(32)
	if err != nil {
		http.Error(w, "could not start account linking", 500)
		return
	}
	login, err := h.oidc.BeginOIDCLink(r.Context(), r.PathValue("providerID"), binding, user.ID)
	if err != nil {
		if errors.Is(err, ErrOIDCProviderNotConfigured) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "could not start account linking", http.StatusServiceUnavailable)
		}
		return
	}
	h.setOIDCBrowserCookie(w, r, binding)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"authorization_url": login.AuthorizationURL})
}

func (h *httpHandler) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		http.NotFound(w, r)
		return
	}
	if !h.allowOIDCCallback(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	binding, err := r.Cookie(oidcBrowserCookieName)
	if err != nil {
		h.oidcFailure(w, r)
		return
	}
	defer h.clearOIDCBrowserCookie(w, r)
	q := r.URL.Query()
	if len(q["state"]) != 1 || len(q["code"]) != 1 || len(q["error"]) != 0 {
		h.oidcFailure(w, r)
		return
	}
	state, code := q.Get("state"), q.Get("code")
	if len(state) > 128 || len(code) > 4096 || state == "" || code == "" {
		h.oidcFailure(w, r)
		return
	}
	claims, err := h.oidc.CompleteOIDCLogin(r.Context(), r.PathValue("providerID"), state, binding.Value, code)
	if err != nil {
		h.oidcFailure(w, r)
		return
	}
	if claims.LinkUserID != "" {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			h.oidcFailure(w, r)
			return
		}
		user, err := h.store.ResolveSession(r.Context(), cookie.Value)
		if err != nil || user.ID != claims.LinkUserID {
			h.oidcFailure(w, r)
			return
		}
		if err := h.store.LinkOIDCIdentity(r.Context(), user.ID, claims.Issuer, claims.Subject); err != nil {
			h.oidcFailure(w, r)
			return
		}
		http.Redirect(w, r, "/?oidc=linked", http.StatusSeeOther)
		return
	}
	user, err := h.store.FindOIDCUser(r.Context(), claims.Issuer, claims.Subject)
	created := false
	if errors.Is(err, ErrNotFound) {
		user, err = h.store.CreateOIDCUser(r.Context(), claims.Issuer, claims.Subject, claims.Email, claims.EmailVerified)
		if errors.Is(err, ErrOIDCEmailInUse) {
			http.Redirect(w, r, "/?oidc=account-exists", http.StatusSeeOther)
			return
		}
		if errors.Is(err, ErrEmailUnverified) {
			http.Redirect(w, r, "/?oidc=email-unverified", http.StatusSeeOther)
			return
		}
		created = err == nil
	}
	if err != nil {
		h.oidcFailure(w, r)
		return
	}
	if old, err := r.Cookie(sessionCookieName); err == nil {
		_ = h.store.RevokeSession(r.Context(), old.Value)
	}
	credentials, err := h.store.CreateSession(r.Context(), user.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		h.oidcFailure(w, r)
		return
	}
	h.setSessionCookies(w, r, credentials)
	if created {
		http.Redirect(w, r, "/?oidc=created", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?oidc=signed-in", http.StatusSeeOther)
}

func (h *httpHandler) requireRequestOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") == "" {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return false
	}
	return h.checkOrigin(w, r)
}
func requireJSONContentType(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		http.Error(w, "application/json required", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

const oidcBrowserCookieName = "genesis_oidc_browser"

func (h *httpHandler) setOIDCBrowserCookie(w http.ResponseWriter, r *http.Request, binding string) {
	secure := true
	if h.opts.AllowInsecureLoopbackHTTP && isLoopbackHost(r.Host) && r.TLS == nil {
		secure = false
	}
	http.SetCookie(w, &http.Cookie{Name: oidcBrowserCookieName, Value: binding, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: int(OIDCTransactionLifetime.Seconds())})
}
func (h *httpHandler) clearOIDCBrowserCookie(w http.ResponseWriter, r *http.Request) {
	secure := true
	if h.opts.AllowInsecureLoopbackHTTP && isLoopbackHost(r.Host) && r.TLS == nil {
		secure = false
	}
	http.SetCookie(w, &http.Cookie{Name: oidcBrowserCookieName, Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
func (h *httpHandler) allowOIDCCallback(w http.ResponseWriter, r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !h.rate.Allow("oidc-callback|"+ip, time.Now()) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return false
	}
	return true
}
func (h *httpHandler) oidcFailure(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/?oidc=failed", http.StatusSeeOther)
}
