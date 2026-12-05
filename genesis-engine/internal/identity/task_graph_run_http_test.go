package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	orgstore "github.com/jonakote/genesis/genesis-engine/internal/store"
	"github.com/jonakote/genesis/genesis-engine/internal/taskgraph"
)

type runTestAdapter struct {
	calls []taskgraph.Invocation
	fail  error
}

func (adapter *runTestAdapter) Call(_ context.Context, invocation taskgraph.Invocation) (string, error) {
	adapter.calls = append(adapter.calls, invocation)
	if adapter.fail != nil && invocation.StepID == "node-2" {
		return "", adapter.fail
	}
	return invocation.StepID + " output", nil
}

type taskRunFixture struct {
	store   *Store
	user    User
	orgID   string
	graphID string
	session SessionCredentials
}

func newTaskRunFixture(t *testing.T, demo bool) taskRunFixture {
	t.Helper()
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	var user User
	var orgID string
	if demo {
		user, err = store.EnsureDemoWorkspace(ctx)
		if err != nil {
			t.Fatalf("EnsureDemoWorkspace() error = %v", err)
		}
		orgs, err := store.ListOrganizations(ctx, user.ID)
		if err != nil || len(orgs) != 1 {
			t.Fatalf("ListOrganizations() = %#v, %v", orgs, err)
		}
		orgID = orgs[0].ID
	} else {
		user, err = store.CreateLocalAccount(ctx, "run-owner@example.test", "local password for run owner")
		if err != nil {
			t.Fatalf("CreateLocalAccount() error = %v", err)
		}
		org, err := store.CreateOrganization(ctx, user.ID, "Run workspace")
		if err != nil {
			t.Fatalf("CreateOrganization() error = %v", err)
		}
		orgID = org.ID
	}

	var session SessionCredentials
	if !demo {
		session, err = store.CreateSession(ctx, user.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
		if err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
	}
	org, err := orgstore.OpenOrg(ctx, store.Home(), orgID)
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	graphID := "graph-run-test"
	now := timestamp()
	if _, err := org.DB().Exec(`INSERT INTO task_graphs(id,name,status,created_at,updated_at) VALUES (?,?, 'active', ?, ?)`, graphID, "Run test", now, now); err != nil {
		_ = org.Close()
		t.Fatalf("insert graph: %v", err)
	}
	for i, node := range []struct{ id, title, prompt, deps string }{
		{"node-1", "First", "do first", "[]"},
		{"node-2", "Second", "do second", `["node-1"]`},
	} {
		if _, err := org.DB().Exec(`INSERT INTO task_nodes(id,graph_id,node_type,status,depends_on_json,checkpoint_json,created_at,updated_at,title,input_text,position) VALUES (?,?, 'tool_call','pending',?,'{}',?,?,?,?,?)`, node.id, graphID, node.deps, now, now, node.title, node.prompt, i); err != nil {
			_ = org.Close()
			t.Fatalf("insert node %s: %v", node.id, err)
		}
	}
	if err := org.Close(); err != nil {
		t.Fatalf("Close() org store: %v", err)
	}
	return taskRunFixture{store: store, user: user, orgID: orgID, graphID: graphID, session: session}
}

func (fixture taskRunFixture) runRequest(handler http.Handler, csrf bool, origin string) *httptest.ResponseRecorder {
	path := "/api/v1/orgs/" + fixture.orgID + "/task-graphs/" + fixture.graphID + "/runs"
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.Host = "127.0.0.1:8080"
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if fixture.session.Token != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: fixture.session.Token})
	}
	if csrf && fixture.session.CSRFToken != "" {
		req.Header.Set("X-CSRF-Token", fixture.session.CSRFToken)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAuthenticatedTaskGraphRunPersistsHistoryWithoutMutatingNodes(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	adapter := &runTestAdapter{}
	runner := taskgraph.NewRunner(adapter)
	handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: runner, AllowInsecureLoopbackHTTP: true})
	response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
	if response.Code != http.StatusOK {
		t.Fatalf("run status = %d, body=%s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var result struct {
		GraphID   string             `json:"graph_id"`
		Status    string             `json:"status"`
		Persisted bool               `json:"persisted"`
		Steps     []taskgraph.Result `json:"steps"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode run response: %v", err)
	}
	if result.GraphID != fixture.graphID || result.Status != "completed" || !result.Persisted || len(result.Steps) != 2 {
		t.Fatalf("run response = %#v", result)
	}
	if len(adapter.calls) != 2 || adapter.calls[0].StepID != "node-1" || adapter.calls[1].StepID != "node-2" || adapter.calls[1].PreviousOutput != "node-1 output" {
		t.Fatalf("adapter calls = %#v", adapter.calls)
	}
	org, err := orgstore.OpenOrg(context.Background(), fixture.store.Home(), fixture.orgID)
	if err != nil {
		t.Fatalf("reopen org store: %v", err)
	}
	defer org.Close()
	var pending int
	if err := org.DB().QueryRow(`SELECT count(*) FROM task_nodes WHERE graph_id=? AND status='pending'`, fixture.graphID).Scan(&pending); err != nil {
		t.Fatalf("query node status: %v", err)
	}
	if pending != 2 {
		t.Fatalf("task nodes changed after run: pending count = %d", pending)
	}
	var runCount int
	if err := org.DB().QueryRow(`SELECT count(*) FROM task_graph_runs WHERE graph_id=? AND status='completed'`, fixture.graphID).Scan(&runCount); err != nil {
		t.Fatalf("query run history: %v", err)
	}
	if runCount != 1 {
		t.Fatalf("persisted completed run count = %d, want 1", runCount)
	}
}

func TestAuthenticatedTaskGraphRunUsesLocalCommandAdapter(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	handler := NewHandler(fixture.store, HandlerOptions{
		TaskGraphExecutor:         taskgraph.NewRunner(&taskgraph.CommandAdapter{Path: "/bin/cat"}),
		AllowInsecureLoopbackHTTP: true,
	})
	response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
	if response.Code != http.StatusOK {
		t.Fatalf("run status = %d, body=%s", response.Code, response.Body.String())
	}
	var result struct {
		Persisted bool               `json:"persisted"`
		Steps     []taskgraph.Result `json:"steps"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode run response: %v", err)
	}
	if !result.Persisted || len(result.Steps) != 2 {
		t.Fatalf("command-adapter response = %#v", result)
	}
	if !strings.Contains(result.Steps[0].Output, `"prompt":"do first"`) || !strings.Contains(result.Steps[1].Output, "do second") {
		t.Fatalf("command adapter outputs = %#v", result.Steps)
	}
}

