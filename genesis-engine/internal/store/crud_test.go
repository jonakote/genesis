package store

import (
	"context"
	"database/sql"
	"testing"
)

func TestV1TablesSupportCRUDAndConstraints(t *testing.T) {
	ctx := context.Background()
	org, err := OpenOrg(ctx, t.TempDir(), "org_crud")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()

	mustExec := func(query string, args ...any) sql.Result {
		t.Helper()
		result, err := org.DB().ExecContext(ctx, query, args...)
		if err != nil {
			t.Fatalf("execute %q: %v", query, err)
		}
		return result
	}
	mustReject := func(query string, args ...any) {
		t.Helper()
		if _, err := org.DB().ExecContext(ctx, query, args...); err == nil {
			t.Fatalf("invalid statement succeeded: %q", query)
		}
	}
	mustAffectOne := func(result sql.Result, operation string) {
		t.Helper()
		n, err := result.RowsAffected()
		if err != nil {
			t.Fatalf("%s RowsAffected(): %v", operation, err)
		}
		if n != 1 {
			t.Fatalf("%s affected %d rows, want 1", operation, n)
		}
	}

	// Verify representative constraints before inserting the valid graph.
	mustReject(`INSERT INTO workers(id, name, kind, created_at, updated_at) VALUES ('bad-worker', 'Bad', 'unknown', 'now', 'now')`)
	mustReject(`INSERT INTO task_nodes(id, graph_id, node_type, created_at, updated_at) VALUES ('orphan-node', 'missing-graph', 'tool_call', 'now', 'now')`)
	mustReject(`INSERT INTO sessions(id, worker_id, created_at, updated_at) VALUES ('orphan-session', 'missing-worker', 'now', 'now')`)
	mustReject(`INSERT INTO messages(id, session_id, role, content, created_at) VALUES ('orphan-message', 'missing-session', 'user', 'x', 'now')`)
	mustReject(`INSERT INTO budgets(id, scope, scope_ref, limit_cents, created_at, updated_at) VALUES ('bad-budget', 'team', 'x', 1, 'now', 'now')`)
	mustReject(`INSERT INTO archive_snapshots(id, kind, path, created_at) VALUES ('bad-archive', 'unknown', 'x', 'now')`)
	mustReject(`INSERT INTO conductor_runs(id, task_node_id, goal, created_at, updated_at) VALUES ('orphan-run', 'missing-node', 'x', 'now', 'now')`)
	mustReject(`INSERT INTO conductor_work_items(id, conductor_run_id, description, created_at, updated_at) VALUES ('orphan-item', 'missing-run', 'x', 'now', 'now')`)
	mustReject(`INSERT INTO task_graph_runs(id, graph_id, status, triggered_by, started_at, completed_at) VALUES ('orphan-run-record', 'missing-graph', 'completed', 'user-1', 'now', 'now')`)
	mustReject(`INSERT INTO task_graph_runs(id, graph_id, status, triggered_by, started_at, completed_at) VALUES ('bad-status', 'missing-graph', 'unknown', 'user-1', 'now', 'now')`)

	mustExec(`INSERT INTO workers(id, name, kind, adapter_type, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, "worker-1", "Worker", "adapter", "cli", "now", "now")
	mustExec(`INSERT INTO task_graphs(id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, "graph-1", "Graph", "now", "now")
	mustExec(`INSERT INTO task_nodes(id, graph_id, node_type, worker_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, "node-1", "graph-1", "tool_call", "worker-1", "now", "now")
	mustExec(`INSERT INTO conductor_runs(id, task_node_id, goal, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, "run-1", "node-1", "Goal", "now", "now")
	mustExec(`INSERT INTO sessions(id, worker_id, task_node_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, "session-1", "worker-1", "node-1", "now", "now")
	mustExec(`INSERT INTO conductor_work_items(id, conductor_run_id, description, session_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, "item-1", "run-1", "Work", "session-1", "now", "now")
	mustExec(`INSERT INTO messages(id, session_id, role, content, created_at) VALUES (?, ?, ?, ?, ?)`, "message-1", "session-1", "user", "Initial", "now")
	mustExec(`INSERT INTO hooks(id, trigger_type, target_node_id, created_at) VALUES (?, ?, ?, ?)`, "hook-1", "task_complete", "node-1", "now")
	mustExec(`INSERT INTO budgets(id, scope, scope_ref, limit_cents, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, "budget-1", "worker", "worker-1", 1000, "now", "now")
	mustExec(`INSERT INTO audit_log(id, task_node_id, worker_id, actor, action, created_at) VALUES (?, ?, ?, ?, ?, ?)`, "audit-1", "node-1", "worker-1", "worker-1", "started", "now")
	mustExec(`INSERT INTO skill_usage(skill_slug, use_count, last_used_at) VALUES (?, ?, ?)`, "review", 1, "now")
	mustExec(`INSERT INTO archive_snapshots(id, kind, path, created_at) VALUES (?, ?, ?, ?)`, "archive-1", "manual_export", "archives/one.gnx", "now")
	mustExec(`INSERT INTO task_graph_runs(id, graph_id, status, triggered_by, results_json, started_at, completed_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, "run-record-1", "graph-1", "completed", "user-1", "[]", "now", "now")

	// Exercise row-level constraints that require valid parent records first.
	mustReject(`INSERT INTO task_graphs(id, name, created_at, updated_at) VALUES ('graph-1', 'duplicate', 'now', 'now')`)
	mustReject(`INSERT INTO task_nodes(id, graph_id, node_type, created_at, updated_at) VALUES ('bad-node-type', 'graph-1', 'unknown', 'now', 'now')`)
	mustReject(`INSERT INTO hooks(id, trigger_type, target_node_id, created_at) VALUES ('orphan-hook', 'task_complete', 'missing-node', 'now')`)
	mustReject(`INSERT INTO audit_log(id, task_node_id, worker_id, actor, action, created_at) VALUES ('orphan-audit', 'node-1', 'missing-worker', 'x', 'x', 'now')`)
	mustReject(`INSERT INTO skill_usage(skill_slug, use_count) VALUES ('review', 2)`)
	mustReject(`INSERT INTO schema_migrations(version, applied_at) VALUES (1, 'duplicate')`)

	checks := []struct {
		table, predicate, key string
	}{
		{"workers", "id", "worker-1"},
		{"task_graphs", "id", "graph-1"},
		{"task_nodes", "id", "node-1"},
		{"conductor_runs", "id", "run-1"},
		{"conductor_work_items", "id", "item-1"},
		{"sessions", "id", "session-1"},
		{"messages", "id", "message-1"},
		{"hooks", "id", "hook-1"},
		{"budgets", "id", "budget-1"},
		{"audit_log", "id", "audit-1"},
		{"skill_usage", "skill_slug", "review"},
		{"archive_snapshots", "id", "archive-1"},
		{"task_graph_runs", "id", "run-record-1"},
	}
	for _, check := range checks {
		t.Run("read/"+check.table, func(t *testing.T) {
			var count int
			query := `SELECT count(*) FROM ` + check.table + ` WHERE ` + check.predicate + ` = ?`
			if err := org.DB().QueryRowContext(ctx, query, check.key).Scan(&count); err != nil {
				t.Fatalf("read %s: %v", check.table, err)
			}
			if count != 1 {
				t.Fatalf("%s row count = %d, want 1", check.table, count)
			}
		})
	}

	updates := []struct {
		query string
		args  []any
		name  string
	}{
		{`UPDATE workers SET name = ? WHERE id = ?`, []any{"Worker updated", "worker-1"}, "workers"},
		{`UPDATE task_graphs SET name = ? WHERE id = ?`, []any{"Graph updated", "graph-1"}, "task_graphs"},
		{`UPDATE task_nodes SET status = ? WHERE id = ?`, []any{"done", "node-1"}, "task_nodes"},
		{`UPDATE conductor_runs SET goal = ? WHERE id = ?`, []any{"Goal updated", "run-1"}, "conductor_runs"},
		{`UPDATE conductor_work_items SET description = ? WHERE id = ?`, []any{"Work updated", "item-1"}, "conductor_work_items"},
		{`UPDATE sessions SET status = ? WHERE id = ?`, []any{"ended", "session-1"}, "sessions"},
		{`UPDATE messages SET content = ? WHERE id = ?`, []any{"Updated message", "message-1"}, "messages"},
		{`UPDATE hooks SET enabled = ? WHERE id = ?`, []any{0, "hook-1"}, "hooks"},
		{`UPDATE budgets SET spent_cents = ? WHERE id = ?`, []any{25, "budget-1"}, "budgets"},
		{`UPDATE audit_log SET action = ? WHERE id = ?`, []any{"continued", "audit-1"}, "audit_log"},
		{`UPDATE skill_usage SET use_count = ? WHERE skill_slug = ?`, []any{4, "review"}, "skill_usage"},
		{`UPDATE archive_snapshots SET path = ? WHERE id = ?`, []any{"archives/two.gnx", "archive-1"}, "archive_snapshots"},
		{`UPDATE task_graph_runs SET status = ? WHERE id = ?`, []any{"failed", "run-record-1"}, "task_graph_runs"},
	}
	for _, update := range updates {
		mustAffectOne(mustExec(update.query, update.args...), "update "+update.name)
	}

	deletes := []struct {
		query string
		key   string
		name  string
	}{
		{`DELETE FROM task_graph_runs WHERE id = ?`, "run-record-1", "task_graph_runs"},
		{`DELETE FROM archive_snapshots WHERE id = ?`, "archive-1", "archive_snapshots"},
		{`DELETE FROM audit_log WHERE id = ?`, "audit-1", "audit_log"},
		{`DELETE FROM budgets WHERE id = ?`, "budget-1", "budgets"},
		{`DELETE FROM hooks WHERE id = ?`, "hook-1", "hooks"},
		{`DELETE FROM skill_usage WHERE skill_slug = ?`, "review", "skill_usage"},
		{`DELETE FROM messages WHERE id = ?`, "message-1", "messages"},
		{`DELETE FROM conductor_work_items WHERE id = ?`, "item-1", "conductor_work_items"},
		{`DELETE FROM sessions WHERE id = ?`, "session-1", "sessions"},
		{`DELETE FROM conductor_runs WHERE id = ?`, "run-1", "conductor_runs"},
		{`DELETE FROM task_nodes WHERE id = ?`, "node-1", "task_nodes"},
		{`DELETE FROM task_graphs WHERE id = ?`, "graph-1", "task_graphs"},
		{`DELETE FROM workers WHERE id = ?`, "worker-1", "workers"},
	}
	for _, deletion := range deletes {
		mustAffectOne(mustExec(deletion.query, deletion.key), "delete "+deletion.name)
	}

	var migrationCount int
	if err := org.DB().QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&migrationCount); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if migrationCount != 3 {
		t.Fatalf("schema_migrations row count = %d, want 3", migrationCount)
	}
}
