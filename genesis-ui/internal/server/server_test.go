package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesWorkspaceAndAssets(t *testing.T) {
	handler, err := NewHandler(Config{EngineURL: "http://127.0.0.1:8081"})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{`id="register-form"`, `data-view="organizations"`, `id="skip-link"`}},
		{"/app.js", []string{"/api/v1/auth/login", "add-task-step-form", "execution is operator-controlled", "refresh-task-runs"}},
		{"/app.css", []string{".flow-diagram-wide", ".skip-link:focus-visible", ".graph-step-card", ".run-history-item"}},
		{"/taskgraph-history.js", []string{"GenesisTaskGraphHistory", "No run history"}},
	}
	for _, check := range checks {
		t.Run(check.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, check.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d body=%s", check.path, recorder.Code, recorder.Body.String())
			}
			for _, fragment := range check.want {
				if !strings.Contains(recorder.Body.String(), fragment) {
					t.Errorf("GET %s response missing %q", check.path, fragment)
				}
			}
		})
	}
}

func TestHandlerProxiesOnlyEngineRoutesAndPreservesOriginHost(t *testing.T) {
	type observedRequest struct {
		method string
		path   string
		host   string
		origin string
		cookie string
		body   string
	}
	observed := make(chan observedRequest, 1)
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cookie, _ := r.Cookie("genesis_session")
		cookieValue := ""
		if cookie != nil {
			cookieValue = cookie.Value
		}
		observed <- observedRequest{
			method: r.Method, path: r.URL.Path, host: r.Host,
			origin: r.Header.Get("Origin"), cookie: cookieValue, body: string(body),
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Engine-Test", "forwarded")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	defer engine.Close()

	handler, err := NewHandler(Config{EngineURL: engine.URL})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://studio.local:8080/api/v1/orgs", strings.NewReader(`{"name":"Preview"}`))
	request.Host = "studio.local:8080"
	request.Header.Set("Origin", "http://studio.local:8080")
	request.AddCookie(&http.Cookie{Name: "genesis_session", Value: "session-token"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted || recorder.Header().Get("X-Engine-Test") != "forwarded" {
		t.Fatalf("proxy response status/header = %d/%q body=%s", recorder.Code, recorder.Header().Get("X-Engine-Test"), recorder.Body.String())
	}
	got := <-observed
	if got.method != http.MethodPost || got.path != "/api/v1/orgs" || got.host != "studio.local:8080" || got.origin != "http://studio.local:8080" || got.cookie != "session-token" || got.body != `{"name":"Preview"}` {
		t.Fatalf("proxied request = %#v", got)
	}

	for _, path := range []string{"/unrelated", "/.env", "/secrets/credential"} {
		unknown := httptest.NewRecorder()
		handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, path, nil))
		if unknown.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, unknown.Code)
		}
	}
}

func TestNewHandlerRejectsUnsafeEngineURL(t *testing.T) {
	for _, raw := range []string{"file:///tmp", "http://user:pass@example.test", "http://example.test/path", "http://example.test?query=1"} {
		if _, err := NewHandler(Config{EngineURL: raw}); err == nil {
			t.Errorf("NewHandler(%q) unexpectedly succeeded", raw)
		}
	}
}