func TestTaskGraphRunHistoryListsPastRunsNewestFirst(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	adapter := &runTestAdapter{}
	handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})
	var runIDs []string
	for i := 0; i < 2; i++ {
		response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
		if response.Code != http.StatusOK {
			t.Fatalf("run #%d status = %d, body=%s", i, response.Code, response.Body.String())
		}
		var created struct {
			RunID string `json:"run_id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.RunID == "" {
			t.Fatalf("decode created run #%d: %#v, err=%v", i, created, err)
		}
		runIDs = append(runIDs, created.RunID)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+fixture.orgID+"/task-graphs/"+fixture.graphID+"/runs", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: fixture.session.Token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list runs status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var result struct {
		Limit int `json:"limit"`
		Runs  []struct {
			ID     string             `json:"id"`
			Status string             `json:"status"`
			Steps  []taskgraph.Result `json:"steps"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode run history: %v", err)
	}
	if len(result.Runs) != 2 || result.Limit != maxTaskGraphRunsPerPage {
		t.Fatalf("run history = %#v, want 2 entries and limit %d", result, maxTaskGraphRunsPerPage)
	}
	if result.Runs[0].ID != runIDs[1] || result.Runs[1].ID != runIDs[0] {
		t.Fatalf("run history order = [%s %s], want newest first [%s %s]", result.Runs[0].ID, result.Runs[1].ID, runIDs[1], runIDs[0])
	}
	for _, run := range result.Runs {
		if run.Status != "completed" || len(run.Steps) != 2 {
			t.Fatalf("run history entry = %#v", run)
		}
	}
}

