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

func TestOIDCFirstLoginCreatesVerifiedAccount(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	h := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
	state, binding := startTestOIDCLogin(t, h, f.provider)
	req := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?state="+url.QueryEscape(state)+"&code=auth-code", nil)
	req.Host = "app.example.test"
	req.AddCookie(binding)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?oidc=created" {
		t.Fatalf("callback=%d %q body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	user, err := f.service.Store.FindOIDCUser(context.Background(), f.issuer, "subject-123")
	if err != nil || user.Email != "person@example.test" {
		t.Fatalf("OIDC user=%+v err=%v", user, err)
	}
}

func TestOIDCFirstLoginRequiresProviderVerifiedEmail(t *testing.T) {
	f := newOIDCTestFixture(t, map[string]any{"email_verified": false}, nil)
	h := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
	state, binding := startTestOIDCLogin(t, h, f.provider)
	req := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?state="+url.QueryEscape(state)+"&code=auth-code", nil)
	req.Host = "app.example.test"
	req.AddCookie(binding)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?oidc=email-unverified" {
		t.Fatalf("callback=%d %q", rec.Code, rec.Header().Get("Location"))
	}
	if _, err := f.service.Store.FindOIDCUser(context.Background(), f.issuer, "subject-123"); err == nil {
		t.Fatal("created an account with unverified email")
	}
}

func TestOIDCCallbackRejectsDuplicateStateOrCode(t *testing.T) {
	for _, duplicate := range []string{"state", "code"} {
		t.Run(duplicate, func(t *testing.T) {
			f := newOIDCTestFixture(t, nil, nil)
			h := NewHandler(f.service.Store, HandlerOptions{OIDC: &f.service})
			state, binding := startTestOIDCLogin(t, h, f.provider)
			q := url.Values{}
			q.Add("state", state)
			q.Add("code", "auth-code")
			q.Add(duplicate, "ambiguous-value")
			bad := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?"+q.Encode(), nil)
			bad.Host = "app.example.test"
			bad.AddCookie(binding)
			badRec := httptest.NewRecorder()
			h.ServeHTTP(badRec, bad)
			if badRec.Code != http.StatusSeeOther || badRec.Header().Get("Location") != "/?oidc=failed" {
				t.Fatalf("duplicate %s accepted: status=%d location=%q", duplicate, badRec.Code, badRec.Header().Get("Location"))
			}
			good := httptest.NewRequest(http.MethodGet, "/auth/oidc/test/callback?state="+url.QueryEscape(state)+"&code=auth-code", nil)
			good.Host = "app.example.test"
			good.AddCookie(binding)
			goodRec := httptest.NewRecorder()
			h.ServeHTTP(goodRec, good)
			if goodRec.Code != http.StatusSeeOther || goodRec.Header().Get("Location") != "/?oidc=created" {
				t.Fatalf("valid callback after duplicate rejection: status=%d location=%q", goodRec.Code, goodRec.Header().Get("Location"))
			}
		})
	}
}

func startTestOIDCLogin(t *testing.T, h http.Handler, provider *fakeOIDCProvider) (string, *http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/start/test", strings.NewReader(`{}`))
	req.Host = "app.example.test"
	req.Header.Set("Origin", "https://app.example.test")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("OIDC start=%d body=%s", rec.Code, rec.Body.String())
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
	provider.nonce, provider.challenge = q.Get("nonce"), q.Get("code_challenge")
	var binding *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == oidcBrowserCookieName {
			binding = cookie
		}
	}
	if binding == nil {
		t.Fatal("OIDC start omitted browser-binding cookie")
	}
	return q.Get("state"), binding
}
