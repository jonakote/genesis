package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	orgstore "github.com/jonakote/genesis/genesis-engine/internal/store"
)

const (
	maxTaskGraphName  = 128
	maxTaskNodeTitle  = 128
	maxTaskNodeInput  = 20 << 10
	maxTaskGraphNodes = 100
)

type taskGraphDTO struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Status    string        `json:"status"`
	NodeCount int           `json:"node_count,omitempty"`
	CreatedAt string        `json:"created_at"`
	UpdatedAt string        `json:"updated_at"`
	Nodes     []taskNodeDTO `json:"nodes,omitempty"`
}

type taskNodeDTO struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Prompt    string   `json:"prompt"`
	Type      string   `json:"type"`
	Status    string   `json:"status"`
	Position  int      `json:"position"`
	DependsOn []string `json:"depends_on"`
}

func (h *httpHandler) taskGraphs(w http.ResponseWriter, r *http.Request) {
	user, sessionToken, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost && (!h.requireCSRF(w, r, sessionToken) || !h.checkOrigin(w, r)) {
		return
	}
	org, ok := h.openAuthorizedOrg(w, r.Context(), user.ID, r.PathValue("orgID"))
	if !ok {
		return
	}
	defer org.Close()

	switch r.Method {
	case http.MethodGet:
		rows, err := org.DB().QueryContext(r.Context(), `
			SELECT g.id,g.name,g.status,g.created_at,g.updated_at,
			       (SELECT count(*) FROM task_nodes n WHERE n.graph_id=g.id)
			FROM task_graphs g ORDER BY g.created_at,g.id`)
		if err != nil {
			http.Error(w, "could not list task graphs", http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		graphs := make([]taskGraphDTO, 0)
		for rows.Next() {
			var graph taskGraphDTO
			if err := rows.Scan(&graph.ID, &graph.Name, &graph.Status, &graph.CreatedAt, &graph.UpdatedAt, &graph.NodeCount); err != nil {
				http.Error(w, "could not list task graphs", http.StatusInternalServerError)
				return
			}
			graphs = append(graphs, graph)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "could not list task graphs", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"graphs": graphs})
	case http.MethodPost:
		var input struct {
			Name string `json:"name"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" || len(input.Name) > maxTaskGraphName {
			http.Error(w, "graph name must be between 1 and 128 characters", http.StatusBadRequest)
			return
		}
		id, err := randomID("graph_")
		if err != nil {
			http.Error(w, "could not create task graph", http.StatusInternalServerError)
			return
		}
		now := timestamp()
		if _, err := org.DB().ExecContext(r.Context(), `INSERT INTO task_graphs(id,name,status,created_at,updated_at) VALUES (?,?, 'active', ?, ?)`, id, input.Name, now, now); err != nil {
			http.Error(w, "could not create task graph", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, taskGraphDTO{ID: id, Name: input.Name, Status: "active", CreatedAt: now, UpdatedAt: now, Nodes: []taskNodeDTO{}})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *httpHandler) taskGraph(w http.ResponseWriter, r *http.Request) {
	user, _, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	org, ok := h.openAuthorizedOrg(w, r.Context(), user.ID, r.PathValue("orgID"))
	if !ok {
		return
	}
	defer org.Close()

	graph, err := loadTaskGraph(r.Context(), org.DB(), r.PathValue("graphID"))
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "task graph not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "could not load task graph", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, graph)
}

func (h *httpHandler) taskGraphNodes(w http.ResponseWriter, r *http.Request) {
	user, sessionToken, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	if !h.requireCSRF(w, r, sessionToken) || !h.checkOrigin(w, r) {
		return
	}
	org, ok := h.openAuthorizedOrg(w, r.Context(), user.ID, r.PathValue("orgID"))
	if !ok {
		return
	}
	defer org.Close()

	var input struct {
		Title  string `json:"title"`
		Prompt string `json:"prompt"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Prompt = strings.TrimSpace(input.Prompt)
	if input.Title == "" || len(input.Title) > maxTaskNodeTitle {
		http.Error(w, "step title must be between 1 and 128 characters", http.StatusBadRequest)
		return
	}
	if input.Prompt == "" || len(input.Prompt) > maxTaskNodeInput {
		http.Error(w, "step instructions must be between 1 and 20480 bytes", http.StatusBadRequest)
		return
	}

	db := org.DB()
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	graphID := r.PathValue("graphID")
	var graphStatus string
	if err := tx.QueryRowContext(r.Context(), `SELECT status FROM task_graphs WHERE id=?`, graphID).Scan(&graphStatus); errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "task graph not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "could not load task graph", http.StatusInternalServerError)
		return
	}
	if graphStatus != "active" {
		http.Error(w, "task graph is not editable", http.StatusConflict)
		return
	}
	var count int
	if err := tx.QueryRowContext(r.Context(), `SELECT count(*) FROM task_nodes WHERE graph_id=?`, graphID).Scan(&count); err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	if count >= maxTaskGraphNodes {
		http.Error(w, "task graph has reached the 100-step limit", http.StatusConflict)
		return
	}
	position := 0
	dependsOn := []string{}
	if count > 0 {
		var previousID string
		if err := tx.QueryRowContext(r.Context(), `SELECT id FROM task_nodes WHERE graph_id=? ORDER BY position DESC,created_at DESC,id DESC LIMIT 1`, graphID).Scan(&previousID); err != nil {
			http.Error(w, "could not add task step", http.StatusInternalServerError)
			return
		}
		dependsOn = append(dependsOn, previousID)
		position = count
	}
	dependsJSON, err := json.Marshal(dependsOn)
	if err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	id, err := randomID("node_")
	if err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	now := timestamp()
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO task_nodes(id,graph_id,node_type,status,depends_on_json,checkpoint_json,created_at,updated_at,title,input_text,position) VALUES (?,?, 'tool_call','pending',?,'{}',?,?,?,?,?)`, id, graphID, string(dependsJSON), now, now, input.Title, input.Prompt, position); err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE task_graphs SET updated_at=? WHERE id=?`, now, graphID); err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "could not add task step", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, taskNodeDTO{ID: id, Title: input.Title, Prompt: input.Prompt, Type: "tool_call", Status: "pending", Position: position, DependsOn: dependsOn})
}