func TestTaskGraphRunHistoryReclaimsStaleRunningRowsAsFailed(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	org, err := orgstore.OpenOrg(context.Background(), fixture.store.Home(), fixture.orgID)
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	staleStartedAt := "2000-01-01T00:00:00.000000000Z"
	if _, err := org.DB().Exec(`INSERT INTO task_graph_runs(id,graph_id,status,triggered_by,results_json,started_at) VALUES ('run-stale',?,'running',?,'[]',?)`,
		fixture.graphID, fixture.user.ID, staleStartedAt); err != nil {
		t.Fatalf("insert stale running row: %v", err)
	}
	if err := org.Close(); err != nil {
		t.Fatalf("Close() org store: %v", err)
	}

	handler := NewHandler(fixture.store, HandlerOptions{AllowInsecureLoopbackHTTP: true})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+fixture.orgID+"/task-graphs/"+fixture.graphID+"/runs", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: fixture.session.Token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list runs status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		Runs []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode run history: %v", err)
	}
	if len(result.Runs) != 1 || result.Runs[0].ID != "run-stale" || result.Runs[0].Status != "failed" || !strings.Contains(result.Runs[0].Error, "interrupted") {
		t.Fatalf("stale run was not reclaimed: %#v", result.Runs)
	}

	// A run started by this same process is never swept, even though the
	// sweep also runs on the request opening the org database below.
	adapter := &runTestAdapter{}
	activeHandler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})
	response := fixture.runRequest(activeHandler, true, "http://127.0.0.1:8080")
	if response.Code != http.StatusOK {
		t.Fatalf("own run status = %d, body=%s", response.Code, response.Body.String())
	}
	var created struct {
		RunID  string `json:"run_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.Status != "completed" {
		t.Fatalf("own run response = %#v, err=%v", created, err)
	}
}

func TestTaskGraphRunHistoryRequiresAuthenticationAndMembership(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	handler := NewHandler(fixture.store, HandlerOptions{AllowInsecureLoopbackHTTP: true})
	path := "/api/v1/orgs/" + fixture.orgID + "/task-graphs/" + fixture.graphID + "/runs"

	unauthenticated := httptest.NewRequest(http.MethodGet, path, nil)
	unauthenticated.Host = "127.0.0.1:8080"
	unauthenticatedRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticatedRec, unauthenticated)
	if unauthenticatedRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list status = %d", unauthenticatedRec.Code)
	}

	other, err := fixture.store.CreateLocalAccount(context.Background(), "history-non-member@example.test", "local password for history non member")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	session, err := fixture.store.CreateSession(context.Background(), other.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	nonMember := httptest.NewRequest(http.MethodGet, path, nil)
	nonMember.Host = "127.0.0.1:8080"
	nonMember.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.Token})
	nonMemberRec := httptest.NewRecorder()
	handler.ServeHTTP(nonMemberRec, nonMember)
	if nonMemberRec.Code != http.StatusForbidden {
		t.Fatalf("non-member list status = %d", nonMemberRec.Code)
	}
	missingGraph := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+fixture.orgID+"/task-graphs/missing-graph/runs", nil)
	missingGraph.Host = "127.0.0.1:8080"
	missingGraph.AddCookie(&http.Cookie{Name: sessionCookieName, Value: fixture.session.Token})
	missingGraphRec := httptest.NewRecorder()
	handler.ServeHTTP(missingGraphRec, missingGraph)
	if missingGraphRec.Code != http.StatusNotFound {
		t.Fatalf("missing graph history status = %d, body=%s", missingGraphRec.Code, missingGraphRec.Body.String())
	}
}

func TestTaskGraphRunRetentionKeepsLatestHundredCompletedRecords(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	org, err := orgstore.OpenOrg(context.Background(), fixture.store.Home(), fixture.orgID)
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()
	for i := 0; i < maxTaskGraphRunHistory+5; i++ {
		startedAt := timestamp()
		runID, err := beginTaskGraphRun(context.Background(), org.DB(), fixture.graphID, fixture.user.ID, startedAt)
		if err != nil {
			t.Fatalf("begin run %d: %v", i, err)
		}
		if !finishTaskGraphRun(context.Background(), org.DB(), runID, "completed", "", []taskgraph.Result{}) {
			t.Fatalf("finish run %d failed", i)
		}
	}
	var count int
	if err := org.DB().QueryRow(`SELECT count(*) FROM task_graph_runs`).Scan(&count); err != nil {
		t.Fatalf("count retained runs: %v", err)
	}
	if count != maxTaskGraphRunHistory {
		t.Fatalf("retained run count = %d, want %d", count, maxTaskGraphRunHistory)
	}
}

func TestDemoModeBlocksTaskGraphExecutionEvenWithExecutor(t *testing.T) {
	fixture := newTaskRunFixture(t, true)
	adapter := &runTestAdapter{}
	handler := NewHandler(fixture.store, HandlerOptions{
		DemoMode: true, DemoUser: fixture.user, AllowInsecureLoopbackHTTP: true,
		TaskGraphExecutor: taskgraph.NewRunner(adapter),
	})
	response := fixture.runRequest(handler, false, "http://127.0.0.1:8080")
	if response.Code != http.StatusForbidden {
		t.Fatalf("demo run status = %d, body=%s", response.Code, response.Body.String())
	}
	if len(adapter.calls) != 0 {
		t.Fatalf("demo mode invoked adapter: %#v", adapter.calls)
	}
}

func TestTaskGraphRunRequiresAuthenticationCSRFAndAllowedOrigin(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	adapter := &runTestAdapter{}
	handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})

	unauthenticated := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+fixture.orgID+"/task-graphs/"+fixture.graphID+"/runs", nil)
	unauthenticated.Header.Set("Origin", "http://127.0.0.1:8080")
	unauthenticated.Host = "127.0.0.1:8080"
	unauthenticatedResponse := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticatedResponse, unauthenticated)
	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated run status = %d", unauthenticatedResponse.Code)
	}
	if response := fixture.runRequest(handler, false, "http://127.0.0.1:8080"); response.Code != http.StatusForbidden {
		t.Fatalf("run without CSRF status = %d, body=%s", response.Code, response.Body.String())
	}
	if response := fixture.runRequest(handler, true, "http://attacker.example"); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin run status = %d, body=%s", response.Code, response.Body.String())
	}
	if len(adapter.calls) != 0 {
		t.Fatalf("adapter called for rejected request: %#v", adapter.calls)
	}
}

func TestTaskGraphRunUnavailableWithoutExplicitExecutor(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	for _, executor := range []taskgraph.Executor{nil, taskgraph.NewRunner(nil)} {
		handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: executor, AllowInsecureLoopbackHTTP: true})
		response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("run without available executor status = %d, body=%s", response.Code, response.Body.String())
		}
	}
}

func TestTaskGraphRunStopsOnAdapterErrorWithoutLeakingError(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	adapter := &runTestAdapter{fail: errors.New("private adapter failure")}
	handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})
	response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
	if response.Code != http.StatusBadGateway {
		t.Fatalf("failed run status = %d, body=%s", response.Code, response.Body.String())
	}
	if response.Body.String() == "" || strings.Contains(response.Body.String(), "private adapter failure") {
		t.Fatalf("adapter error was exposed: %q", response.Body.String())
	}
	if len(adapter.calls) != 2 {
		t.Fatalf("adapter calls after failure = %#v", adapter.calls)
	}
	org, err := orgstore.OpenOrg(context.Background(), fixture.store.Home(), fixture.orgID)
	if err != nil {
		t.Fatalf("reopen org store: %v", err)
	}
	defer org.Close()
	var status, errorMessage, resultsJSON string
	if err := org.DB().QueryRow(`SELECT status,error_message,results_json FROM task_graph_runs WHERE graph_id=?`, fixture.graphID).Scan(&status, &errorMessage, &resultsJSON); err != nil {
		t.Fatalf("query failed run: %v", err)
	}
	if status != "failed" || errorMessage != "task graph execution failed" || strings.Contains(errorMessage, "private adapter failure") {
		t.Fatalf("persisted error status/message = %q/%q", status, errorMessage)
	}
	var partial []taskgraph.Result
	if err := json.Unmarshal([]byte(resultsJSON), &partial); err != nil {
		t.Fatalf("decode partial results: %v", err)
	}
	if len(partial) != 1 || partial[0].StepID != "node-1" {
		t.Fatalf("persisted partial results = %#v", partial)
	}
}

func TestTaskGraphRunRejectsInactiveAndNonLinearGraphs(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		query        string
		withGraphArg bool
	}{
		{"inactive graph", `UPDATE task_graphs SET status='paused' WHERE id=?`, true},
		{"non-linear plan", `UPDATE task_nodes SET depends_on_json='[]' WHERE id='node-2'`, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newTaskRunFixture(t, false)
			org, err := orgstore.OpenOrg(context.Background(), fixture.store.Home(), fixture.orgID)
			if err != nil {
				t.Fatalf("OpenOrg() error = %v", err)
			}
			if scenario.withGraphArg {
				if _, err := org.DB().Exec(scenario.query, fixture.graphID); err != nil {
					_ = org.Close()
					t.Fatalf("mutate graph: %v", err)
				}
			} else if _, err := org.DB().Exec(scenario.query); err != nil {
				_ = org.Close()
				t.Fatalf("mutate graph: %v", err)
			}
			if err := org.Close(); err != nil {
				t.Fatalf("Close() org store: %v", err)
			}
			adapter := &runTestAdapter{}
			handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})
			response := fixture.runRequest(handler, true, "http://127.0.0.1:8080")
			if response.Code != http.StatusConflict {
				t.Fatalf("run status = %d, body=%s", response.Code, response.Body.String())
			}
			if len(adapter.calls) != 0 {
				t.Fatalf("adapter called for rejected graph: %#v", adapter.calls)
			}
		})
	}
}

func TestTaskGraphRunRejectsNonMemberBeforeExecutor(t *testing.T) {
	fixture := newTaskRunFixture(t, false)
	other, err := fixture.store.CreateLocalAccount(context.Background(), "non-member@example.test", "local password for non member")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	session, err := fixture.store.CreateSession(context.Background(), other.ID, DefaultIdleSessionLifetime, DefaultAbsoluteSessionLifetime)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	adapter := &runTestAdapter{}
	handler := NewHandler(fixture.store, HandlerOptions{TaskGraphExecutor: taskgraph.NewRunner(adapter), AllowInsecureLoopbackHTTP: true})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+fixture.orgID+"/task-graphs/"+fixture.graphID+"/runs", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.Header.Set("X-CSRF-Token", session.CSRFToken)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.Token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-member run status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if len(adapter.calls) != 0 {
		t.Fatalf("non-member request invoked adapter: %#v", adapter.calls)
	}
}
