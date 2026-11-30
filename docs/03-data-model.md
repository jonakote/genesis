# Genesis — Data Model & Adapter Interface v0.1 (Draft)

> Status: **Planning only — no code yet.** Builds on `02-architecture.md`
> §1a (files + embedded SQLite hybrid, one directory tree per org) and
> the adapters-only v1 scope (§5 there). This doc makes both halves of
> the hybrid concrete: the actual SQLite schema, the actual file
> formats, and the `WorkerAdapter` Go interface in full. The event
> payload contract was resolved in `06-ui-ux-web.md` §4; memory drift
> handling is resolved below. The credential-protection direction is
> resolved in §5, item 4: envelope encryption with an external key
> manager; algorithm, rotation, and recovery details remain pre-release
> design gates.

## 1. Per-Org Layout (concrete)

```
genesis-home/orgs/<org_id>/
├── config.yaml
├── credentials/                  # 0600, one file per provider credential, never archived
│   └── <provider_slug>-<cred_id>.yaml
├── memory/
│   ├── org.md                    # org-wide memory
│   ├── project-<slug>.md         # per-project memory
│   └── worker-<worker_id>.md     # per-worker memory
├── skills/
│   └── <slug>/
│       ├── SKILL.md              # YAML frontmatter + markdown body
│       ├── scripts/
│       ├── references/
│       └── templates/
├── specs/
│   └── <task_node_id>/
│       ├── requirements.md
│       ├── design.md
│       └── tasks.md
├── steering/
│   └── <project-slug>.md
├── archives/
│   └── <org_id>-<kind>-<timestamp>.gnx   # kind: manual_export | scheduled_backup | import
└── state.db                      # SQLite — everything in §2
```

Every markdown file in `memory/`, `skills/`, `specs/`, `steering/` is
written through the ported `atomic_write_text` primitive (`02` §1a):
temp file → write → fsync → atomic rename. Every write to `memory/*.md`
also runs the same drift-check Hermes uses — if the file changed on
disk since last read, don't blindly overwrite; snapshot a `.bak` and
refuse the write rather than guess at a merge (§5.2 has the exact
mechanism), surfacing it for manual reconciliation instead.

## 2. SQLite Schema (`state.db`, one file per org)

### 2.1 Tables

