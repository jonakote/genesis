package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOIDCProviderListOmitsSecretsAndIssuerURL(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := &OIDCService{Issuers: []OIDCIssuer{{ID: "example", Name: "Example ID", Issuer: "https://issuer.example.test", ClientID: "client-id", ClientSecret: "fake-secret-value", RedirectURL: "https://app.example.test/auth/oidc/example/callback"}}}
	handler := NewHandler(store, HandlerOptions{OIDC: service})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/providers", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Example ID"`) || strings.Contains(rec.Body.String(), "fake-secret-value") || strings.Contains(rec.Body.String(), "issuer.example.test") || strings.Contains(rec.Body.String(), "client-id") {
		t.Fatalf("provider response exposed config or was invalid: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOIDCStartRequiresSameOrigin(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	handler := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/start/test", strings.NewReader(`{}`))
	req.Host = "app.example.test"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("OIDC start without Origin status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestOIDCLoginCallbackCreatesAccountAndDoesNotAutoLinkByEmail(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	_, err := f.service.Store.CreateLocalAccount(context.Background(), "person@example.test", "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
	start := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/start/test", strings.NewReader(`{}`))
	start.Host = "app.example.test"
	start.Header.Set("Origin", "https://app.example.test")
	start.Header.Set("Content-Type", "application/json")
	startRec := httptest.NewRecorder()
	handler.ServeHTTP(startRec, start)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start status=%d body=%s", startRec.Code, startRec.Body.String())
	}
	var body struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(body.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	q := authURL.Query()
	f.provider.nonce, f.provider.challenge = q.Get("nonce"), q.Get("code_challenge")
	var binding *http.Cookie
	for _, c := range startRec.Result().Cookies() {
		if c.Name == oidcBrowserCookieName {
			binding = c
		}
	}
	callback := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?state="+url.QueryEscape(q.Get("state"))+"&code=auth-code", nil)
	callback.Host = "app.example.test"
	callback.AddCookie(binding)
	finish := httptest.NewRecorder()
	handler.ServeHTTP(finish, callback)
	if finish.Code != http.StatusSeeOther || finish.Header().Get("Location") != "/?oidc=account-exists" {
		t.Fatalf("callback=%d location=%q body=%s", finish.Code, finish.Header().Get("Location"), finish.Body.String())
	}
	if _, err := f.service.Store.FindOIDCUser(context.Background(), f.issuer, "subject-123"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("existing email auto-linked: %v", err)
	}
}
