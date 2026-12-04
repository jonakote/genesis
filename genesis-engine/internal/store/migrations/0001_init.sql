CREATE TABLE workers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('native', 'adapter')),
    adapter_type TEXT CHECK (adapter_type IN ('cli', 'acp', 'human')),
    config_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'idle',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE task_graphs (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    project_slug TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_task_graphs_project ON task_graphs(project_slug);

CREATE TABLE task_nodes (
    id TEXT PRIMARY KEY,
    graph_id TEXT NOT NULL REFERENCES task_graphs(id),
    parent_node_id TEXT REFERENCES task_nodes(id),
    node_type TEXT NOT NULL CHECK (node_type IN ('spec', 'conductor', 'tool_call', 'human_approval')),
    status TEXT NOT NULL DEFAULT 'pending',
    depends_on_json TEXT NOT NULL DEFAULT '[]',
    checkpoint_json TEXT NOT NULL DEFAULT '{}',
    worker_id TEXT REFERENCES workers(id),
    spec_dir TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_task_nodes_graph ON task_nodes(graph_id);
CREATE INDEX idx_task_nodes_status ON task_nodes(status);

CREATE TABLE conductor_runs (
    id TEXT PRIMARY KEY,
    task_node_id TEXT NOT NULL REFERENCES task_nodes(id),
    goal TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'running',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    worker_id TEXT NOT NULL REFERENCES workers(id),
    task_node_id TEXT REFERENCES task_nodes(id),
    parent_session_id TEXT REFERENCES sessions(id),
    status TEXT NOT NULL DEFAULT 'active',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_sessions_worker ON sessions(worker_id);

CREATE TABLE conductor_work_items (
    id TEXT PRIMARY KEY,
    conductor_run_id TEXT NOT NULL REFERENCES conductor_runs(id),
    description TEXT NOT NULL,
    acceptance_criteria TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'pending',
    session_id TEXT REFERENCES sessions(id),
    retry_count INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE messages (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id),
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    tool_calls_json TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_messages_session ON messages(session_id, created_at);
CREATE VIRTUAL TABLE messages_fts USING fts5(content, content='messages', content_rowid='rowid');
CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts(rowid, content) VALUES (new.rowid, new.content);
END;
CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
    INSERT INTO messages_fts(messages_fts, rowid, content) VALUES ('delete', old.rowid, old.content);
END;
CREATE TRIGGER messages_fts_update AFTER UPDATE OF content ON messages BEGIN
    INSERT INTO messages_fts(messages_fts, rowid, content) VALUES ('delete', old.rowid, old.content);
    INSERT INTO messages_fts(rowid, content) VALUES (new.rowid, new.content);
END;
CREATE TABLE hooks (
    id TEXT PRIMARY KEY,
    trigger_type TEXT NOT NULL,
    trigger_config_json TEXT NOT NULL DEFAULT '{}',
    target_node_id TEXT REFERENCES task_nodes(id),
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

CREATE TABLE budgets (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL CHECK (scope IN ('org', 'worker', 'project')),
    scope_ref TEXT NOT NULL,
    limit_cents INTEGER NOT NULL,
    spent_cents INTEGER NOT NULL DEFAULT 0,
    period TEXT NOT NULL DEFAULT 'monthly',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE audit_log (
    id TEXT PRIMARY KEY,
    task_node_id TEXT REFERENCES task_nodes(id),
    worker_id TEXT REFERENCES workers(id),
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    details_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_audit_task_node ON audit_log(task_node_id);
CREATE VIRTUAL TABLE audit_log_fts USING fts5(action, details_json, content='audit_log', content_rowid='rowid');
CREATE TRIGGER audit_log_fts_insert AFTER INSERT ON audit_log BEGIN
    INSERT INTO audit_log_fts(rowid, action, details_json) VALUES (new.rowid, new.action, new.details_json);
END;
CREATE TRIGGER audit_log_fts_delete AFTER DELETE ON audit_log BEGIN
    INSERT INTO audit_log_fts(audit_log_fts, rowid, action, details_json)
    VALUES ('delete', old.rowid, old.action, old.details_json);
END;
CREATE TRIGGER audit_log_fts_update AFTER UPDATE OF action, details_json ON audit_log BEGIN
    INSERT INTO audit_log_fts(audit_log_fts, rowid, action, details_json)
    VALUES ('delete', old.rowid, old.action, old.details_json);
    INSERT INTO audit_log_fts(rowid, action, details_json)
    VALUES (new.rowid, new.action, new.details_json);
END;

CREATE TABLE skill_usage (
    skill_slug TEXT PRIMARY KEY,
    use_count INTEGER NOT NULL DEFAULT 0,
    last_used_at TEXT
);

CREATE TABLE archive_snapshots (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('manual_export', 'scheduled_backup', 'import')),
    path TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);
