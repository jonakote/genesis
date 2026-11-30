# Genesis — Web UI/UX v0.1 (Draft)

> Status: **Planning only — no code yet.** Builds on `01` decision #6
> (React web, ships first), `02` §9 (SSE + HTTP POST realtime,
> resolved), `03` (the `WorkerAdapter`/`Event` types and full schema),
> and `08-roadmap.md`'s milestones — screens below are explicitly
> tagged with the milestone that introduces them, so this doc describes
> a UI that grows with the roadmap rather than a finished app assumed
> to exist on day one.

## 1. Routing: org-scoped URLs even though v1 shows no org picker

Per `01` decision #3 (multi-org schema, single-org UI), every route
carries `orgId` even in v1:

```
/orgs/:orgId/dashboard
/orgs/:orgId/workers
/orgs/:orgId/workers/:workerId
/orgs/:orgId/graphs
/orgs/:orgId/graphs/:graphId
/orgs/:orgId/sessions/:sessionId
/orgs/:orgId/approvals
/orgs/:orgId/knowledge/{memory,skills,steering}
/orgs/:orgId/hooks
/orgs/:orgId/budgets
/orgs/:orgId/audit-log
/orgs/:orgId/archive
/orgs/:orgId/settings
```

v1's login flow resolves to the user's single org automatically and
never shows a switcher — but the URL shape costs nothing to get right
now and avoids a routing rewrite the day a second org matters (hosted
mode, `01` decision #1).

## 2. Navigation Shell

Left sidebar, persistent across all screens: **Dashboard, Workers,
Task Graphs, Sessions, Approvals, Knowledge, Hooks, Budgets, Audit
Log, Archive, Settings.** Approvals gets a badge count (pending
`human_approval` nodes) — it's the one section that needs to pull a
user's attention proactively, everything else is pull-based browsing.

## 3. Screens, Mapped to the Roadmap

### 3.1 Login + Dashboard (M4)
Single-org auto-resolve login. Dashboard: active workers, active task
graphs, pending approvals count, recent audit log entries — an
overview, not a working screen in itself.

### 3.2 Workers — list + detail (M2, M4)
List: name, adapter type, status. Detail: config (adapter type, e.g.
CLI command/args from `03` §4.1), start/stop controls, linked
sessions. M4 ships this with exactly one adapter type populated
(Claude Code CLI, per `08` §6.1) — the UI doesn't need to special-case
adapter types beyond rendering whatever `config_json` shape that
adapter type defines.

### 3.3 Sessions / live chat (M2, M4)
The core interactive screen: message thread + input box, backed by
the SSE event stream (§5). Branch/resume controls appear once
`sessions.parent_session_id` (`03` §2.1) is wired up — not required
for M4's "watch messages stream in" bar, but the UI component should
be built against the branchable data model from the start rather than
retrofitted.

### 3.4 Task Graphs — list + DAG view (M3, M4, M7)
List: name, project (from `project_slug`, `05`'s schema fix), status.
Detail: a DAG rendering of `task_nodes` with live status color-coding
(pending/running/blocked/done/failed) driven by SSE `status_change`
events (§5). M4 only needs this to render a **linear** chain (M3's
scope); branching/conditional rendering and the richer node types
(spec, conductor, human_approval) light up incrementally as M6/M7
ship. The same graph view is reused, unmodified in structure, for the
Import Review graph (`05` §5.1) once M10 ships — it's a task graph
like any other, so it needs no bespoke import-review screen.

### 3.5 Approvals inbox (M6)
Cross-cutting view of every pending `human_approval` node across all
graphs, not nested inside each graph's detail view — this is the
screen a human actually works from day to day once governance matters,
so it has to aggregate, not just be a filtered graph view.

### 3.6 Spec view (M7)
Three-pane view per spec-type task node: `requirements.md` /
`design.md` / `tasks.md` (`03` §3.3), rendered markdown with an edit
mode — these are living docs, editable by a human mid-flow, not
read-only artifacts.

### 3.7 Conductor run view (M7)
Goal statement, decomposed work items with acceptance criteria and
status, retry count — one level inside a Conductor-type task node's
detail view, not a separate top-level section.

### 3.8 Knowledge — memory / skills / steering browser (M0 data exists;
UI from M4 onward, expanding through the roadmap)
Direct browse/edit of `memory/*.md`, `skills/<slug>/SKILL.md`,
`steering/*.md` (`03` §3.1-§3.4) — since these are just files, the UI
is close to a scoped markdown editor, not a custom data-entry form.
Memory writes go through the same budget-enforcing, drift-checked path
as any other write (`03` §5.2) — the UI surfaces a refusal with the
`.bak` pointer exactly as a CLI caller would get, not a different error
shape.

### 3.9 Hooks (M8)
List/create event-triggered graph-advance bindings — straightforward
CRUD over the `hooks` table.

### 3.10 Budgets (M8)
Per-org/worker/project ceilings and spend, from the `budgets` table —
CRUD + a simple spend-over-time view.

### 3.11 Audit log (M11, data exists from M0 onward)
Searchable (FTS5, `03` §2.1) log viewer, filterable by task node/
worker/actor. Scheduled in M11 ("hardening") for a *polished* search
UI, but a plain unsearchable list can exist earlier for debugging —
worth building incrementally rather than gating all audit visibility
behind the full milestone.

### 3.12 Archive — export/import (M10)
Export: scope picker (instance/org/project per `05` §4), the
`include_org_level` toggle for project-scope exports. Import: upload a
`.gnx`, see the Import Review graph (§3.4) created from it, same as
any task graph.

### 3.13 Settings (M9, M1)
Model provider registry / credential management (`03` §3.6 — add a
credential, assign `model_aliases` in `config.yaml`), org settings,
policy mode (`smart`/`manual`/`off`, `01` §4.3).

## 4. Realtime: SSE Event Payload Shapes (resolves `03` §5's open question)

`02` §9 resolved the transport (SSE server→client, HTTP POST
client→server). `03` §5 flagged that `Event.Payload`'s shape per
`Kind` wasn't specified — the client can't be built against `any`.
Resolved here, since this is the doc where it actually becomes
blocking:

```typescript
type TokenPayload = { text: string };
type ToolCallPayload = { id: string; name: string; arguments: Record<string, unknown> };
type ToolResultPayload = { toolCallId: string; result: unknown; isError: boolean };
type WorkerStatus = "starting" | "idle" | "running" | "waiting_approval" | "error" | "stopped";
type NodeStatus = "pending" | "running" | "blocked" | "done" | "failed";
type StatusChangePayload = { entity: "worker"; from: WorkerStatus; to: WorkerStatus };
type NodeStatusChangePayload = { entity: "task_node"; nodeId: string; from: NodeStatus; to: NodeStatus };
type DonePayload = { reason: "completed" | "stopped" | "error" };
type ErrorPayload = { message: string; recoverable: boolean };
```

One SSE stream per session (`/orgs/:orgId/sessions/:sessionId/events`)
and a second, coarser stream per task graph
(`/orgs/:orgId/graphs/:graphId/events`, carrying only
`status_change`-shaped events for node transitions) — the chat view
subscribes to the first, the DAG view (§3.4) subscribes to the second;
a screen never has to open more streams than it's actually rendering.

## 5. State / Data Layer (brief — not a full frontend architecture doc)

- REST for everything except live event streams: plain `fetch` +
  a thin cache layer (React Query or equivalent) — no need for a
  heavier global state library given most screens are "list this
  table, mutate this row."
- `EventSource` (native SSE) for the two stream types in §4, feeding
  directly into the cache layer's invalidation rather than a separate
  ad-hoc state tree.
- No client-side business logic beyond optimistic UI updates — every
  real decision (can this budget afford this, is this approval
  allowed) is server-side, consistent with the engine-first principle
  (`01` §2.3).

## 6. Open Questions From This Pass

1. **DAG rendering library choice** — not evaluated yet (e.g.
   React Flow vs. a custom SVG renderer); matters once branching/
   conditional graphs (M7) need real interactive rendering, not
   urgent for M4's linear-chain case.
2. **Markdown editor component for Knowledge/Spec screens (§3.6, §3.8)**
   — needs one that supports the memory tool's refusal-on-drift flow
   gracefully (showing the `.bak` diff inline would be the best UX,
   but isn't designed yet).
3. **Approvals inbox real-time behavior under multi-user access** — if
   two admins are both looking at the Approvals inbox and one resolves
   a node, the other's badge count/list needs to update live; not yet
   decided whether that's a third SSE stream (org-wide approvals feed)
   or a polling fallback.