```sql
-- Workers: both native (v2+) and adapter-backed (v1) worker instances.
CREATE TABLE workers (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('native', 'adapter')),
    adapter_type  TEXT CHECK (adapter_type IN ('cli', 'acp', 'human')), -- NULL for native (v2+)
    config_json   TEXT NOT NULL DEFAULT '{}',  -- adapter-specific config (command/args, ACP endpoint, ...)
    status        TEXT NOT NULL DEFAULT 'idle',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

-- Task graphs (Flows/Workflows) and their nodes.
CREATE TABLE task_graphs (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    project_slug  TEXT,                 -- matches memory/project-<slug>.md, steering/<slug>.md; NULL = org-level
    status        TEXT NOT NULL DEFAULT 'active',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX idx_task_graphs_project ON task_graphs(project_slug);

CREATE TABLE task_nodes (
    id                TEXT PRIMARY KEY,
    graph_id          TEXT NOT NULL REFERENCES task_graphs(id),
    parent_node_id    TEXT REFERENCES task_nodes(id),      -- NULL = root
    node_type         TEXT NOT NULL CHECK (node_type IN ('spec', 'conductor', 'tool_call', 'human_approval')),
    status            TEXT NOT NULL DEFAULT 'pending',       -- pending|running|blocked|done|failed
    depends_on_json   TEXT NOT NULL DEFAULT '[]',            -- array of task_node ids
    checkpoint_json   TEXT NOT NULL DEFAULT '{}',            -- resumable state for replay-from-step
    worker_id         TEXT REFERENCES workers(id),
    spec_dir          TEXT,                                   -- relative path under specs/, for node_type='spec'
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);
CREATE INDEX idx_task_nodes_graph ON task_nodes(graph_id);
CREATE INDEX idx_task_nodes_status ON task_nodes(status);

-- Conductor runs: one goal decomposed into work items (Kiro Crew Conductor mode).
CREATE TABLE conductor_runs (
    id            TEXT PRIMARY KEY,
    task_node_id  TEXT NOT NULL REFERENCES task_nodes(id),
    goal          TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'running',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE conductor_work_items (
    id                   TEXT PRIMARY KEY,
    conductor_run_id     TEXT NOT NULL REFERENCES conductor_runs(id),
    description          TEXT NOT NULL,
    acceptance_criteria  TEXT NOT NULL DEFAULT '[]',  -- JSON array of criteria strings
    status               TEXT NOT NULL DEFAULT 'pending',
    session_id           TEXT REFERENCES sessions(id),
    retry_count          INTEGER NOT NULL DEFAULT 0,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);

-- Sessions: live threads with a worker. Branchable (parent_session_id), resumable.
CREATE TABLE sessions (
    id                 TEXT PRIMARY KEY,
    worker_id          TEXT NOT NULL REFERENCES workers(id),
    task_node_id       TEXT REFERENCES task_nodes(id),
    parent_session_id  TEXT REFERENCES sessions(id),     -- set on /branch-equivalent
    status             TEXT NOT NULL DEFAULT 'active',     -- active|idle|waiting_approval|ended
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);
CREATE INDEX idx_sessions_worker ON sessions(worker_id);

CREATE TABLE messages (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL REFERENCES sessions(id),
    role            TEXT NOT NULL,            -- user|assistant|tool|system
    content         TEXT NOT NULL,
    tool_calls_json TEXT,
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_messages_session ON messages(session_id, created_at);
CREATE VIRTUAL TABLE messages_fts USING fts5(content, content='messages', content_rowid='rowid');

-- Hooks: event -> task-graph-advance bindings.
CREATE TABLE hooks (
    id                 TEXT PRIMARY KEY,
    trigger_type       TEXT NOT NULL,   -- file_change|task_complete|schedule|webhook
    trigger_config_json TEXT NOT NULL DEFAULT '{}',
    target_node_id     TEXT REFERENCES task_nodes(id),
    enabled            INTEGER NOT NULL DEFAULT 1,
    created_at         TEXT NOT NULL
);

-- Budgets: cost ceilings + spend, scoped org/worker/project.
CREATE TABLE budgets (
    id           TEXT PRIMARY KEY,
    scope        TEXT NOT NULL CHECK (scope IN ('org', 'worker', 'project')),
    scope_ref    TEXT NOT NULL,             -- worker_id / project slug / 'org'
    limit_cents  INTEGER NOT NULL,
    spent_cents  INTEGER NOT NULL DEFAULT 0,
    period       TEXT NOT NULL DEFAULT 'monthly',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

-- Audit log: every tool call, decision, approval — linked to its task thread.
CREATE TABLE audit_log (
    id            TEXT PRIMARY KEY,
    task_node_id  TEXT REFERENCES task_nodes(id),
    worker_id     TEXT REFERENCES workers(id),
    actor         TEXT NOT NULL,     -- worker id, or 'user:<id>' for human actions
    action        TEXT NOT NULL,     -- 'tool_call' | 'approval_granted' | 'approval_denied' | ...
    details_json  TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL
);
CREATE INDEX idx_audit_task_node ON audit_log(task_node_id);
CREATE VIRTUAL TABLE audit_log_fts USING fts5(action, details_json, content='audit_log', content_rowid='rowid');

-- Skill usage telemetry (skill content itself lives in skills/*/SKILL.md, this is just counters).
CREATE TABLE skill_usage (
    skill_slug     TEXT PRIMARY KEY,
    use_count      INTEGER NOT NULL DEFAULT 0,
    last_used_at   TEXT
);

-- Record of what left/came in via the archive service (02 §6, §9.1).
CREATE TABLE archive_snapshots (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('manual_export', 'scheduled_backup', 'import')),
    path        TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE schema_migrations (
    version      INTEGER PRIMARY KEY,
    applied_at   TEXT NOT NULL
);
```

### 2.2 Migration strategy

Numbered `.sql` files embedded in the Go binary via `embed.FS`
(`internal/store/migrations/0001_init.sql`, `0002_...sql`, ...). A
minimal homegrown runner (no `golang-migrate` dependency needed for
this scale) checks `schema_migrations`, applies anything missing, in a
single transaction per migration.

**Per-org timing, not a global startup pass:** because each org has
its own `state.db`, migrations run **lazily on first access to that
org's store per process start**, not eagerly over every org directory
at boot. This matters once hosted mode has many orgs that aren't all
active in a given process lifetime — eagerly migrating all of them on
every restart wastes work and extends startup time for no benefit.

