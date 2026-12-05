package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jonakote/genesis/genesis-engine/internal/taskgraph"
)

const (
	maxTaskGraphRunDuration = 20 * time.Second
	maxTaskGraphRunHistory  = 100
	maxTaskGraphRunsPerPage = 20
)

type taskGraphRunResponse struct {
	GraphID   string             `json:"graph_id"`
	RunID     string             `json:"run_id"`
	Status    string             `json:"status"`
	Persisted bool               `json:"persisted"`
	Steps     []taskgraph.Result `json:"steps"`
}

// sweepStaleTaskGraphRuns reclaims "running" rows left behind by a previous
// engine process that exited mid-run (crash, kill, restart). A row is only
// stale if it started before this process did: a run this process itself
// started always has started_at >= h.startedAt, so a genuinely in-flight run
// is never touched by a concurrent request opening the same org database.
func (h *httpHandler) sweepStaleTaskGraphRuns(parent context.Context, db *sql.DB) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
	defer cancel()
	_, _ = db.ExecContext(ctx, `UPDATE task_graph_runs SET status='failed',error_message=?,completed_at=? WHERE status='running' AND started_at<?`,
		"interrupted: the engine restarted before this run finished", taskGraphRunTimestamp(), h.startedAt)
}

func (h *httpHandler) taskGraphRun(w http.ResponseWriter, r *http.Request) {
	user, sessionToken, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, sessionToken) || !h.checkOrigin(w, r) {
		return
	}
	if h.opts.DemoMode {
		http.Error(w, "task execution is disabled in demo mode", http.StatusForbidden)
		return
	}
	org, ok := h.openAuthorizedOrg(w, r.Context(), user.ID, r.PathValue("orgID"))
	if !ok {
		return
	}
	defer org.Close()
	h.sweepStaleTaskGraphRuns(r.Context(), org.DB())

	graph, err := loadTaskGraph(r.Context(), org.DB(), r.PathValue("graphID"))
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "task graph not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "could not load task graph", http.StatusInternalServerError)
		return
	}
	if graph.Status != "active" {
		http.Error(w, "task graph is not runnable", http.StatusConflict)
		return
	}
	if h.opts.TaskGraphExecutor == nil {
		http.Error(w, "task execution is not configured", http.StatusServiceUnavailable)
		return
	}

	steps := make([]taskgraph.Step, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		steps = append(steps, taskgraph.Step{
			ID: node.ID, Title: node.Title, Prompt: node.Prompt,
			Type: node.Type, Position: node.Position, DependsOn: node.DependsOn,
		})
	}
	startedAt := taskGraphRunTimestamp()
	runID, err := beginTaskGraphRun(r.Context(), org.DB(), graph.ID, user.ID, startedAt)
	if err != nil {
		http.Error(w, "could not record task graph run", http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), maxTaskGraphRunDuration)
	defer cancel()
	results, runErr := h.opts.TaskGraphExecutor.Execute(ctx, steps)
	if runErr != nil {
		status := "failed"
		message := "task graph execution failed"
		httpStatus := http.StatusBadGateway
		switch {
		case errors.Is(runErr, taskgraph.ErrInvalidPlan):
			message = "task graph is not a valid linear plan"
			httpStatus = http.StatusConflict
		case errors.Is(runErr, taskgraph.ErrUnavailable):
			message = "task execution is not configured"
			httpStatus = http.StatusServiceUnavailable
		case errors.Is(runErr, context.DeadlineExceeded):
			message = "task graph execution timed out"
			httpStatus = http.StatusGatewayTimeout
		case errors.Is(runErr, context.Canceled):
			message = "task graph execution canceled"
			httpStatus = http.StatusBadGateway
		}
		if !finishTaskGraphRun(r.Context(), org.DB(), runID, status, message, results) {
			http.Error(w, "task graph failed and run history could not be finalized", http.StatusInternalServerError)
			return
		}
		http.Error(w, message, httpStatus)
		return
	}
	if !finishTaskGraphRun(r.Context(), org.DB(), runID, "completed", "", results) {
		http.Error(w, "task graph completed but run history could not be finalized", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, taskGraphRunResponse{
		GraphID: graph.ID, RunID: runID, Status: "completed", Persisted: true, Steps: results,
	})
}

func taskGraphRunTimestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// beginTaskGraphRun records the attempt before executing an external worker.
// A crash leaves a visible running record instead of an untracked execution.
func beginTaskGraphRun(ctx context.Context, db *sql.DB, graphID, actorID, startedAt string) (string, error) {
	id, err := randomID("run_")
	if err != nil {
		return "", err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO task_graph_runs(id,graph_id,status,triggered_by,results_json,started_at) VALUES (?,?,'running',?,'[]',?)`, id, graphID, actorID, startedAt)
	if err != nil {
		return "", err
	}
	return id, nil
}

// finishTaskGraphRun records bounded step results and a sanitized status.
// The detached short timeout lets a disconnected client still finalize history.
func finishTaskGraphRun(parent context.Context, db *sql.DB, runID, status, errorMessage string, results []taskgraph.Result) bool {
	if status != "completed" && status != "failed" {
		return false
	}
	if results == nil {
		results = []taskgraph.Result{}
	}
	resultsJSON, err := json.Marshal(results)
	if err != nil {
		return false
	}
	var errorValue any
	if errorMessage != "" {
		errorValue = errorMessage
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE task_graph_runs SET status=?,error_message=?,results_json=?,completed_at=? WHERE id=? AND status='running'`, status, errorValue, string(resultsJSON), taskGraphRunTimestamp(), runID)
	if err != nil {
		return false
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return false
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_graph_runs WHERE id IN (
		SELECT id FROM task_graph_runs WHERE status IN ('completed','failed')
		ORDER BY started_at DESC,id DESC LIMIT -1 OFFSET ?
	)`, maxTaskGraphRunHistory); err != nil {
		return false
	}
	return tx.Commit() == nil
}

type taskGraphRunHistoryEntry struct {
	ID          string             `json:"id"`
	Status      string             `json:"status"`
	Error       string             `json:"error,omitempty"`
	Steps       []taskgraph.Result `json:"steps"`
	StartedAt   string             `json:"started_at"`
	CompletedAt string             `json:"completed_at,omitempty"`
}

func (h *httpHandler) taskGraphRunHistory(w http.ResponseWriter, r *http.Request) {
	user, _, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	org, ok := h.openAuthorizedOrg(w, r.Context(), user.ID, r.PathValue("orgID"))
	if !ok {
		return
	}
	defer org.Close()
	h.sweepStaleTaskGraphRuns(r.Context(), org.DB())

	graphID := r.PathValue("graphID")
	var exists int
	if err := org.DB().QueryRowContext(r.Context(), `SELECT 1 FROM task_graphs WHERE id=?`, graphID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "task graph not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "could not load task graph", http.StatusInternalServerError)
		return
	}
	rows, err := org.DB().QueryContext(r.Context(), `
		SELECT id,status,error_message,results_json,started_at,completed_at
		FROM task_graph_runs WHERE graph_id=? ORDER BY started_at DESC, id DESC LIMIT ?`, graphID, maxTaskGraphRunsPerPage)
	if err != nil {
		http.Error(w, "could not list task graph runs", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	runs := make([]taskGraphRunHistoryEntry, 0)
	for rows.Next() {
		var entry taskGraphRunHistoryEntry
		var errMsg sql.NullString
		var completedAt sql.NullString
		var resultsJSON string
		if err := rows.Scan(&entry.ID, &entry.Status, &errMsg, &resultsJSON, &entry.StartedAt, &completedAt); err != nil {
			http.Error(w, "could not list task graph runs", http.StatusInternalServerError)
			return
		}
		entry.Error = errMsg.String
		entry.CompletedAt = completedAt.String
		if err := json.Unmarshal([]byte(resultsJSON), &entry.Steps); err != nil {
			http.Error(w, "could not list task graph runs", http.StatusInternalServerError)
			return
		}
		runs = append(runs, entry)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "could not list task graph runs", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "limit": maxTaskGraphRunsPerPage})
}
