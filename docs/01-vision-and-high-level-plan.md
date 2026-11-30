# Genesis — High-Level Plan v0.1 (Draft)

> Status: **Planning only — no code yet.** v0.1 drafted the concept; the
> 5 initial open questions (§10) are now resolved — see the Decisions Log.
> Next up is `02-architecture.md`. Expect further detail docs (data model,
> adapter contract, archive format spec, UI wireframes) to land in `docs/`
> as this gets refined.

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
5. **Durable by default.** Task state, agent state, and conversation/
   knowledge state survive process restarts — SQLite/Postgres-backed, not
   memory-resident. (Mirrors Hermes's kanban/cron durability model, scoped
   up to the whole engine.)
6. **Governed by default.** Every agent action that touches money, external
   systems, or irreversible state passes through a configurable approval
   gate — mirroring Paperclip's governance model and Hermes's approval
   modes, unified into one policy engine instead of two different ones.
7. **Portable knowledge.** Everything the system has learned or stored
   (memory, skills, task history, artifacts, org chart, connections
   metadata) can be exported to one archive file and re-imported elsewhere
   — this is a first-class feature, not a backup afterthought.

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

## 4. Feature Set (v1 Target)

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
- One-file export/import of a project, org, or the whole instance: org chart, task graphs + history, knowledge base, skills, steering context, connection *metadata* (never raw secrets).
- Format details in §7 — this is Genesis's clearest point of differentiation from all three source tools, none of which have a true portable interchange format today.
- Use cases: move from a solo instance to a team instance, snapshot-before-risky-change rollback (beyond Hermes's per-session `/rollback`, at the whole-project level), share a reusable "team template" (Paperclip Ready-Made Teams) as a file instead of a live connection.

### 4.6 Multi-surface delivery
- **Web UI (v1 target, React):** full control plane — org chart, task boards (kanban + flow graph view), spec editor, live session chat per worker, artifact viewer with inline comments (Paperclip), approval queue.
- **Mobile (v2, Flutter):** monitor + approve + chat; not necessarily full graph editing on small screens, mirrors Paperclip's "mobile ready, monitor and manage" framing.
- **Desktop (v3, Flutter):** full control plane + local-first mode (can run the engine itself locally, not just as a thin client). Mobile and desktop share one Flutter codebase with adaptive layouts — same business logic, different shells — rather than two separate native builds.
- All three are clients of the same engine API; no surface gets features the API doesn't expose.

### 4.7 Scheduling & automation
- Scheduled routines (cron-equivalent) triggering a flow, with owner + run history (Paperclip + Hermes cron merged).
- Hooks: event-driven triggers (file save, task completion, webhook, external system event) that start/advance flows (Kiro hooks).
- Chained context: job/flow A's output feeds job/flow B, same as Hermes cron `context_from`, generalized to any two nodes.

## 5. High-Level Architecture (sketch — detailed design doc to follow)

```
┌──────────────────────────────────────────────────────────┐
│                     Clients (thin)                        │
│   Web UI (React)  |  Mobile App (Flutter)  |  Desktop     │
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
│              Durable State (Postgres/SQLite)               │
│   orgs · workers · tasks/flows · specs · knowledge ·        │
│   skills · audit log · budgets · archive snapshots          │
└──────────────────────────────────────────────────────────┘
```

Open question for the design doc: single monolith engine (simplest to
ship a v1) vs. engine-core + separate adapter-worker processes (safer
isolation, closer to how Paperclip/Hermes actually run agents as
subprocesses). Leaning toward the latter for anything that executes
arbitrary code, for the same sandboxing reasons Hermes and Paperclip
both already isolate worker execution.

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

This mirrors exactly what we're doing with Genesis itself right now:
this document is the "requirements" pass before a `design.md`/`tasks.md`
follow-up — proving the model on our own process before building it.

## 7. Genesis Archive — Draft Format Spec

(Full spec is its own follow-up doc; this is the shape.)

- **Container:** a single `.gnx` file — a zip archive with a manifest.
- **`manifest.json`:** format version, export scope (instance/org/project),
  exported-at timestamp, source instance fingerprint, content inventory.
- **`org/`:** org chart, roles, worker definitions (adapter type + config,
  *not* credentials — credential refs only, resolved against the
  importing instance's own vault).
- **`knowledge/`:** memory entries, skills (with version history),
  steering context docs — portable markdown/JSON, same spirit as how
  Hermes skills are already just files.
- **`tasks/`:** flows, specs, task history, audit log — enough to
  reconstruct full project history on import, not just current state.
- **`artifacts/`:** files/documents produced by workers, referenced by
  task history.
- **Secrets policy:** never included. Import re-links to credentials the
  *importing* instance already has, or flags unresolved ones for the
  user to supply — this is non-negotiable, not a configurable toggle.
- **Partial export/import:** must support exporting one project or one
  org, not only "everything," so teams can share a reusable template
  (Paperclip Ready-Made Teams) without exporting their whole knowledge
  base.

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
- Not implementing every adapter on day one — ship with 1-2 reference
  adapters (CLI, i.e. Claude Code or Codex, plus one more) that prove
  the adapter contract is real, add the rest incrementally. (Note:
  earlier drafts of this bullet said "Hermes + one more" — stale once
  decision #4 below settled that Hermes isn't a dependency or
  reference adapter at all; the adapter types that actually exist in
  `02`/`03` are CLI, ACP, and human.)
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
   Postgres as originally assumed here). The web UI is TypeScript/
   React regardless of backend language choice — that was never actually
   in question.
3. **Identity/org model: multi-org-capable data model from day one, but
   single-org UI at first.** Every entity (worker, task, knowledge
   record, archive) is scoped to an org ID from the first migration, even
   though the v1 UI only ever shows you your own org. Avoids the
   expensive later migration of bolting multi-tenancy onto a single-
   tenant schema, and is required anyway by decision #1 (hosted mode
   needs tenant isolation).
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
6. **UI stack: React for web, Flutter for mobile and desktop.** Web
   ships first per the user's priority. Mobile and desktop are a single
   shared Flutter codebase with adaptive layouts rather than two separate
   native builds — both are still pure thin clients of the Go engine API,
   consistent with the engine-first principle (§2.3); no engine logic
   lives in the Flutter app just because it's capable of running
   standalone.

No open questions remain from this round. New ones (specific DB engine,
exact adapter contract shape, deployment/orchestration tooling, the
native runtime's internal module boundaries) will surface while writing
`02-architecture.md` and are expected — they'll be logged there, not
retrofitted into this document.

## 11. Suggested Next Documents (once this is reviewed)

- `docs/02-architecture.md` — concrete component design, chosen stack,
  deployment model.
- `docs/03-data-model.md` — entities, schemas, the task-graph state
  machine in detail.
- `docs/04-adapter-contract.md` — the exact API any worker adapter must
  implement.
- `docs/05-archive-format-spec.md` — full `.gnx` spec with versioning and
  migration rules.
- `docs/06-ui-ux-web.md` — web UI information architecture and key
  screens.
- `docs/07-roadmap.md` — phased milestones with scope cuts per phase.

---
*This document is intentionally a first pass. Nothing in it should be
treated as locked until the open questions in §10 are resolved.*