### 2.3 SQLite connection settings

Mirrors Hermes's own `state.db` posture (`02` §1a): WAL mode, a single
writer (one `*sql.DB` with `SetMaxOpenConns` tuned low, or an explicit
write-mutex), a separate read-connection pool for queries that don't
need the writer lock, and corruption detection on open — if `PRAGMA
integrity_check` fails, quarantine the file (rename aside with a
timestamp) and start a fresh one rather than crash the org's whole
worker on a single bad byte.

## 3. File Formats (the other half)

### 3.1 Memory files (`memory/*.md`)

Plain markdown. Entries separated by a `\n§\n` delimiter line, exactly
Hermes's convention — one blank-line-separated block per fact, no
nested structure. A per-file char budget (configurable in
`config.yaml`, default matching Hermes's own ~2,200/1,375-char targets
scaled per scope) is enforced on write; once full, a write is rejected
with the current entries shown, same UX as Hermes's own memory tool —
forces consolidation instead of silent unbounded growth.

### 3.2 Skills (`skills/<slug>/SKILL.md`)

Identical convention to Hermes skills, deliberately — YAML frontmatter
(`name`, `description` ≤60 chars, optional `category`) + markdown body,
optional `scripts/`, `references/`, `templates/`, `assets/` subdirs.
Side benefit worth naming explicitly: a Hermes skill can be dropped
into a Genesis org's `skills/` directory with little to no
translation, which matters for anyone migrating from a Hermes-based
workflow even though Genesis doesn't depend on Hermes as software.

### 3.3 Specs (`specs/<task_node_id>/{requirements,design,tasks}.md`)

Kiro-style structured documents, stored as plain markdown (not a
database blob) so they're directly readable/editable outside the UI.
One directory per `spec`-type task node; `task_nodes.spec_dir` in the
SQLite schema points at it.

### 3.4 Steering docs (`steering/<project-slug>.md`)

Persistent project-level context, injected into every worker touching
that project — same shape as memory files, different injection point
(always included, not retrieved by relevance).

### 3.5 `config.yaml`

```yaml
org:
  name: "Acme"
  default_model_alias: fav

model_aliases:
  fav:
    provider: anthropic
    model: claude-sonnet-4.6
  local-qwen:
    provider: custom
    model: qwen3.5:397b
    base_url: "https://ollama.local/v1"

policy:
  approval_mode: smart   # smart | manual | off — per 01 §4.3
  default_budget_cents: 500000

memory:
  char_budget_per_file: 2200
```

### 3.6 Credentials (`credentials/<provider_slug>-<cred_id>.yaml`)

One file per credential, `0600`, forced via the same `mode` parameter
Hermes's `atomic_write_text` exposes for exactly this case. Never
walked by the archive exporter (`02` §3.3, §9.1). **This is filesystem
permission hardening, not encryption at rest**: anyone with access to
the Genesis process account or a readable backup can access the secret.
Hosted deployment must protect the process account and backup target;
whether Genesis also needs envelope encryption/KMS-backed credential
storage is an explicit security design question before production use.

## 4. The `WorkerAdapter` Interface (Go, v1 scope — adapters only)

```go
package worker

type Kind string
const (
    KindAdapter Kind = "adapter" // v1: the only kind that exists
    KindNative  Kind = "native"  // v2+: reserved, not implemented yet
)

type AdapterType string
const (
    AdapterCLI   AdapterType = "cli"
    AdapterACP   AdapterType = "acp"
    AdapterHuman AdapterType = "human"
)

type Status string
const (
    StatusStarting        Status = "starting"
    StatusIdle            Status = "idle"
    StatusRunning         Status = "running"
    StatusWaitingApproval Status = "waiting_approval"
    StatusError           Status = "error"
    StatusStopped         Status = "stopped"
)

// Event is what Stream() yields — the only way callers observe a worker.
type Event struct {
    Kind      string // "token" | "tool_call" | "tool_result" | "status_change" | "done" | "error"
    Payload   any
    Timestamp time.Time
}

type Message struct {
    Role    string // "user" | "system"
    Content string
}

// WorkerAdapter is implemented once per AdapterType (CLI, ACP, Human).
// The task-graph/conductor code only ever talks to this interface —
// it never knows or cares which concrete adapter is behind it.
type WorkerAdapter interface {
    Start(ctx context.Context, cfg json.RawMessage) error
    Send(ctx context.Context, msg Message) error
    Stream(ctx context.Context) (<-chan Event, error)
    Status(ctx context.Context) (Status, error)
    Stop(ctx context.Context) error
}
```

