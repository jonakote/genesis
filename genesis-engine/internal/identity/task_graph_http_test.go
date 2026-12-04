package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type graphAPIResponse struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Status    string           `json:"status"`
	NodeCount int              `json:"node_count"`
	Nodes     []graphNodeReply `json:"nodes"`
}

type graphNodeReply struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Prompt    string   `json:"prompt"`
	Type      string   `json:"type"`
	Status    string   `json:"status"`
	Position  int      `json:"position"`
	DependsOn []string `json:"depends_on"`
}

func TestDemoTaskGraphAPIStoresLinearSteps(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.EnsureDemoWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDemoWorkspace() error = %v", err)
	}
	orgs, err := store.ListOrganizations(ctx, user.ID)
	if err != nil || len(orgs) != 1 {
		t.Fatalf("ListOrganizations() = %#v, %v", orgs, err)
	}
	handler := NewHandler(store, HandlerOptions{DemoMode: true, DemoUser: user, AllowInsecureLoopbackHTTP: true})
	base := "/api/v1/orgs/" + orgs[0].ID + "/task-graphs"

	created := graphAPIRequest(handler, http.MethodPost, base, `{"name":"Release review"}`, "http://127.0.0.1:8080")
	if created.Code != http.StatusCreated {
		t.Fatalf("create graph status = %d, body=%s", created.Code, created.Body.String())
	}
	var graph graphAPIResponse
	if err := json.Unmarshal(created.Body.Bytes(), &graph); err != nil {
		t.Fatalf("decode created graph: %v", err)
	}
	if graph.ID == "" || graph.Name != "Release review" || graph.Status != "active" {
		t.Fatalf("created graph = %#v", graph)
	}

	for _, step := range []struct{ title, prompt string }{
		{"Inspect changes", "Review the changed files and summarize risks."},
		{"Write report", "Produce a concise review report."},
	} {
		body, _ := json.Marshal(map[string]string{"title": step.title, "prompt": step.prompt})
		response := graphAPIRequest(handler, http.MethodPost, base+"/"+graph.ID+"/nodes", string(body), "http://127.0.0.1:8080")
		if response.Code != http.StatusCreated {
			t.Fatalf("append step %q status = %d, body=%s", step.title, response.Code, response.Body.String())
		}
	}

	listed := graphAPIRequest(handler, http.MethodGet, base, "", "")
	if listed.Code != http.StatusOK {
		t.Fatalf("list graphs status = %d, body=%s", listed.Code, listed.Body.String())
	}
	var list struct {
		Graphs []graphAPIResponse `json:"graphs"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode graph list: %v", err)
	}
	if len(list.Graphs) != 1 || list.Graphs[0].ID != graph.ID || list.Graphs[0].NodeCount != 2 {
		t.Fatalf("graph list = %#v", list.Graphs)
	}

	detail := graphAPIRequest(handler, http.MethodGet, base+"/"+graph.ID, "", "")
	if detail.Code != http.StatusOK {
		t.Fatalf("get graph status = %d, body=%s", detail.Code, detail.Body.String())
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &graph); err != nil {
		t.Fatalf("decode graph detail: %v", err)
	}
	if len(graph.Nodes) != 2 || graph.Nodes[0].Title != "Inspect changes" || graph.Nodes[0].Position != 0 || graph.Nodes[0].Status != "pending" || len(graph.Nodes[0].DependsOn) != 0 {
		t.Fatalf("first graph node = %#v", graph.Nodes)
	}
	if graph.Nodes[1].Title != "Write report" || graph.Nodes[1].Position != 1 || len(graph.Nodes[1].DependsOn) != 1 || graph.Nodes[1].DependsOn[0] != graph.Nodes[0].ID {
		t.Fatalf("second graph node does not depend on the first: %#v", graph.Nodes[1])
	}
	if graph.Nodes[0].Type != "tool_call" || graph.Nodes[0].Prompt != "Review the changed files and summarize risks." {
		t.Fatalf("first graph node lost its type or prompt: %#v", graph.Nodes[0])
	}
}

func TestDemoTaskGraphAPIDeniesUnjoinedOrganization(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.EnsureDemoWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDemoWorkspace() error = %v", err)
	}
	other, err := store.CreateLocalAccount(ctx, "other@example.test", "test password for other user")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	otherOrg, err := store.CreateOrganization(ctx, other.ID, "Private workspace")
	if err != nil {
		t.Fatalf("CreateOrganization() error = %v", err)
	}
	handler := NewHandler(store, HandlerOptions{DemoMode: true, DemoUser: user, AllowInsecureLoopbackHTTP: true})
	response := graphAPIRequest(handler, http.MethodGet, "/api/v1/orgs/"+otherOrg.ID+"/task-graphs", "", "")
	if response.Code != http.StatusForbidden {
		t.Fatalf("unjoined organization graph access status = %d, body=%s", response.Code, response.Body.String())
	}
}

func TestDemoTaskGraphAPIPreservesOriginChecks(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.EnsureDemoWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDemoWorkspace() error = %v", err)
	}
	orgs, err := store.ListOrganizations(ctx, user.ID)
	if err != nil || len(orgs) != 1 {
		t.Fatalf("ListOrganizations() = %#v, %v", orgs, err)
	}
	handler := NewHandler(store, HandlerOptions{DemoMode: true, DemoUser: user, AllowInsecureLoopbackHTTP: true})
	response := graphAPIRequest(handler, http.MethodPost, "/api/v1/orgs/"+orgs[0].ID+"/task-graphs", `{"name":"From an attacker"}`, "http://attacker.example")
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "origin not allowed") {
		t.Fatalf("cross-origin graph mutation status = %d, body=%s", response.Code, response.Body.String())
	}
}

func TestDemoTaskGraphAPIRejectsEmptyStepFields(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.EnsureDemoWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDemoWorkspace() error = %v", err)
	}
	orgs, err := store.ListOrganizations(ctx, user.ID)
	if err != nil || len(orgs) != 1 {
		t.Fatalf("ListOrganizations() = %#v, %v", orgs, err)
	}
	handler := NewHandler(store, HandlerOptions{DemoMode: true, DemoUser: user, AllowInsecureLoopbackHTTP: true})
	base := "/api/v1/orgs/" + orgs[0].ID + "/task-graphs"
	created := graphAPIRequest(handler, http.MethodPost, base, `{"name":"Release review"}`, "http://127.0.0.1:8080")
	var graph graphAPIResponse
	if err := json.Unmarshal(created.Body.Bytes(), &graph); err != nil {
		t.Fatalf("decode created graph: %v", err)
	}
	response := graphAPIRequest(handler, http.MethodPost, base+"/"+graph.ID+"/nodes", `{"title":"   ","prompt":""}`, "http://127.0.0.1:8080")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("empty step status = %d, body=%s", response.Code, response.Body.String())
	}
}

func TestTaskGraphMutationRequiresCSRFForSignedInUser(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.CreateLocalAccount(ctx, "graph-owner@example.test", "local password for graph owner")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	org, err := store.CreateOrganization(ctx, user.ID, "Graph workspace")
	if err != nil {
		t.Fatalf("CreateOrganization() error = %v", err)
	}
	session, err := store.CreateSession(ctx, user.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	handler := NewHandler(store, HandlerOptions{AllowInsecureLoopbackHTTP: true})
	path := "/api/v1/orgs/" + org.ID + "/task-graphs"
	makeRequest := func(csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"CSRF check"}`))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.Token})
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	if response := makeRequest(""); response.Code != http.StatusForbidden {
		t.Fatalf("graph creation without CSRF status = %d, body=%s", response.Code, response.Body.String())
	}
	if response := makeRequest(session.CSRFToken); response.Code != http.StatusCreated {
		t.Fatalf("graph creation with valid CSRF status = %d, body=%s", response.Code, response.Body.String())
	}
}

func graphAPIRequest(handler http.Handler, method, path, body, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
