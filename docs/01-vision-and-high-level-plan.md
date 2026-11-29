# Genesis — High-Level Plan v0.1 (Draft)

> Status: **Planning only — no code yet.** This is the first pass at scope.
> Everything here is a proposal for discussion; expect it to change before
> `design.md`/`architecture.md` are written. Follow-up documents (data model,
> API contracts, archive format spec, UI wireframes) will land in `docs/` as
> this gets refined.

## 1. What Genesis Is

Genesis is a **model-agnostic, agent-agnostic multi-agent orchestration
engine** with a synced knowledge layer and portable data archive, exposed
through a web UI first, then mobile and desktop clients built on the same
engine.

It is not a wrapper around one agent framework. It's a **control plane +
runtime** that can run Hermes, Claude Code, Codex, CrewAI crews, a raw LLM
API call, or a human — side by side, under one org chart, one task graph,
and one knowledge base — and let you manage, audit, and extend all of it
from any device.

### One-line pitches for each surface this draws from

- **From Paperclip**: the *management plane* — org chart for agents, goal
  alignment, budgets, governance/approval gates, task threads, bring-your-
  own-agent/runtime, scheduled routines, skills studio.
- **From Kiro**: the *planning discipline* — spec-driven development
  (requirements → design → tasks → implementation), steering files for
  persistent project context, hooks for event-driven automation, a
  vibe-mode/spec-mode split.
- **From Hermes**: the *runtime substrate* — persistent memory, self-
  improving skills, durable background systems (cron, kanban, curator),
  multi-platform delivery, provider/model agnosticism, profiles, session
  branching/resume.
- **From CrewAI**: the *execution model* — role-based autonomous crews for
  loosely-structured collaboration, Flows for event-driven state machines
  with explicit branching/checkpointing where determinism matters, native
  MCP/A2A support.
- **Genesis-original**: the archive/sync layer, cross-surface session
  continuity (start on web, continue on mobile, hand off to desktop), and a
  unified task-graph that can mix spec-driven, crew-autonomous, and purely
  manual-human nodes in the same workflow.

## 2. Core Design Principles

1. **Agent-agnostic.** Any agent that can accept a task and report a
   result is a worker: Hermes, Claude Code, Codex, a CrewAI crew, an n8n
   workflow, a human. The engine defines an adapter contract, not a
   specific SDK dependency.
