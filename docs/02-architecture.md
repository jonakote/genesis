# Genesis — Architecture v0.1 (Draft)

> Status: **Planning only — no code yet.** Builds on `01-vision-and-
> high-level-plan.md`'s Decisions Log (Go engine, independent native
> runtime not depending on Hermes, React web / Flutter mobile+desktop,
> multi-org schema from day one, self-host + hosted). Storage is
> resolved as a Hermes-mirrored hybrid (files + embedded SQLite, §1a).
> Hosted v1 is single-node on local POSIX storage (§9.5); validate the
> chosen backend before launch. v1 is **adapters-only**
> (§5): no native agent runtime, no ACP server, until v2.

## 1. Service Decomposition (Go, modular monolith first)

Ship as **one Go binary with internal module boundaries**, not
microservices, for v1 — easiest to self-host (matches Hermes/Paperclip's
own single-process-ish deployment story) and easiest for the hosted
multi-tenant case to start as "one process per shard" before any
service splitting is justified. Internal packages are built as if they
*could* become separate services later (clean interfaces, no shared
mutable state across package boundaries), so splitting is a deployment
change, not a rewrite, if/when scale demands it.

```
genesis/
├── cmd/
│   └── genesisd/            # the one binary: engine + API + scheduler
├── internal/
│   ├── org/                 # orgs, users, RBAC, multi-tenant scoping
│   ├── worker/               # worker registry (native + adapter-backed)
│   ├── providers/            # model provider registry — §3
│   ├── adapters/             # CLI/ACP agent adapters — §4
│   ├── runtime/              # the native agent runtime — §5
│   ├── taskgraph/            # flows, task nodes, checkpoints, branching
│   ├── spec/                 # Kiro-style requirements/design/tasks artifacts
│   ├── conductor/             # goal decomposition, acceptance-criteria checks
│   ├── knowledge/            # memory, skills, steering context, RAG
│   ├── policy/               # approval gates, budgets, audit log
│   ├── scheduler/            # cron-equivalent + hooks (event triggers)
│   ├── archive/              # .gnx export/import — §6
│   ├── api/                  # REST/GraphQL handlers + realtime (WS/SSE)
│   └── store/                # the hybrid storage layer — §1a
├── web/                      # React app (separate module/build, v1)
└── app/                      # Flutter app — mobile + desktop targets (v2/v3)
```

### 1a. Storage: Hermes-mirrored hybrid, not Postgres

**Decided** (reversing an earlier "Postgres everywhere" lean), after
reading Hermes's own source rather than assuming: Hermes itself is not
pure-files. It draws a specific, consistent line, and Genesis copies
that line rather than copying the word "files" too literally:

- **Curated, human-facing, low-volume data → plain files.** Memory,
  skills, config, specs, steering docs — directly inspectable,
  git-diffable, hand-editable. Mirrors Hermes's `MEMORY.md`/`USER.md`
  (markdown, `§`-delimited entries, char-budget enforced on write),
  skills (one directory per skill: `SKILL.md` + `scripts/`/
  `references/`/`templates/`), and `config.yaml`.
- **High-volume, relational, queryable data → embedded SQLite** (pure
  Go, `modernc.org/sqlite` — no CGO, so the single-binary story holds).
  Task graphs, task nodes, conductor runs, sessions/messages, the audit
  log, and full-text search over any of it. This is exactly Hermes's
  own `state.db` role — WAL mode, one writer, a read pool, corruption
  quarantine instead of a crash, FTS5-equivalent search.
- **One shared write primitive**, ported from Hermes's
  `atomic_write_text`: temp file → write → fsync → atomic rename, with
  forced `0600` permissions for anything secret and mode-preservation
  otherwise. Every destructive file rewrite in Genesis goes through
  this, no exceptions — it's the actual backbone of "file-based," not a
  library choice.