### 4.1 CLI adapter config shape

```json
{ "command": "claude", "args": ["--print"], "working_dir": "/path/to/project" }
```
Spawns the subprocess, writes `Send` content to stdin, parses stdout
into `Event`s (best-effort structured parsing where the CLI supports
it, raw-token streaming otherwise).

### 4.2 ACP adapter config shape

```json
{ "command": "kiro-crew", "args": ["--acp"] }
```
Speaks ACP over the subprocess's stdio (`coder/acp-go-sdk`, per `02`
§9.2) instead of CLI's looser text-in/text-out contract — gets
structured tool-call/approval events for free instead of having to
parse them out of raw output.

### 4.3 Human adapter

No subprocess. `Start`/`Stop` are no-ops; `Send` posts a message to the
task thread for the human to see; `Stream` yields events as the human
acts through the web/mobile/desktop client (which calls the same task-
graph API every other worker type's events flow through).

### 4.4 Explicitly out of scope for this interface (v1)

- **MCP tool access is not this interface's job.** `WorkerAdapter` is
  about driving an *agent*; MCP is about an agent reaching *tools*.
  For v1 (adapters-only, `02` §5), each adapted CLI/ACP agent already
  has its own MCP configuration (Claude Code's, Kiro Crew's, etc.) —
  Genesis doesn't need to inject tool access into something it isn't
  running the reasoning loop for. This becomes relevant again once the
  native runtime (v2) needs MCP client support of its own.
- **No `KindNative` implementation** — the enum value exists so the
  schema doesn't need a breaking migration when v2 adds it, but nothing
  constructs one in v1.

## 5. Open Questions From This Pass

1. **Message/event schema versioning** — **resolved in
   `06-ui-ux-web.md` §4**: concrete per-`Kind` payload types
   (`TokenPayload`, `ToolCallPayload`, `ToolResultPayload`,
   `StatusChangePayload`, `DonePayload`, `ErrorPayload`) defined there,
   once the web client made it concretely necessary rather than
   theoretical. `Event.Payload` stays `any` at the Go type level (one
   struct per adapter type would be more rigid than useful across
   CLI/ACP/Human's genuinely different shapes) but every payload that
   crosses the wire now has a documented, stable shape per `Kind`.
2. **Conflict resolution on memory-file drift** (§1) — **resolved**:
   Hermes doesn't merge at all, and Genesis shouldn't either. The
   actual mechanism is simpler: on write, check whether the file still
   round-trips as a clean `§`-delimited list of entries each within
   the char budget. If it doesn't (a manual edit, a shell append, a
   patch-tool edit landed free-form text) — **refuse the write**,
   snapshot a timestamped `.bak`, and return an error pointing at the
   `.bak` for the caller to manually reconcile (read it, re-add each
   entry as an explicit operation, then retry). No automatic merge
   logic, which is itself a feature — a merge heuristic is one more
   thing that could silently lose data; refuse-and-surface can't.
3. **FTS5 availability** — **resolved**: confirmed via `modernc.org/sqlite`'s
   own docs that FTS5 is compiled in by default (`SQLITE_ENABLE_FTS5`),
   no extension loading required. Standard full-text search — exactly
   what `messages_fts`/`audit_log_fts` need — works out of the box;
   custom tokenizers (relevant only for non-whitespace-delimited
   languages) would need extra ABI work later but aren't a v1 concern.
4. **Credential protection at rest — resolved: envelope encryption with
   external key management.** `0600` is only a host-user boundary; it
   does not protect readable backups or the Genesis process account.
   Encrypt each stored credential with an authenticated data-encryption
   key; wrap that key with an external master key (cloud KMS for hosted,
   operator-supplied external key manager/secret store for self-hosted).
   Keep key material outside the org data directory; do not fall back to
   plaintext files. Before credential persistence ships, specify and
   test the exact algorithm/library, key rotation, backup/restore, key
   loss/recovery, and authorization/audit behavior. Alternative
   reference-only external secret storage remains possible for
   deployments that require Genesis never to retain credential values.
   This follows OWASP's guidance not to store encryption keys beside the
   secrets they protect ([Secrets Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html)).
