CREATE TABLE pending_registrations (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL,
    email_key TEXT NOT NULL UNIQUE,
    password_phc_hash TEXT,
    verification_token_hash BLOB NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL,
    email_key TEXT NOT NULL UNIQUE,
    email_verified_at TEXT,
    disabled_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE password_credentials (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    phc_hash TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE external_identities (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    linked_at TEXT NOT NULL,
    UNIQUE (issuer, subject)
);

CREATE TABLE org_registry (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    data_dir_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK (status IN ('creating', 'active', 'deleting', 'error')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE org_memberships (
    org_id TEXT NOT NULL REFERENCES org_registry(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    status TEXT NOT NULL CHECK (status IN ('active', 'suspended')),
    created_at TEXT NOT NULL,
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX idx_memberships_user ON org_memberships(user_id, status);

CREATE TRIGGER prevent_last_owner_delete
BEFORE DELETE ON org_memberships
WHEN OLD.role = 'owner' AND OLD.status = 'active'
 AND (SELECT count(*) FROM org_memberships WHERE org_id = OLD.org_id AND role = 'owner' AND status = 'active') <= 1
BEGIN
    SELECT RAISE(ABORT, 'organization must retain an active owner');
END;

CREATE TRIGGER prevent_last_owner_change
BEFORE UPDATE OF role, status, org_id ON org_memberships
WHEN OLD.role = 'owner' AND OLD.status = 'active'
 AND (NEW.role <> 'owner' OR NEW.status <> 'active' OR NEW.org_id <> OLD.org_id)
 AND (SELECT count(*) FROM org_memberships WHERE org_id = OLD.org_id AND role = 'owner' AND status = 'active') <= 1
BEGIN
    SELECT RAISE(ABORT, 'organization must retain an active owner');
END;

CREATE TABLE invitations (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES org_registry(id) ON DELETE CASCADE,
    email_key TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    token_hash BLOB NOT NULL UNIQUE,
    inviter_user_id TEXT NOT NULL REFERENCES users(id),
    expires_at TEXT NOT NULL,
    accepted_by TEXT REFERENCES users(id),
    accepted_at TEXT,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE web_sessions (
    token_hash BLOB PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_hash BLOB NOT NULL,
    created_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    idle_expires_at TEXT NOT NULL,
    absolute_expires_at TEXT NOT NULL,
    revoked_at TEXT
);
CREATE INDEX idx_web_sessions_user ON web_sessions(user_id, revoked_at);

CREATE TABLE account_tokens (
    token_hash BLOB PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('verify_email', 'password_reset')),
    expires_at TEXT NOT NULL,
    consumed_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE oidc_transactions (
    state_hash BLOB PRIMARY KEY,
    nonce_hash BLOB NOT NULL,
    issuer TEXT NOT NULL,
    browser_binding_hash BLOB NOT NULL,
    expires_at TEXT NOT NULL,
    consumed_at TEXT
);
