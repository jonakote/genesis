# Genesis — High-Level Plan v0.1 (Draft)

> Status: **M0 per-org storage foundation is implemented and verified on the
> current Linux host.** Account/org/auth choices are resolved in §10 and
> specified in `04-platform-identity-and-access-control.md`; the v1–v3 scope
> is mapped to M0–M11 in §4.8/`08-roadmap.md`. Remaining items are milestone-
> scoped technical, security, and hosted-release validation gates, not open
> product decisions required to begin M1. This is not a production-readiness
> claim.

## 1. What Genesis Is

Genesis is a **model-agnostic, agent-agnostic multi-agent orchestration
engine** with a synced knowledge layer and portable data archive, exposed
through a web UI first, then mobile and desktop clients built on the same
engine.

It is not a wrapper around one agent framework. It's a **control plane +
runtime** that can run Hermes, Claude Code, Codex, a Kiro-Crew-style bot,
a raw LLM API call, or a human — side by side, under one org chart, one
task graph, and one knowledge base — and let you manage, audit, and
extend all of it from any device.

### One-line pitches for each surface this draws from

- **From Paperclip**: the *management plane* — org chart for agents, goal
  alignment, budgets, governance/approval gates, task threads, bring-your-
  own-agent/runtime, scheduled routines, skills studio.
- **From Kiro**: the *planning discipline* — spec-driven development
  (requirements → design → tasks → implementation), steering files for
  persistent project context, hooks for event-driven automation, a
  vibe-mode/spec-mode split.