func (h *httpHandler) openAuthorizedOrg(w http.ResponseWriter, ctx context.Context, userID, orgID string) (*orgstore.OrgStore, bool) {
	organizations, err := h.store.ListOrganizations(ctx, userID)
	if err != nil {
		http.Error(w, "could not verify organization access", http.StatusInternalServerError)
		return nil, false
	}
	active := false
	for _, organization := range organizations {
		if organization.ID == orgID && organization.Status == "active" {
			active = true
			break
		}
	}
	if !active {
		http.Error(w, "not authorized", http.StatusForbidden)
		return nil, false
	}
	org, err := orgstore.OpenOrg(ctx, h.store.Home(), orgID)
	if err != nil {
		http.Error(w, "could not open organization data", http.StatusInternalServerError)
		return nil, false
	}
	return org, true
}

func loadTaskGraph(ctx context.Context, db *sql.DB, graphID string) (taskGraphDTO, error) {
	var graph taskGraphDTO
	if err := db.QueryRowContext(ctx, `SELECT id,name,status,created_at,updated_at FROM task_graphs WHERE id=?`, graphID).Scan(&graph.ID, &graph.Name, &graph.Status, &graph.CreatedAt, &graph.UpdatedAt); err != nil {
		return taskGraphDTO{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id,title,input_text,node_type,status,position,depends_on_json FROM task_nodes WHERE graph_id=? ORDER BY position,created_at,id`, graphID)
	if err != nil {
		return taskGraphDTO{}, fmt.Errorf("query task graph nodes: %w", err)
	}
	defer rows.Close()
	graph.Nodes = make([]taskNodeDTO, 0)
	for rows.Next() {
		var node taskNodeDTO
		var dependsJSON string
		if err := rows.Scan(&node.ID, &node.Title, &node.Prompt, &node.Type, &node.Status, &node.Position, &dependsJSON); err != nil {
			return taskGraphDTO{}, fmt.Errorf("scan task graph node: %w", err)
		}
		if err := json.Unmarshal([]byte(dependsJSON), &node.DependsOn); err != nil {
			return taskGraphDTO{}, fmt.Errorf("decode task graph dependencies: %w", err)
		}
		if node.DependsOn == nil {
			node.DependsOn = []string{}
		}
		graph.Nodes = append(graph.Nodes, node)
	}
	if err := rows.Err(); err != nil {
		return taskGraphDTO{}, fmt.Errorf("read task graph nodes: %w", err)
	}
	graph.NodeCount = len(graph.Nodes)
	return graph, nil
}
