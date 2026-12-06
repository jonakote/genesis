# Genesis — Architecture v0.1 (Draft)

> Status: M0 per-org storage is implemented and verified on the current Linux
> host. The account/org model is resolved in `01` decision #3 and `04`:
> deployment-wide accounts with cross-org memberships, invitations, and
> user-created orgs; the user explicitly chose account-linked OIDC identities.
> v1 auth is built-in password login plus deployment-allowlisted OIDC. The
> monorepo now has independent Go modules for `genesis-engine`, `genesis-ui`,
> and `genesis-vault`; the UI proxies only allowlisted API/OIDC callback paths
> to the engine. Vault is compile-only scaffolding with no secret service or
> API. Hosted POSIX, security, backup, and adapter checks remain milestone-
> scoped gates, not blockers to independent component builds.

## 1. Service Decomposition (Go, modular monolith first)

Keep one Go binary for the engine in v1; it is a modular monolith with
internal package boundaries, not a distributed set of engine microservices.
`genesis-ui` is a separately buildable client/proxy module. `genesis-vault` is
also a separate build module, but currently only a fail-closed compile scaffold;
its service implementation and engine contract await security review. This keeps
the engine easy to self-host while allowing the UI and future secret service to
be built and deployed independently when their contracts and security controls
are ready. Engine packages should use clean interfaces with no shared mutable
state so later process separation is a deployment change, not a rewrite.

Target monorepo ownership layout:

```
genesis/                         # one Git repository; no nested repos
├── genesis-ui/                  # clients; current web prototype and API proxy
├── genesis-engine/              # Go API, identity, workflow engine
├── genesis-vault/               # future secret service; build scaffold only today
├── contracts/                   # versioned UI↔engine and future engine↔vault APIs
└── docs/                        # product and architecture specifications
```

Target Go package layout inside `genesis-engine/`:

```
genesis-engine/
├── cmd/genesisd/                 # engine API + scheduler binary
└── internal/
    ├── api/                       # versioned HTTP API surface and routing
    ├── identity/                  # deployment users, auth, org registry/membership
    ├── org/                      # org-scoped access and lifecycle (via identity)
    ├── worker/                   # adapter worker registry
    ├── providers/                # engine-side provider registry — §3
    ├── adapters/                 # worker adapters — §4
    ├── taskgraph/                # flows, nodes, checkpoints, branching
    ├── spec/                     # requirements/design/tasks artifacts
    ├── conductor/                # goal decomposition and acceptance checks
    ├── knowledge/                # memory, skills, steering context, RAG
    ├── policy/                   # approval gates, budgets, audit log
    ├── scheduler/                # schedules and hooks
    ├── archive/                  # .gnx export/import — §6
    └── store/                    # hybrid storage layer — §1a
```

**Current component status:** engine source and its Go module live in
`genesis-engine/`; the local HTML/CSS/JS and same-origin API proxy live in the
independently buildable `genesis-ui/` module. `genesis-vault/` has a separate
build-only CLI scaffold that deliberately refuses to serve or store secrets.
The implemented engine packages are currently `identity`, `store`, and
`taskgraph`; the additional package entries above remain target architecture,
not claims of existing functionality. Root `Makefile` verifies the modules
independently, while root Compose builds the UI and engine images separately.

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
- **Defensive-read policy:** for memory files, Genesis uses a sidecar `.lock`
  file (not locking the data file itself, so atomic replacement remains
  possible); POSIX `flock` serialization is implemented on Linux, macOS,
  and BSD targets. Other build targets currently have only process-local
  memory locking and are not supported for concurrent engine processes.
  Memory writes refuse stale edits and snapshot a timestamped `.bak` first;
  reads require strict UTF-8. Tolerant parsing with logged auto-repair is
  reserved for future structured formats with an explicit schema; M0 does
  not repair unknown file shapes.
- **Identity is deployment-wide; domain data is org-local.** One
  `identity.db` at the `genesis-home/` root stores global users, password/OIDC
  identities, sessions, org registry, invitations, and membership/role rows.
  It is the only source for resolving `org_id` to a store directory and for
  authorizing access. Each org has its own `state.db` and files. Do not store
  global accounts or memberships in each org database, or trust an org ID in
  a request without checking the authenticated user's active membership.
  This matches the user's requirement: one account can join any permitted
  org and create orgs; see `04` for lifecycle and security rules.