- **From Hermes**: the *proof that this feature set works* — persistent
  memory, self-improving skills, durable background systems (cron,
  kanban, curator), multi-platform delivery, provider/model
  agnosticism, profiles, session branching/resume. Genesis studies this
  and builds its own independent, native implementation of equivalent
  capability — it does not depend on Hermes as software. (See §10,
  decision #4 — this was revised from the first review's "Hermes as
  reference adapter" framing.)
- **From Kiro Crew** (AWS's open-source, self-hostable multi-agent
  workspace built on top of Kiro — a distinct product from the Kiro IDE
  itself, and distinct from CrewAI the Python framework): the
  *cross-session coordination model* — **Conductor mode** (decompose one
  goal into discrete work items, run each in its own worker session,
  check acceptance criteria per item, decide retry/follow-up/finish,
  survive tab closes and turn caps via a durable monitoring loop);
  **Bots** (durable, named, long-running agents that own one slice of
  the work — e.g. "build health," "deployment" — with their own memory,
  goals, and permission limits, and no end date); **Subagents** (ad-hoc
  parallel fan-out for research/prototyping inside one conversation,
  results flow back to the parent automatically); **Workflows**
  (explicit, authored-script orchestration — fan-out, pipelines,
  judge-and-verify stages — for repeatable multi-agent structure, as
  distinct from one-off subagent calls); built on the **Agent Client
  Protocol (ACP)** with live, per-agent observability (an Activity view,
  one card per agent, showing plan/tool-calls/approvals as they happen);
  a `session_send` primitive for one session to message another
  directly; and multi-instance management (one hub overseeing several
  remote Crew instances).
- **Genesis-original**: the archive/sync layer, cross-surface session
  continuity (start on web, continue on mobile, hand off to desktop), and a
  unified task-graph that can mix spec-driven, crew-coordinated, and purely
  manual-human nodes in the same workflow.

## 2. Core Design Principles

1. **Agent-agnostic.** Any agent that can accept a task and report a
   result is a worker: Hermes, Claude Code, Codex, a Kiro Crew bot, an
   n8n workflow, a human. The engine defines an adapter contract, not a
   specific SDK dependency.
2. **Model-agnostic.** No hardcoded provider. Model choice is a per-agent,
   per-task, or per-org setting, resolved through a provider abstraction
   (OpenRouter-style routing, direct provider keys, local models, or a
   proxy like Hermes's `hermes proxy`).
3. **Engine-first, UI-second.** The web UI, mobile app, and desktop app are
   all clients of one engine API (REST/GraphQL + realtime channel for
   streaming). No business logic lives only in a UI layer.
4. **Spec-driven AND autonomous, not forced into one.** Some work wants
   Kiro-style requirements → design → tasks rigor; some wants Kiro-Crew-
   style "give it a goal, let Conductor mode decompose and run it across
   worker sessions." Genesis supports both as task-node types in the same
   graph, chosen per task, not per installation.
5. **Durable by default.** Task/session state is persisted in each org's
   SQLite database; deployment-wide accounts and org memberships live in
   the separate `identity.db` (`02` §1a; `03` §1/§2; `04`). Files hold
   curated, human-facing knowledge. A future client-server store requires
   a separate, explicit topology decision.
6. **Governed by default.** Every agent action that touches money, external
   systems, or irreversible state passes through a configurable approval
   gate — mirroring Paperclip's governance model and Hermes's approval
   modes, unified into one policy engine instead of two different ones.
7. **Portable org data.** Organization-level knowledge, worker/workflow
   configuration, and task history can be exported as a portable archive;
   identity accounts, membership/session state, password hashes, and raw
   secrets are excluded. Instance disaster recovery is a separately
   protected snapshot, not portable `.gnx` import.

## 3. Primary Concepts & Vocabulary

| Term | Meaning |
|---|---|
| **Engine** | The core server: task graph, state store, policy engine, adapter registry, sync/archive service. Headless; UI-agnostic. |
| **Worker** | Any agent instance registered with the engine (Hermes session, Claude Code subprocess, Kiro Crew bot, human user, webhook-driven script). |
| **Adapter** | The engine's integration point for one worker runtime — translates engine task/result schema to that runtime's native protocol (CLI, API, MCP, ACP). |
| **Org Chart** | Hierarchy of workers (and humans) with roles, reporting lines, and permission scopes — Paperclip's model, generalized to any worker type. |
| **Task Graph (Flow)** | A directed graph of task nodes with dependencies, branching, and checkpoints — in the spirit of Kiro Crew's authored Workflows (fan-out/pipeline/judge-and-verify stages). A task node can be: a spec-driven unit (requirements/design/tasks/implementation, Kiro-style), a Conductor-coordinated unit (one goal decomposed into worker sessions with acceptance-criteria checks, Kiro-Crew-style), or a leaf tool call. |
| **Spec** | A Kiro-style structured artifact (`requirements.md`, `design.md`, `tasks.md` equivalents, stored as structured data, rendered as markdown) attached to a task-graph node. |
| **Steering Context** | Persistent, scoped instructions (project conventions, security rules, org policy) injected into every worker touching a given project/board — generalization of Kiro's steering files + Hermes's `AGENTS.md`/skills + Paperclip's shared skills. |
| **Hook** | Event-driven trigger (file changed, task completed, schedule fired, webhook received) that starts or advances a task-graph node — Kiro hooks + Hermes cron, unified. |
| **Knowledge Base** | The synced store of memory, skills, artifacts, and task/decision history, scoped per org/project, queryable by any worker with permission. |
| **Genesis Archive (`.gnx`)** | The portable export/import format — see §7. |
| **Session** | A live interactive thread with a worker (chat-style), independent from but linkable to task-graph nodes — mirrors Hermes sessions (branch/resume/handoff) generalized across workers and surfaces. |

## 4. Feature Set (end-state target, phased by §9 and `08-roadmap.md`)

This section describes the intended product, not a promise that all listed
features ship in v1. In v1, M0–M11 provide storage, identity, adapters,
linear task graphs, web UI, approvals/workflows, scheduler/budgets, providers,
and archives. Native reasoning runtime, Flutter mobile, and ACP server are
v2; Flutter desktop/local-engine mode is v3. Capabilities not mapped to an
M0–M11 exit criterion are deferred, not implied by the v1 label.

### 4.1 Multi-agent orchestration
- Org chart: humans + agents, roles, reporting lines, scoped permissions and secrets (Paperclip).
- Task graph / Workflows: sequential, parallel, hierarchical, and conditional-branch execution; checkpointing and replay-from-step; fork a flow to try an alternate path without losing the original (Kiro Crew Workflows' fan-out/pipeline/judge-and-verify stages + Hermes `/branch`, generalized to whole flows).
- Conductor mode: give a task node one goal; it's decomposed into discrete work items, each run in its own worker session, checked against acceptance criteria, with retry/follow-up/finish decided automatically — survives disconnects via a durable monitoring loop (Kiro Crew).
- Bots: durable, named, long-running workers that own one ongoing slice of work (e.g. "build health," "release readiness"), with their own memory, goals, and permission limits, and no end date (Kiro Crew Bots + Paperclip's org-chart roles, merged).
- Subagents: ad-hoc parallel fan-out for research/prototyping inside a live session, with results flowing back to the parent automatically (Kiro Crew Subagents + Hermes `delegate_task`, already near-identical primitives).
- Spec mode: requirements → design → tasks → implementation → verification, as a first-class alternative task-node type, with living docs that update as the work progresses (Kiro).
- Mixed graphs: a single flow can have spec-driven nodes, Conductor/Bot-coordinated nodes, single-tool-call nodes, and human-approval nodes side by side.
- Heartbeats / wake conditions: agents activate on assignment, follow-up message, schedule, or webhook — not just "always running" (Paperclip heartbeats + Hermes cron).

### 4.2 Agent & model agnosticism
- Native Genesis agent runtime: a first-party, built-in worker type with its own persistent memory, skills, and scheduling — an independent, native implementation of what Hermes proved out, not a dependency on Hermes itself.
- Adapter registry for everything else: Hermes, Claude Code, Codex CLI, Kiro Crew bots, raw LLM API, custom MCP/ACP worker, human-in-the-loop — "bring your own agent, any runtime," all optional and symmetric, none privileged over the native runtime.
- **Model provider registry — explicit Hermes-parity target, not just "a few providers":** custom models/endpoints (arbitrary base URL + API key, OpenAI-compatible or not) as a first-class provider type, plus every provider class Hermes ships support for today — API-key providers (OpenRouter, Anthropic, Gemini, xAI, DeepSeek, GLM, MiniMax, Kimi, Alibaba/DashScope, Fireworks, Novita, NVIDIA, DeepInfra, and the rest of that long tail), OAuth-device-code providers (Nous, OpenAI-Codex, Qwen, MiniMax), cloud-SDK providers (Bedrock, Vertex, Azure Foundry), credential pooling with automatic rotation across multiple keys per provider, and configurable fallback chains when a primary provider fails. User-defined model aliases (short names mapped to a specific model+provider+optional custom endpoint) are part of this too.
- **CLI and ACP integrations as adapters, not afterthoughts:** any agent CLI (Claude Code, Codex CLI, Gemini CLI, etc.) is a worker via a subprocess-based CLI adapter. The **Agent Client Protocol (ACP)** is supported both directions — Genesis can act as an ACP *client* to drive an external ACP-compliant agent (e.g. a Kiro Crew bot) as a worker, and can optionally expose its own native runtime as an ACP *server* so external ACP-aware clients/IDEs can drive a Genesis-managed agent directly, mirroring how Kiro itself ships as IDE + CLI + web against one underlying agent.
- Per-task or per-worker model/provider override; credential pools; local-model support; a built-in OpenAI-compatible proxy mode so any external tool can point at Genesis-managed models (Hermes `hermes proxy` pattern, generalized).
- MCP (tools) and ACP (agent-to-client/observability, Kiro Crew's wire protocol) as first-class integration points, so external agents and tools can plug in without a bespoke adapter; a `session_send`-style primitive (Kiro Crew) lets one worker message another's session directly, not just the engine mediating everything.

### 4.3 Governance & safety
- Unified approval policy engine: per-action risk classification (smart/manual/off, Hermes-style), per-role/per-agent override (Paperclip-style "ask first / allowed / off" per connection).
- Budgets: per-agent, per-project, per-org cost ceilings with alerts and auto-pause.
- Full audit trail: every decision, tool call, and approval, attached to the task thread it belongs to (Paperclip ticket system + Hermes tool-call logging).
- Secret scoping: a secret is visible only to the worker(s) explicitly granted it; no org-wide credential leakage by default.

### 4.4 Knowledge & memory
- Durable, queryable knowledge base per org/project: memory, skills, past decisions, artifacts.
- Skill studio: write/install/version/test skills, shared org-wide or scoped to one worker (Paperclip Skill Studio + Hermes skills, merged into one model since they're nearly identical already).
- Steering context: project-level persistent rules, available to every worker touching that project, versioned like code.
- RAG-style retrieval over the knowledge base for any worker, not just chat history — this is new relative to all three source tools, which keep memory mostly per-agent.

### 4.5 Sync & portability — the Genesis Archive
- **Scope:** one org or one project at a time in v1. A full-instance
  protected recovery snapshot is separate from portable `.gnx` and is
  specified as an M11 gate in `02` §9 item 1.
- **Contents:** organization configuration and work product — workers,
  task graphs/history, memory, skills, specs, steering docs, and connection
  *references* (never raw secrets). Account identities, passwords, sessions,
  and org membership state are excluded. Human-worker/account references are
  imported as unassigned placeholders requiring an authorized local user.
- Format details in §7 — portable interchange is a first-class feature,
  but not a substitute for disaster recovery.
- Use cases: move an org/project between instances, share a reusable team
  template (Paperclip Ready-Made Teams) as a file instead of a live connection,
  or export a portable content snapshot. Exact rollback/disaster recovery uses
  the protected instance-recovery snapshot (`02` §9 item 1), not additive import.

### 4.6 Multi-surface delivery
- **Web UI (v1 target, Vue + TypeScript):** full control plane — org chart, task boards (kanban + flow graph view), spec editor, live session chat per worker, artifact viewer with inline comments (Paperclip), approval queue.
- **Mobile (v2, Flutter):** monitor + approve + chat; not necessarily full graph editing on small screens, mirrors Paperclip's "mobile ready, monitor and manage" framing.
- **Desktop (v3, Flutter):** full control plane + local-first mode (can run the engine itself locally, not just as a thin client). Mobile and desktop share one Flutter codebase with adaptive layouts — same business logic, different shells — rather than two separate native builds.
- All three are clients of the same engine API; no surface gets features the API doesn't expose.

### 4.7 Scheduling & automation
- Scheduled routines (cron-equivalent) triggering a flow, with owner + run history (Paperclip + Hermes cron merged).
- Hooks: event-driven triggers (file save, task completion, webhook, external system event) that start/advance flows (Kiro hooks).
- Chained context: job/flow A's output feeds job/flow B, same as Hermes cron `context_from`, generalized to any two nodes.

### 4.8 Phase map (scope boundary)

- **v1:** adapter-backed workers; linear graphs in M3; approvals in M6;
  branching/parallel graphs, Conductor, spec mode, and workflow-level
  fan-out/judge stages in M7; hooks/schedules/budgets in M8; Vue + TypeScript web.
  Persistent worker definitions are M2 records; autonomous recurring work
  belongs to M8. "Subagent" fan-out in v1 is represented by M7 child work
  items/sessions, not a separate runtime primitive.
- **v2:** first-party reasoning runtime and its skills/memory/scheduling
  behavior; ACP server; Flutter mobile. New runtime-dependent compaction and
  governed learning features are designed against `09` before implementation.
- **v3:** Flutter desktop, bundled local engine, and local-first/offline
  acceptance. Details and gates are in `07`.

Anything not stated above or assigned an M0–M11 gate in `08` remains
explicitly deferred.

## 5. High-Level Architecture (summary — detailed design in `02`)

```
┌──────────────────────────────────────────────────────────┐
│                     Clients (thin)                        │
│   Web UI (Vue+TS)  |  Mobile App (Flutter)  |  Desktop     │
│                        App (Flutter, shared codebase)      │
└───────────────────────┬────────────────────────────────────┘
                         │ REST/GraphQL + realtime (WS/SSE)
┌───────────────────────▼────────────────────────────────────┐
│                     Genesis Engine API (Go)                 │
│  Auth · Org/RBAC · Task Graph Service · Policy Engine      │
│  Knowledge Service · Scheduler/Hooks · Archive Service     │
├───────────────────────┬──────────────────────────────────┤
│   Native Agent Runtime        │   Adapter Layer (plugin bus) │
│   (first-party, Hermes-       │   Hermes | Claude Code |     │
│   inspired but independent)   │   Codex | Kiro Crew |        │
│                                │   Generic MCP/ACP | Human    │
├───────────────────────┴──────────────────────────────────┤
├──────────────────────────────────────────────────────────┤
│ Deployment identity.db: accounts, identities, orgs,        │
│ memberships, invitations, and sessions                    │
│ Per-org files + state.db: workers, tasks, sessions, audit │
└──────────────────────────────────────────────────────────┘
```

**Resolved architecture:** v1 is a modular Go monolith with adapter workers
isolated as subprocesses where applicable. The API/service process owns
identity authorization and org-scoped stores; arbitrary worker execution is
not in-process. See `02` §§1, 4, 8 for boundaries and hosted topology.

## 6. Spec-Driven Task Lifecycle (Kiro-style node type)

```
Idea / Prompt
     │
     ▼
Requirements  (user stories + acceptance criteria)
     │
     ▼
Design        (architecture, data model, interfaces)
     │
     ▼
Tasks         (checklist, each task assignable to any worker type)
     │
     ▼
Implementation → Verification (diff/screenshot/test review, human or agent)
     │
     ▼
Living docs updated in place; task graph marks node complete
```

This document is the product/requirements baseline; its design, data model,
identity, UI, archive, roadmap, and context strategy are decomposed into the
indexed `02`–`09` specifications. M0 is already implemented; the next work is
M1 per `08`, not another preliminary planning pass.

## 7. Genesis Archive — portable `.gnx` scope

The concrete v1 `.gnx` container, validation, and import rules are in
`05-archive-format-spec.md`; this summary is not a second specification.

- **Container:** one ZIP-based `.gnx` for one organization or project; the
  manifest records format version, scope, source org/instance fingerprint,
  timestamp, and content inventory.
- **Contents:** org worker/workflow definitions and configuration,
  task/history records, memory, skills, specs, and steering docs. Provider
  credential references may be included, raw values never are.
- **Excluded:** deployment accounts, password hashes, OIDC identities,
  browser sessions, and org membership state. Human-worker references are
  imported as unassigned placeholders for an authorized local user to map.
- **Not disaster recovery:** import is additive and re-mints IDs. Full-instance
  restore preserving IDs/memberships uses the protected M11 recovery snapshot
  described in `02` §9 item 1, not `.gnx`.
- **Out of v1:** artifact blobs and whole-instance portable `.gnx` export.

## 8. What Genesis Should Be Able to Do, End State

By the point this roadmap is "done" (subject to revision as we build):

1. Stand up an org of mixed human + AI workers from any agent runtime,
   give them a goal, and watch structured work flow through specs, crews,
   and manual approvals in one task graph — from a browser, phone, or
   desktop app, with the same state underneath all three.
2. Swap the model or the agent runtime behind any worker without losing
   that worker's history, skills, or place in the org chart.
3. Export an entire project (or just a reusable team template) to one
   file and hand it to another instance, another team, or an archive —
   and get back exactly what left, minus secrets.
4. Trust the governance layer enough to let agents touch money, deploys,
   and external systems, because every action is budgeted, approved
   per-policy, and logged against the task thread that caused it.
5. Treat "write a skill once" as something that benefits every worker in
   the org, not just the one that learned it — knowledge compounds
   instead of staying siloed per agent.
6. Never be locked into one vendor's agent, one model provider, or one
   client surface — the engine is the product; every UI is replaceable.

## 9. Explicit Non-Goals for v1

- Not building our own foundation model or agent reasoning loop — Genesis
  orchestrates existing agents/runtimes, it doesn't replace them.
- Not shipping mobile or desktop clients in v1 — web UI first, by the
  user's own instruction; the other two are designed-for but not built
  until the engine + web UI are solid.
- Not implementing every adapter on day one — M2 proves the CLI contract
  with Claude Code; M5 adds ACP; M6 adds the human adapter. Codex and further
  adapters follow only after the interface is proven. Hermes is optional and
  is not a core dependency (decision #4 below).
- Not building a marketplace/ecosystem for third-party teams/skills in
  v1 — that's a plausible v2+ idea (Paperclip has one), explicitly
  deferred.

## 10. Decisions Log

Resolved in the first planning review (superseding the open questions
that used to live here):

1. **Hosting model: both self-hosted and hosted, from day one.** The
   engine must be deployable as a single self-hosted instance (Paperclip/
   Hermes-style, docker-compose or bare process) *and* as a multi-tenant
   hosted service. Consequence: multi-tenancy isolation (per-org data
   boundaries, resource/budget limits) is a day-one architectural
   requirement, not a retrofit — this directly motivated decision #3.
2. **Engine stack: Go.** Chosen over Python/FastAPI and Node/TS,
   specifically for this workload: an orchestration engine spends most
   of its time on concurrent I/O — many simultaneous worker sessions,
   streaming responses, adapter calls to external agent runtimes/APIs —
   which goroutines/channels handle with less friction than Rust's
   ownership model and less overhead than Python's GIL-bound concurrency.
   Mature ecosystem for exactly this shape of system (gRPC, the pure-Go
   SQLite driver used for the hybrid storage layer, durable-execution
   patterns — see `02` §1a for why storage ended up files+SQLite, not
   Postgres as originally assumed here). The web UI is TypeScript/Vue
   regardless of backend language choice — that was never actually in
   question.
3. **Identity/org model: one account per user per deployment, multiple orgs
   from day one.** An account can be invited into any organization on the
   platform and may create its own organization; membership is checked for
   every org-scoped operation. The hosted service has one shared account
   namespace; separate self-hosted installations are separate namespaces.
   `identity.db` holds deployment-wide users, login identities, org registry,
   and memberships; each org keeps isolated state/files. The web UI includes
   organization switching and creation rather than assuming a single org.
4. **Relationship to Hermes: independent — Genesis does not depend on
   Hermes as software.** *Revised from the first review*, which had
   proposed "adapter-contract-first, Hermes as the reference adapter
   implementation." The user's direction is firmer than that: Genesis
   builds its own native agent runtime — persistent memory, skills,
   scheduling, durable multi-agent coordination, governance — as
   first-party Go services, directly. Hermes is studied as proof the
   feature set works, not depended on as a library, subprocess, or
   adapter target. An actual Hermes instance *can* still be plugged in
   later as one optional external worker, exactly as Claude Code or Kiro
   Crew could be — but that's symmetric with every other adapter, never
   a core dependency, and not required for Genesis to function at all.
5. **Naming: "Genesis" is the platform name.** Not deferred — this is
   the actual product name, not just the repo/project name. Sub-product
   naming (e.g. the archive format, if it wants a name beyond `.gnx`)
   can still wait.
6. **UI stack: Vue + TypeScript for web, Flutter for mobile and desktop.** Web ships
   first. Mobile and desktop share one Flutter codebase with adaptive layouts.
   Web and mobile are thin clients of the Go API; desktop is a thin client
   when connected remotely and may launch a local `genesisd` in v3 (see `07`),
   the only scoped exception. All authenticated surfaces use the same account,
   org membership, and authorization model (`04`).

7. **Account-linked OIDC — resolved by user; authentication methods are the
   v1 baseline:** OIDC external identities attach to a user's deployment-wide
   account, not to an org. v1 uses built-in password login plus
   deployment-allowlisted OIDC; linking is explicit and never based only on
   email. The org-specific mandatory-SSO policy is deferred. Security and
   lifecycle detail is in `04-platform-identity-and-access-control.md`.

## 11. Planning Documents

The planning documents are indexed in `README.md`: `02-architecture.md`,
`03-data-model.md`, `04-platform-identity-and-access-control.md`,
`05-archive-format-spec.md`, `06-ui-ux-web.md`, `07-ui-ux-flutter.md`,
`08-roadmap.md`, and `09-context-efficiency-and-learning.md`. A dedicated native-runtime design
is deferred until v2 scoping begins; it is intentionally not a v1
prerequisite. Security and hosted-operation gates remain tracked in the
owning specifications and must close before the relevant deployment or
feature ships.