2. **Model-agnostic.** No hardcoded provider. Model choice is a per-agent,
   per-task, or per-org setting, resolved through a provider abstraction
   (OpenRouter-style routing, direct provider keys, local models, or a
   proxy like Hermes's `hermes proxy`).
3. **Engine-first, UI-second.** The web UI, mobile app, and desktop app are
   all clients of one engine API (REST/GraphQL + realtime channel for
   streaming). No business logic lives only in a UI layer.
4. **Spec-driven AND autonomous, not forced into one.** Some work wants
   Kiro-style requirements → design → tasks rigor; some wants CrewAI-style
   "give the crew a goal and let them collaborate." Genesis supports both
   as task-node types in the same graph, chosen per task, not per
   installation.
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
| **Worker** | Any agent instance registered with the engine (Hermes session, Claude Code subprocess, CrewAI crew, human user, webhook-driven script). |
| **Adapter** | The engine's integration point for one worker runtime — translates engine task/result schema to that runtime's native protocol (CLI, API, MCP, A2A). |
| **Org Chart** | Hierarchy of workers (and humans) with roles, reporting lines, and permission scopes — Paperclip's model, generalized to any worker type. |
| **Task Graph (Flow)** | A CrewAI-Flow-style directed graph of task nodes with dependencies, branching, and checkpoints. A task node can be: a spec-driven unit (requirements/design/tasks/implementation, Kiro-style), a crew-autonomous unit (goal + role-played collaboration, CrewAI-style), or a leaf tool call. |
| **Spec** | A Kiro-style structured artifact (`requirements.md`, `design.md`, `tasks.md` equivalents, stored as structured data, rendered as markdown) attached to a task-graph node. |
| **Steering Context** | Persistent, scoped instructions (project conventions, security rules, org policy) injected into every worker touching a given project/board — generalization of Kiro's steering files + Hermes's `AGENTS.md`/skills + Paperclip's shared skills. |
| **Hook** | Event-driven trigger (file changed, task completed, schedule fired, webhook received) that starts or advances a task-graph node — Kiro hooks + Hermes cron, unified. |
| **Knowledge Base** | The synced store of memory, skills, artifacts, and task/decision history, scoped per org/project, queryable by any worker with permission. |
| **Genesis Archive (`.gnx`)** | The portable export/import format — see §7. |
| **Session** | A live interactive thread with a worker (chat-style), independent from but linkable to task-graph nodes — mirrors Hermes sessions (branch/resume/handoff) generalized across workers and surfaces. |

## 4. Feature Set (v1 Target)

### 4.1 Multi-agent orchestration
- Org chart: humans + agents, roles, reporting lines, scoped permissions and secrets (Paperclip).
- Task graph / Flows: sequential, parallel, hierarchical, and conditional-branch execution; checkpointing and replay-from-step; fork a flow to try an alternate path without losing the original (CrewAI Flows + Hermes `/branch`, generalized to whole flows).
- Crew mode: goal + role-played agents collaborating autonomously on a task node, manager-agent-mediated or peer (CrewAI Crews).
- Spec mode: requirements → design → tasks → implementation → verification, as a first-class alternative task-node type, with living docs that update as the work progresses (Kiro).
- Mixed graphs: a single flow can have spec-driven nodes, crew nodes, single-tool-call nodes, and human-approval nodes side by side.
- Heartbeats / wake conditions: agents activate on assignment, follow-up message, schedule, or webhook — not just "always running" (Paperclip heartbeats + Hermes cron).

### 4.2 Agent & model agnosticism
- Adapter registry: Hermes, Claude Code, Codex CLI, CrewAI, raw LLM API, custom MCP/A2A worker, human-in-the-loop — "bring your own agent, any runtime."
- Per-task or per-worker model/provider override; credential pools; local-model support; a built-in OpenAI-compatible proxy mode so any external tool can point at Genesis-managed models (Hermes `hermes proxy` pattern, generalized).
- A2A + MCP as first-class wire protocols for worker-to-worker and worker-to-tool communication, so external agents can plug in without a bespoke adapter.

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
- **Web UI (v1 target):** full control plane — org chart, task boards (kanban + flow graph view), spec editor, live session chat per worker, artifact viewer with inline comments (Paperclip), approval queue.
- **Mobile (v2):** monitor + approve + chat; not necessarily full graph editing on small screens, mirrors Paperclip's "mobile ready, monitor and manage" framing.
- **Desktop (v3):** full control plane + local-first mode (can run the engine itself locally, not just as a thin client) — this is where Hermes's existing desktop-app/TUI/plugin ecosystem is the most direct donor.
- All three are clients of the same engine API; no surface gets features the API doesn't expose.

### 4.7 Scheduling & automation
- Scheduled routines (cron-equivalent) triggering a flow, with owner + run history (Paperclip + Hermes cron merged).
- Hooks: event-driven triggers (file save, task completion, webhook, external system event) that start/advance flows (Kiro hooks).
- Chained context: job/flow A's output feeds job/flow B, same as Hermes cron `context_from`, generalized to any two nodes.

## 5. High-Level Architecture (sketch — detailed design doc to follow)

```
┌──────────────────────────────────────────────────────────┐
│                     Clients (thin)                        │
│   Web UI  |  Mobile App  |  Desktop App  |  CLI (later)   │
└───────────────────────┬────────────────────────────────────┘
                         │ REST/GraphQL + realtime (WS/SSE)
┌───────────────────────▼────────────────────────────────────┐
│                     Genesis Engine API                     │
│  Auth · Org/RBAC · Task Graph Service · Policy Engine      │
│  Knowledge Service · Scheduler/Hooks · Archive Service     │
├───────────────────────┬──────────────────────────────────┤
│                 Adapter Layer (plugin bus)                 │
│  Hermes Adapter | Claude Code Adapter | Codex Adapter |     │
│  CrewAI Adapter | MCP/A2A Generic Adapter | Human Adapter   │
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
  adapters (Hermes + one more) that prove the adapter contract is real,
  add the rest incrementally.
- Not building a marketplace/ecosystem for third-party teams/skills in
  v1 — that's a plausible v2+ idea (Paperclip has one), explicitly
  deferred.

## 10. Open Questions for the Next Planning Pass

1. **Hosting model:** self-hosted only (Paperclip's model), cloud SaaS, or
   both from day one?
2. **Primary stack:** no implementation decisions made yet — need a
   follow-up doc comparing options for the engine (e.g. Python/FastAPI
   given Hermes's own Python base vs. Node/TS given Paperclip's stack)
   and the web UI framework.
3. **Identity model:** single-user tool (like a personal Hermes instance)
   vs. multi-user org from day one (like Paperclip) — affects the RBAC
   design significantly and should be settled before `design.md`.
4. **Relationship to Hermes itself:** does Genesis *embed* a Hermes
   instance as its first/reference adapter (reusing its skills/memory/
   cron/kanban machinery directly), or does it reimplement an
   equivalent engine-side and treat Hermes as just one more adapter among
   several? This materially changes v1 scope.
5. **Naming:** "Genesis" is the project/repo name — do we want product
   names for the engine vs. the web UI vs. the archive format now, or
   defer that to closer to launch?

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