- **Multi-org maps to directories, not an org_id column in every record.**
  One org = one directory tree; a deployment may own many such trees:
  ```
  genesis-home/
  ├── identity.db                 # users, identities, sessions, orgs, memberships
  └── orgs/
      └── <org_id>/
          ├── memory/             # MEMORY.md-equivalent entries, per project
          ├── skills/             # one dir per skill, SKILL.md + subdirs
          ├── specs/              # requirements/design/tasks docs
          ├── steering/           # persistent project context docs
          ├── config.yaml         # org settings, provider aliases, policy
          ├── state.db            # org-local workers/tasks/sessions/audit/search
          └── archives/           # portable .gnx exports/imports
  ```
- **Hosted mode is the same logical layout, many times over** — one
  `identity.db` per hosted service deployment and one `orgs/<org_id>/` tree
  per tenant. The v1 deployment is single-node: one active `genesisd` instance
  owns the root on a local POSIX filesystem; validate locking, atomic rename,
  and fsync behavior on the selected hosted platform before release.
  SQLite WAL databases are never opened from multiple hosts and never placed
  on NFS/SMB/shared network filesystems. V1 scales vertically; active-active/
  horizontal storage sharing is unsupported. Any later multi-node design must
  use proven single-owner routing with same-host storage, or replace the
  file/SQLite store with a supported client-server database. Tenant isolation
  depends on authorization and org-scoped store access, not file mode alone.

### 1b. Monorepo ownership and API boundaries

- **`genesis-ui/`** owns presentation clients only. Clients call versioned engine
  APIs; `contracts/engine.openapi.json` currently documents only the
  task-graph-definition subset, not the full account/org API. They never open
  engine or vault databases and never receive provider secret values.
- **`genesis-engine/`** owns identity, organization membership, workflow data,
  policy, adapters, and audit. It authenticates UI requests and authorizes org
  access before opening org state. It stores secret references, not secret
  payloads, and calls the vault only through an authenticated, versioned API.
- **`genesis-vault/`** owns secret lifecycle, ciphertext/key references, key
  provider integration, scoped-use policy, rotation/revocation, and vault audit.
  It does not execute workflows or expose secrets to the UI.
- **`contracts/`** contains shared versioned API specs, not shared mutable code or
  data. UI↔engine is specified first; engine↔vault remains unimplemented until
  service authentication and scoped secret-use semantics are reviewed.

The monorepo shares Git history, not trust. Each component must have its own
build/test boundary, and service-to-service calls still require authentication,
least privilege, and tenant scoping. Do not pass secrets through browser JSON,
workflow messages, logs, archives, or the shared contract. No remote provider or
vault configuration is being added in this migration pass.

## 2. Core Data Model (overview — schema contracts in `03` and `04`)

Deployment-wide identity and org-registry records live in `identity.db` and
are specified in `04`; records in the table below live within one org's
`state.db` or files tree (`03`). An org store is opened only after the
identity service has authorized the caller's membership.

| Entity | Storage | Purpose |
|---|---|---|
| `users`, `password_credentials`, `external_identities`, `sessions`, `org_registry`, `org_memberships`, `invitations` | deployment `identity.db` | Account authentication, organization registry and membership/RBAC; exact lifecycle in `04`. |
| `workers` | SQLite | Any registered v1 agent: `kind='adapter'`, `adapter_type` (`cli`/`acp`/`human`), config, org-scoped permissions. Native workers and any MCP-specific worker type are deferred/not in v1. |
| `provider_secret_refs` (planned) | per-org SQLite contains only opaque vault IDs and non-secret scope metadata; secret payloads remain in separate `genesis-vault` storage | Provider secrets are org-scoped and granted to selected workers/roles; account-private credentials are deferred. Vault envelope encryption/key-provider requirements are in `03` §3.6. Secret values and ciphertext are never exported in archives (`01` §7). |
| `sessions` / messages | per-org SQLite (+ JSONL transcript dumps, Hermes-style) | Agent conversation threads linked to workers/tasks. Browser login sessions are separate records in deployment `identity.db` (`04`). |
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
walks one org's files tree (§1a) and query-dumps its SQLite data. The dump may
contain opaque vault reference IDs and non-secret scope metadata only. Secret
values, ciphertext, wrapping keys, and vault key material are never exported;
import flags references that cannot be resolved for explicit re-linking. No
automatic secret transfer between vaults is permitted.

