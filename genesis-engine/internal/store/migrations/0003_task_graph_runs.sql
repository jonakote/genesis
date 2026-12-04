CREATE TABLE task_graph_runs (
    id TEXT PRIMARY KEY,
    graph_id TEXT NOT NULL REFERENCES task_graphs(id),
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed')),
    triggered_by TEXT NOT NULL,
    error_message TEXT,
    results_json TEXT NOT NULL DEFAULT '[]',
    started_at TEXT NOT NULL,
    completed_at TEXT
);
CREATE INDEX idx_task_graph_runs_graph ON task_graph_runs(graph_id, started_at);
