package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOIDCLinkFlowRequiresCSRFAndLinksOnlyCurrentAccount(t *testing.T) {
	ctx := context.Background()
	f := newOIDCTestFixture(t, nil, nil)
	user, err := f.service.Store.CreateLocalAccount(ctx, "owner@example.test", "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := f.service.Store.CreateSession(ctx, user.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
	start := func(csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/link/test", strings.NewReader(`{}`))
		req.Host = "app.example.test"
		req.Header.Set("Origin", "https://app.example.test")
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: credentials.Token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := start(""); rec.Code != http.StatusForbidden {
		t.Fatalf("link start without CSRF=%d body=%s", rec.Code, rec.Body.String())
	}
	rec := start(credentials.CSRFToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("link start=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(body.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	f.provider.nonce, f.provider.challenge = q.Get("nonce"), q.Get("code_challenge")
	var binding *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == oidcBrowserCookieName {
			binding = c
		}
	}
	if binding == nil {
		t.Fatal("missing browser-binding cookie")
	}
	callback := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?state="+url.QueryEscape(q.Get("state"))+"&code=auth-code", nil)
	callback.Host = "app.example.test"
	callback.AddCookie(binding)
	callback.AddCookie(&http.Cookie{Name: sessionCookieName, Value: credentials.Token})
	finish := httptest.NewRecorder()
	handler.ServeHTTP(finish, callback)
	if finish.Code != http.StatusSeeOther || finish.Header().Get("Location") != "/?oidc=linked" {
		t.Fatalf("link callback=%d %q body=%s", finish.Code, finish.Header().Get("Location"), finish.Body.String())
	}
	linked, err := f.service.Store.FindOIDCUser(ctx, f.issuer, "subject-123")
	if err != nil || linked.ID != user.ID {
		t.Fatalf("linked identity=%+v err=%v", linked, err)
	}
}
