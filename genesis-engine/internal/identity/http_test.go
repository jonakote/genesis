package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testMailer struct{ verification string }

func (m *testMailer) SendVerification(_ context.Context, _, token string) error {
	m.verification = token
	return nil
}
func (m *testMailer) SendPasswordReset(context.Context, string, string) error      { return nil }
func (m *testMailer) SendInvitation(context.Context, string, string, string) error { return nil }

func TestHTTPRegistrationLoginAndOrganizationCreationRequireCSRF(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	mailer := &testMailer{}
	handler := NewHandler(store, HandlerOptions{Mailer: mailer, AllowRegistration: true, AllowInsecureLoopbackHTTP: true})
	registerBody, _ := json.Marshal(map[string]string{"email": "web@example.test", "password": "a web test password"})
	registerReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(registerBody))
	registerReq.Host = "127.0.0.1"
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)
	if registerRec.Code != http.StatusAccepted {
		t.Fatalf("register status = %d, body=%s", registerRec.Code, registerRec.Body.String())
	}
	if mailer.verification == "" {
		t.Fatal("verification mail was not requested")
	}
	verifyBody, _ := json.Marshal(map[string]string{"token": mailer.verification})
	verifyReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/verify", bytes.NewReader(verifyBody))
	verifyReq.Host = "127.0.0.1"
	verifyRec := httptest.NewRecorder()
	handler.ServeHTTP(verifyRec, verifyReq)
	if verifyRec.Code != http.StatusNoContent {
		t.Fatalf("verify status = %d, body=%s", verifyRec.Code, verifyRec.Body.String())
	}
	loginBody, _ := json.Marshal(map[string]string{"email": "web@example.test", "password": "a web test password"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginReq.Host = "127.0.0.1"
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body=%s", loginRec.Code, loginRec.Body.String())
	}
	var login struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &login); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if login.CSRFToken == "" {
		t.Fatal("login response has no CSRF token")
	}
	var sessionCookie *http.Cookie
	for _, cookie := range loginRec.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.Secure {
		t.Fatalf("loopback session cookie = %#v, want HttpOnly and insecure only on loopback", sessionCookie)
	}
	orgBody, _ := json.Marshal(map[string]string{"name": "Web Team"})
	create := func(csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", bytes.NewReader(orgBody))
		req.Host = "127.0.0.1"
		req.Header.Set("Origin", "http://127.0.0.1")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		req.AddCookie(sessionCookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if got := create(""); got.Code != http.StatusForbidden {
		t.Fatalf("organization creation without CSRF status = %d body=%s", got.Code, got.Body.String())
	}
	created := create(login.CSRFToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("organization creation status = %d, body=%s", created.Code, created.Body.String())
	}
	if !strings.Contains(created.Body.String(), `"status":"active"`) {
		t.Fatalf("created organization response = %s", created.Body.String())
	}
}

func TestHTTPEngineDoesNotServeUIAssets(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	handler := NewHandler(store, HandlerOptions{})
	for _, path := range []string{"/", "/app.js", "/app.css"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, response.Code)
		}
	}
}
