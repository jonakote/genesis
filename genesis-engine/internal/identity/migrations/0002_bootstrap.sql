CREATE TABLE deployment_bootstrap (
    singleton_id INTEGER PRIMARY KEY CHECK (singleton_id = 1),
    owner_user_id TEXT NOT NULL REFERENCES users(id),
    org_id TEXT NOT NULL REFERENCES org_registry(id),
    completed_at TEXT
);
