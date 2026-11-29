# Genesis — Architecture v0.1 (Draft)

> Status: **Planning only — no code yet.** Builds on `01-vision-and-
> high-level-plan.md`'s Decisions Log (Go engine, independent native
> runtime not depending on Hermes, React web / Flutter mobile+desktop,
> multi-org schema from day one, self-host + hosted). This doc works out
> the concrete shape: packages, data model sketch, the model-provider
> registry, and the adapter/CLI/ACP contract.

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
│   ├── adapters/             # CLI/ACP/MCP adapter implementations — §4
│   ├── runtime/              # the native agent runtime — §5
│   ├── taskgraph/            # flows, task nodes, checkpoints, branching
│   ├── spec/                 # Kiro-style requirements/design/tasks artifacts
│   ├── conductor/             # goal decomposition, acceptance-criteria checks
│   ├── knowledge/            # memory, skills, steering context, RAG
│   ├── policy/               # approval gates, budgets, audit log
│   ├── scheduler/            # cron-equivalent + hooks (event triggers)
│   ├── archive/              # .gnx export/import — §6
│   ├── api/                  # REST/GraphQL handlers + realtime (WS/SSE)
│   └── store/                # Postgres/SQLite persistence, migrations
├── web/                      # React app (separate module/build, v1)
└── app/                      # Flutter app — mobile + desktop targets (v2/v3)
```

Open design question to settle before writing code: **Postgres-only vs.
Postgres-for-hosted + SQLite-for-self-host.** Hermes itself uses SQLite
successfully for a single-user/single-process tool. Genesis's
multi-org-from-day-one requirement (decision #3) pushes toward Postgres
even for self-host, to avoid maintaining two storage backends with
subtly different transaction/locking semantics. Leaning **Postgres
everywhere**, with a single-container `docker-compose` (app + Postgres)
as the self-host story instead of a SQLite "just one file" story —
flag this explicitly since it's a real tradeoff, not a given.

## 2. Core Data Model (sketch — full schema is its own doc later)

Every row below carries an `org_id`, per decision #3.

| Entity | Purpose |
|---|---|
| `orgs`, `users`, `memberships` | Multi-tenant identity + RBAC roles. |
| `workers` | Any registered agent: `kind` (native / adapter), `adapter_type` (cli/acp/mcp/human/none), config, org-scoped permissions. |
| `provider_credentials` | Per-org (or per-user, scoped) model-provider credentials — see §3. Never exported in archives (decision in `01`, §7). |
| `model_aliases` | User-defined short names → provider + model + optional custom `base_url`. |
| `task_graphs` / `task_nodes` | The Flow/Workflow structure: dependencies, node type (spec / conductor / tool-call / human-approval), checkpoint state. |
| `specs` | Kiro-style `requirements` / `design` / `tasks` structured documents attached to a spec-type node. |
| `conductor_runs` | Goal decomposition instances: parent goal, child work items, acceptance criteria, retry/follow-up decisions, monitoring-loop state. |
| `sessions` | Live interactive threads with a worker — branchable/resumable, linkable to a task node. |
| `knowledge_records` | Memory entries, scoped org/project/worker, with provenance (which worker/session produced it). |
| `skills` | Versioned, shared-or-scoped reusable procedures; usage telemetry. |
| `steering_docs` | Persistent project-level context/conventions injected into workers touching that project. |
| `hooks` | Event → task-graph-advance bindings (file change, task complete, schedule, webhook). |
| `schedules` | Cron-equivalent recurring triggers. |
| `budgets` | Per-org/per-worker/per-project cost ceilings + spend tracking. |
| `audit_log` | Every tool call, decision, and approval, linked to its task thread. |
| `archive_snapshots` | Record of exports/imports — what left, what came in, when. |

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

### 4.2 ACP adapters (bidirectional)
The **Agent Client Protocol** is explicitly a first-class citizen, not
bolted on:
- **Genesis as ACP client:** drive an external ACP-compliant agent
  (e.g. a Kiro Crew bot) as a worker — reuse an existing protocol
  instead of reverse-engineering each tool's private wire format.
- **Genesis as ACP server:** optionally expose the native runtime (§5)
  over ACP too, so any ACP-aware IDE/client (not just Genesis's own
  web/mobile/desktop apps) can drive a Genesis-managed agent directly —
  mirrors Kiro's own "IDE + CLI + web, one underlying agent" model, and
  is what makes Genesis a plausible *backend* for other tools, not just
  a consumer of them.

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

## 5. Native Agent Runtime

The first-party worker type — Genesis's own agent loop, independent of
Hermes, built to the same `WorkerAdapter` interface as everything else
so it gets no special treatment in the task graph (per decision #4).
Owns:

- Tool-calling loop against any model resolved through §3's provider
  registry.
- Its own persistent memory + skills (knowledge service, §2), scoped
  per org/project/worker.
- Session semantics: branch, resume, handoff — same vocabulary as
  Hermes sessions, reimplemented natively against Genesis's own store.

This is the single largest net-new engineering surface in the whole
project — everything else in §4 is "write a connector," this is "write
an agent." Flagged here as the thing `03-data-model.md` and a dedicated
`0X-native-runtime.md` need to go deep on next, not hand-waved further
in this architecture pass.

## 6. Archive Service (`.gnx`)

Implements the format sketched in `01` §7 as its own package: export
walks `org_id`-scoped rows across the entities in §2 (minus
`provider_credentials`' actual secret values) into the zip container;
import reverses it, re-linking credential references against the
importing instance's own `provider_credentials` table and flagging
anything unresolved for the user to supply.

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

- **Self-host:** single `genesisd` binary + Postgres, docker-compose,
  one org, no billing/tenant-isolation UI surfaced (even though the
  schema supports it).
- **Hosted:** same binary, run multi-tenant; `org_id` scoping already
  in the schema does the isolation work; add billing, usage metering,
  and admin tooling on top as hosted-only concerns layered over the
  same core.

## 9. Open Questions From This Pass

1. Postgres-everywhere vs. Postgres-hosted/SQLite-self-host (§1) — needs
   a decision before `03-data-model.md` locks the schema.
2. Exact ACP library/SDK to build on for the Go server+client
   implementation (§4.2) — needs a feasibility check; ACP tooling may
   be more mature in TS/Python than Go today.
3. How much of the native runtime (§5) ships in v1 vs. "adapters only,
   bring your own agent for now" — this is a scope-vs-ambition call the
   user should make explicitly rather than have it default from
   engineering convenience.
4. Realtime transport choice: WebSocket vs. SSE vs. both (SSE for
   one-way streams, WS where the client needs to push too) — affects
   both the Go server and the Flutter client's networking layer choice.

## 10. Suggested Next Documents

- `03-data-model.md` — full schema, migrations strategy, the
  `WorkerAdapter` Go interface in full.
- `04-native-runtime.md` — the native agent runtime's own design, given
  §5 flagged it as the biggest net-new surface.
- `05-archive-format-spec.md` — full `.gnx` spec.
- `06-ui-ux-web.md` — React information architecture.
- `07-ui-ux-flutter.md` — shared Flutter app structure for mobile +
  desktop, adaptive layout strategy.
- `08-roadmap.md` — phased milestones.