## 7. API Surface (sketch)

- **REST/GraphQL** for CRUD-shaped operations: orgs, workers, task
  graphs, specs, knowledge, archives.
- **Realtime channel (WS/SSE)** for everything streaming: live session
  tokens, task-graph state changes, conductor progress, approval
  requests arriving. All three clients (Vue + TypeScript, Flutter mobile, Flutter
  desktop) consume the same realtime channel — this is what makes "see
  a task progress live from your phone" possible without per-client
  polling hacks.
- **ACP server endpoint** (§4.2) as a parallel surface for external
  ACP clients, distinct from the REST/GraphQL+realtime surface the
  Genesis-owned clients use.

## 8. Deployment Topologies

- **Self-host:** one `genesisd` engine binary plus the independently built
  `genesis-ui` service when using the browser client; a headless engine needs no
  UI process. No external service is required. The Vault component is not
  deployed because secret use is not implemented. A deployment can contain
  multiple org directories and multiple local user accounts; bootstrap creates
  the initial owner/account/org, after which the user can invite others or
  create additional orgs. OIDC and email delivery are optional in an
  offline/local installation; operator CLI recovery is documented in `04`.
  No hosted billing controls are surfaced.
- **Hosted v1:** same engine binary and per-org layout, with the UI deployed
  separately and one deployment-wide `identity.db`, on one host with local
  POSIX storage. V1 is vertically scaled and single-node; active-active and
  shared network filesystems are unsupported. Scheduled instance recovery
  snapshots use the same scheduler, retention job, and off-host object-storage
  target as `.gnx` exports, but include protected identity state and preserve
  IDs; `.gnx` remains a portable additive import format and is not disaster
  recovery. Identity backup must be encrypted and access-controlled before
  off-host storage. HA and horizontal scale require a separate design/release
  gate.

## 9. Open Questions From This Pass

1. **Hosted-mode backup/recovery — resolved design; M11 gate.** Reuse the
   scheduler, retention job, and off-host storage target, with a proposed
   default retention of daily 7 days, weekly 4 weeks, monthly 6 months
   (tuneable by deployment policy). Distinguish two products: portable
   per-org `.gnx` exports/imports (identity and credentials excluded; imported
   records receive new IDs) and a protected **instance recovery snapshot**
   (identity database plus all org state/files, preserving IDs and
   memberships). The snapshot protocol must capture a consistent deployment
   state under a coordinated backup lock/maintenance boundary; use SQLite's
   online backup API for each database and a journaled recovery manifest for
   the files/database set. Encrypt and access-control the whole identity-
   bearing snapshot before off-host storage; fail closed if backup protection
   is unavailable. Restoring an instance snapshot is an explicit recovery
   operation, never ordinary `.gnx` import. Restore requires the matching
   `identity.db` and org data set; `.gnx` remains useful for portable migration
   or repopulating an org's content but cannot restore account credentials or
   memberships. Credentials remain excluded from both formats and must be
   re-entered/relinked. M11 must prove point-in-time consistency, crash
   recovery, identity protection, retention, and restore without cross-org
   loss.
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

The v1 planning set is indexed in `README.md`, including the full
`04-platform-identity-and-access-control.md` and
`09-context-efficiency-and-learning.md` specs. `04` owns account/auth/RBAC
rules; `03` owns per-org schema/files. The architecture and data model define
the implementation baseline, not production readiness. Credential persistence
remains gated on implementation tests for wrapping-key access, rotation,
backup/restore, and key recovery; hosted POSIX, instance-backup, OIDC/email,
and adapter security gates are assigned to M1, M2, M9, or M11 in `08` and the
owning spec. Multi-node/active-active operation is outside v1. The adapter
feasibility spike and M0 acceptance checks are listed in `08-roadmap.md`.

A native-runtime design is deferred until v2 scope begins (§5); it is not a
v1 prerequisite. Implement against the milestone plan, and do not treat this
architecture as a production-readiness claim.