- **Defensive-read patterns ported too:** a sidecar `.lock` file per
  data file (not locking the data file itself, so it stays atomically
  replaceable), drift detection that refuses to silently clobber an
  externally-edited file and snapshots a timestamped `.bak` first,
  tolerant parsing with *logged* auto-repair for shape mismatches
  rather than a hard crash, strict UTF-8 decoding (never a lossy
  fallback that then gets persisted over the real bytes).
- **Multi-org (decision #3) maps to directories, not a schema column.**
  One org = one directory tree, exactly how Hermes profiles already
  work (`~/.hermes/profiles/<name>/`):
  ```
  genesis-home/
  └── orgs/
      └── <org_id>/
          ├── memory/            # MEMORY.md-equivalent entries, per project
          ├── skills/            # one dir per skill, SKILL.md + subdirs
          ├── specs/             # requirements/design/tasks docs
          ├── steering/          # persistent project context docs
          ├── config.yaml        # org settings, provider aliases, policy
          ├── state.db           # SQLite: task graphs, sessions, audit log, search
          └── archives/          # exported/imported .gnx snapshots
  ```
- **Hosted mode is the same logical layout, many times over** — one
  `orgs/<org_id>/` tree per tenant. The v1 deployment is single-node:
  one active `genesisd` instance owns the org-data root on a local POSIX
  filesystem; validate locking, atomic rename, and fsync behavior on the
  selected hosted platform before release.
  SQLite WAL databases are never opened from multiple hosts and never
  placed on NFS/SMB/shared network filesystems. V1 scales vertically;
  active-active/horizontal storage sharing is not supported. Any later
  multi-node design must use a proven single-owner routing protocol with
  same-host storage, or replace the file/SQLite store with a supported
  client-server database. Hosted tenant isolation still depends on
  authorization and org-scoped store access, not file mode alone.

## 2. Core Data Model (sketch — full schema is its own doc later)

Every record below is scoped under one org's directory tree (§1a), and
each row notes which half of the hybrid actually holds it.

| Entity | Storage | Purpose |
|---|---|---|
| `orgs`, `users`, `memberships` | files (`config.yaml` + an org index) | Multi-tenant identity + RBAC roles. |
| `workers` | SQLite | Any registered v1 agent: `kind='adapter'`, `adapter_type` (`cli`/`acp`/`human`), config, org-scoped permissions. Native workers and any MCP-specific worker type are deferred/not in v1. |
| `provider_credentials` | encrypted envelope files (`0600`), never archived | Per-org (or per-user, scoped) model-provider credentials; AES-256-GCM data encryption with an external KMS/key provider — see `03` §3.6. Never exported in archives (decision in `01`, §7). |
| `model_aliases` | `config.yaml` | User-defined short names → provider + model + optional custom `base_url`. |
| `task_graphs` / `task_nodes` | SQLite | The Flow/Workflow structure: dependencies, node type (spec / conductor / tool-call / human-approval), checkpoint state. |
| `specs` | files (`specs/`) | Kiro-style `requirements` / `design` / `tasks` documents attached to a spec-type node — markdown, human-editable, like the rest of the files half. |
| `conductor_runs` | SQLite | Goal decomposition instances: parent goal, child work items, acceptance criteria, retry/follow-up decisions, monitoring-loop state. |
| `sessions` / messages | SQLite (+ JSONL transcript dumps, Hermes-style) | Live interactive threads with a worker — branchable/resumable, linkable to a task node. |
| `knowledge_records` | files (`memory/`) | Memory entries, scoped org/project/worker, with provenance (which worker/session produced it). |
| `skills` | files (`skills/<name>/SKILL.md` + subdirs) | Versioned, shared-or-scoped reusable procedures; usage telemetry in SQLite. |
| `steering_docs` | files (`steering/`) | Persistent project-level context/conventions injected into workers touching that project. |
| `hooks` | SQLite | Event → task-graph-advance bindings (file change, task complete, schedule, webhook). |
| `schedules` | files (`jobs.json`, Hermes cron-style) | Cron-equivalent recurring triggers, tolerant-parsed with logged auto-repair. |
| `budgets` | SQLite | Per-org/per-worker/per-project cost ceilings + spend tracking. |
| `audit_log` | SQLite (FTS-indexed) | Every tool call, decision, and approval, linked to its task thread. |
| `archive_snapshots` | files (`archives/`) | Record of exports/imports — what left, what came in, when. |

## 3. Model Provider Registry

This is the part the user explicitly called out as a hard requirement:
**custom endpoints, every provider class Hermes supports, plus CLI/ACP
integrations** — not "a few providers and custom as an escape hatch."

### 3.1 Provider profile shape

```go
type ProviderProfile struct {
    Slug       string // "openrouter", "anthropic", "custom", ...
    AuthType   AuthType // APIKey | OAuthDeviceCode | CloudSDK | Custom
    BaseURL    string   // empty = provider default; set = override/custom
    KeyEnvVars []string // e.g. ["OPENROUTER_API_KEY"]
}
```

### 3.2 Target provider catalog (Hermes-parity baseline)

- **Custom / OpenAI-compatible endpoint:** arbitrary `base_url` +
  `api_key` — first-class, not a fallback case. Covers local models
  (Ollama, vLLM, LM Studio), self-hosted inference, and any
  OpenAI-schema-compatible service.
- **API-key providers:** OpenRouter, Anthropic, Google (Gemini), xAI,
  DeepSeek, Zhipu/GLM, MiniMax (+ `-cn`), Kimi (+ `-cn`), Alibaba/
  DashScope (+ coding-plan variant), Xiaomi, HuggingFace, Fireworks,
  Novita, NVIDIA, DeepInfra, GMI, Arcee, StepFun, Upstage, KiloCode,
  AI Gateway, OpenCode Zen/Go, Ollama Cloud.
- **OAuth-device-code providers:** Nous, OpenAI-Codex, Qwen, MiniMax
  (OAuth variants) — these double as **CLI integrations**: authing as
  "openai-codex" is effectively authing as the Codex CLI's own account.
- **Cloud-SDK providers:** AWS Bedrock, Google Vertex, Azure AI Foundry
  — auth via the cloud provider's native credential chain, not a flat
  API key.
- **Credential pooling + fallback:** multiple credentials per provider,
  rotated automatically; a configurable fallback chain when a primary
  provider errors or rate-limits.
- **User-defined aliases:** short names (`fav`, `local-qwen`) resolving
  to a specific provider + model + optional own `base_url`/credential,
  checked before the built-in catalog — exactly Hermes's
  `model_aliases` behavior, reimplemented natively.

### 3.3 Scope and secrecy

Credentials are scoped — org-wide, or restricted to specific
workers/roles (mirrors Paperclip's "shared agents, personal accounts"
and the policy engine's secret-scoping principle from `01` §4.3).
**Never included in a `.gnx` archive export** — archives carry
credential *references* only, re-resolved against the importing
instance's own vault.

## 4. Adapter & Integration Layer

Three adapter families, all implementing one `WorkerAdapter` interface
(`Start`, `Send`, `Stream`, `Stop`, `Status`) so the task-graph/
conductor code never needs to know which kind of worker it's talking to.

### 4.1 CLI adapters
Subprocess-based: spawn the CLI (`claude`, `codex`, a Hermes instance if
the user chooses to plug one in, any future CLI), speak to it over
stdin/stdout or its own local API if it has one, parse structured
output where available. This is the most "write an adapter per tool"
category, but also the simplest contract (start process, send text,
read stream, know when it's idle/done).

### 4.2 ACP adapters (bidirectional in design; client-only for v1)
The **Agent Client Protocol** is explicitly a first-class citizen, not
bolted on:
- **Genesis as ACP client (v1):** drive an external ACP-compliant agent
  (e.g. a Kiro Crew bot) as a worker — reuse an existing protocol
  instead of reverse-engineering each tool's private wire format.
- **Genesis as ACP server (v2+, blocked on §5):** expose the native
  runtime over ACP too, so any ACP-aware IDE/client (not just Genesis's
  own web/mobile/desktop apps) can drive a Genesis-managed agent
  directly — mirrors Kiro's own "IDE + CLI + web, one underlying agent"
  model. Not buildable in v1 since there's no native runtime yet to
  expose (§5).

### 4.3 MCP (tools, not agents)
MCP servers are how *workers* (native or adapter-backed) reach tools —
file systems, APIs, databases — independent of which agent runtime is
running. Native runtime workers get MCP client support directly;
adapter-backed workers get whatever MCP support their own CLI/ACP
implementation already has.

### 4.4 Human adapter
A human is a worker too (Paperclip's "mixed human + agent org chart").
The "adapter" here is just the web/mobile/desktop client posting
task-thread messages and marking tasks complete — no subprocess, no
protocol, just the same task-graph API every other worker type uses.

## 5. Native Agent Runtime — deferred to v2

**Decided: Option A, adapters-only for v1** (§9, now resolved). Genesis
v1 ships with zero native agent — every worker in v1 is an adapter
(§4): Claude Code, Codex, a Kiro Crew bot, a human. v1's job is to
prove the org chart, task graph, model-provider registry, archive
format, and all three UI surfaces actually work end to end, using
agents that already exist, before spending the largest single chunk of
engineering effort in the whole project on building Genesis's own agent
loop.

What this still is, for when v2 picks it up — the first-party worker
type, independent of Hermes, built to the same `WorkerAdapter`
interface as everything else so it gets no special treatment in the
task graph (per decision #4):

- Tool-calling loop against any model resolved through §3's provider
  registry.
- Its own persistent memory + skills (knowledge service, §2), scoped
  per org/project/worker.
- Session semantics: branch, resume, handoff — same vocabulary as
  Hermes sessions, reimplemented natively against Genesis's own store.

Consequence for §4.2: Genesis **cannot be an ACP server** in v1 either
(bullet 2 there) — exposing the native runtime over ACP has nothing to
expose until there's a native runtime. v1's ACP work is client-only:
driving external ACP agents as workers.

`03-data-model.md` and a dedicated `0X-native-runtime.md` pick this up
when v2 scope starts, not before.

## 6. Archive Service (`.gnx`)

Implements the format sketched in `01` §7 as its own package: export
walks one org's directory tree (§1a) — the files half directly (copy
memory/skills/specs/steering into the container as-is) and the SQLite
half via a query dump (minus `provider_credentials`' actual secret
values, which live in files and are excluded outright); import
reverses it, re-linking credential references against the importing
instance's own `provider_credentials` files and flagging anything
unresolved for the user to supply.

## 7. API Surface (sketch)

- **REST/GraphQL** for CRUD-shaped operations: orgs, workers, task
  graphs, specs, knowledge, archives.
- **Realtime channel (WS/SSE)** for everything streaming: live session
  tokens, task-graph state changes, conductor progress, approval
  requests arriving. All three clients (React, Flutter mobile, Flutter
  desktop) consume the same realtime channel — this is what makes "see
  a task progress live from your phone" possible without per-client
  polling hacks.
- **ACP server endpoint** (§4.2) as a parallel surface for external
  ACP clients, distinct from the REST/GraphQL+realtime surface the
  Genesis-owned clients use.

## 8. Deployment Topologies

- **Self-host:** single `genesisd` binary, zero external services —
  the hybrid store (§1a) is files + an embedded SQLite file, so there's
  no second container to run. One org directory under `genesis-home/`,
  no billing/tenant-isolation UI surfaced (even though the layout
  already supports more than one).
- **Hosted v1:** same binary and per-org layout, but one active
  `genesisd` deployment on one host with the org-data root on that host's
  local POSIX filesystem. V1 is vertically scaled and single-node;
  active-active and shared network filesystems are unsupported. Use the
  same `.gnx` scheduled backup mechanism (§9.1) and off-host object
  storage for disaster recovery. A failover process may start only after
  the prior owner is stopped and the storage is safely reattached; never
  mount a WAL database for concurrent access from another host. HA and
  horizontal scale require a separate design/release gate.

## 9. Open Questions From This Pass

1. **Hosted-mode backup/snapshot strategy — resolved: reuse the `.gnx`
   archive exporter as the backup mechanism, don't build a second
   system.** A scheduled hook (§1's `internal/scheduler` — this is
   literally a user of machinery we're already building, not bespoke
   ops tooling) runs a per-org `.gnx` export on a cadence, written to
   S3-compatible object storage (MinIO for self-host if off-box backup
   is wanted, a real bucket for hosted). Tiered retention — daily for
   7 days, weekly for 4 weeks, monthly for 6 months. Restore is just
   importing an older snapshot, which is already org-scoped by
   construction (import only ever touches the org directory it's
   importing into), so "restore org X without touching its neighbors"
   isn't new work. The SQLite half of each snapshot is taken via
   SQLite's backup API / `VACUUM INTO`, not a raw file copy, so it's
   point-in-time-consistent even with concurrent writers under WAL.
   **Real gap this surfaces:** `provider_credentials` is excluded from
   every `.gnx` export on purpose (§3.3), so this backup strategy does
   **not** protect secrets — a restored org comes back with zero
   working model connections until credentials are re-entered.
   Decided: accept that for v1 (credentials are cheap to re-enter;
   backups are about knowledge/work history, not secrets) rather than
   build a second, separately-encrypted secrets-backup path. That's a
   deliberate v1 non-goal, not a silently dropped requirement.
2. Exact ACP library/SDK to build on for the Go server+client
   implementation (§4.2) — **resolved**: Go ACP tooling is more mature
   than assumed; `coder/acp-go-sdk` has a working Claude Code bridge
   example, and `ironpark/acp-go` covers v1 stable plus the v2 draft
   with HTTP/WebSocket remote transports. Building on `coder/acp-go-sdk`
   as the base.
3. How much of the native runtime (§5) ships in v1 — **resolved: Option
   A, adapters-only.** v1 has zero native agent; every worker is an
   adapter (Claude Code, Codex, Kiro Crew, human). The native runtime
   and ACP-server exposure are both deferred to v2.
4. Realtime transport choice — **resolved**: SSE for server→client
   streaming (session tokens, task-graph updates, conductor progress),
   plain HTTP POST for client→server actions (approve, send, cancel).
   Scales behind ordinary load balancers without WebSocket's
   sticky-session complexity, which matters given the hosted
   multi-tenant commitment (decision #1). WebSocket stays an option
   later only if something needs true bidirectional push.
5. **Hosted SQLite topology — v1 policy resolved; target validation gate.**
   V1 is a single active `genesisd` instance on one host, with SQLite WAL
   and org files on that host's local POSIX filesystem. No concurrent
   cross-host access or shared NFS/SMB filesystem is supported. Validate
   lock, atomic-rename, fsync, backup/restore, and failover-stop-before-
   start behavior on the chosen hosted platform before launch. The official
   [SQLite WAL documentation](https://sqlite.org/wal.html) says WAL requires
   all database processes on the same host and does not work over network
   filesystems; [SQLite's network-filesystem guidance](https://sqlite.org/useovernet.html)
   warns that locking/sync behavior varies. Horizontal/active-active scale
   requires a separate design or a client-server database.

## 10. Current Planning Set and Deferred Work

The v1 planning set is indexed in the repository `README.md`, including
`09-context-efficiency-and-learning.md`. The architecture and data model
remain planning baselines, not proof of production readiness. The
credential envelope is specified in `03-data-model.md` §3.6 and its
at-rest decision/gates are summarized in §5. Credential persistence
remains gated on implementation tests for wrapping-key access, rotation,
backup/restore, and recovery. Validate the local-filesystem
contract on the chosen hosted platform before launch; multi-node/active-
active operation is outside v1 and requires a separate storage design.
The adapter feasibility spike and M0 acceptance checks are listed in
`08-roadmap.md`.

Revisit `04-native-runtime.md` only when v2 scope begins (§5); native
runtime design is intentionally not a v1 prerequisite. This remains
planning-only until implementation is approved.
