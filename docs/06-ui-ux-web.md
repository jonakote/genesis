# Genesis — Web UI/UX v0.1 (Draft)

> Status: M0 storage is implemented. M1 identity and access-control decisions
> are resolved in `01` §10/`04`; this document assumes deployment-wide
> accounts, cross-org membership, org creation, invitations, and explicit
> OIDC account linking. The current web client is vanilla HTML/CSS/JavaScript
> in the independent `genesis-ui` module. Its Go server embeds those assets and
> proxies allowlisted engine API/OIDC callback paths; it has no database access.
> This is still a prototype, not the planned full Vue + TypeScript M4 shell. It saves
> org-scoped task-graph definitions and ordered steps; worker execution remains
> disabled pending M2 adapter/auth validation. Remaining component choices are
> milestone-scoped spikes, not product blockers.

## 1. Routing: membership-gated org navigation

Every org route carries `orgId`, but the client never treats it as authority:

```text
/login
/register
/orgs                         # membership list and org picker
/orgs/new                     # create an organization
/invitation/accept#<one-time-token> # authenticated, verified-email acceptance
/orgs/:orgId/settings/members # manage members/invites by role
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

After login, users see the organizations where they have active membership,
can switch among them, accept invitations, or create an org. For one org the
client may navigate directly to it, but the org switcher remains available.
Every deep link is re-authorized by the API; denied membership must not leak
whether another org exists. The UI therefore reflects the account/membership
model in `04`, not a single-org shortcut.

## 2. Navigation Shell

Left sidebar, persistent across all screens: **Dashboard, Workers,
Task Graphs, Sessions, Approvals, Knowledge, Hooks, Budgets, Audit
Log, Archive, Settings.** The top-level app header contains the account menu
and an organization picker (create/accept invite actions shown when allowed).
Approvals gets a badge count (pending `human_approval` nodes) — it is the
section needing proactive attention; everything else is pull-based browsing.

## 3. Screens, Mapped to the Roadmap

### 3.1 Account/auth/org selection (M1; dashboard shell M4)
M1 supplies the authentication lifecycle and a minimal usable login,
registration, invitation, and org-switch/create flow: password or approved
OIDC login, explicit account linking, verified email, membership list, and
org creation. The M4 Vue + TypeScript shell adds the dashboard: active workers, task
graphs, pending approvals, and recent audit activity. Do not defer the
minimum account/org UI until M4; M1 cannot be operated securely without it.

### 3.2 Workers — list + detail (M2, M4)
List: name, adapter type, status. Detail: config (adapter type, e.g.
CLI command/args from `03` §4.1), start/stop controls, linked
sessions. M4 ships this with exactly one adapter type populated
(Claude Code CLI, per M2 in `08-roadmap.md`) — the UI doesn't need to special-case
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
Export: scope picker for org/project only (`05` §4); full-instance protected
recovery is not `.gnx` and is an M11 operator path. Project scope includes the
`include_org_level` toggle. Import accepts a `.gnx` into a selected or newly
created org, then shows the Import Review graph (§3.4); it never imports user
accounts or membership state.

### 3.13 Settings (account/org M1; provider/credential settings M9)
Account profile, password/recovery controls, explicitly linked OIDC identities,
and org membership/invitations belong to M1's minimum account shell (`04`).
Org settings and policy are membership/role-gated. Model-provider registry
and credential management (`03` §3.6 — org-owned credential, assign
`model_aliases` in `config.yaml`) ship in M9.

## 4. Realtime: SSE Event Payload Shapes (resolves `03` §6 item 1)

`02` §9 resolved the transport (SSE server→client, HTTP POST
client→server). `03` §6 item 1 flagged that `Event.Payload`'s shape per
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
type OrgEventPayload =
  | { event: "approval_pending"; graphId: string; nodeId: string }
  | { event: "approval_resolved"; graphId: string; nodeId: string }
  | { event: "budget_threshold"; budgetId: string; thresholdPercent: number };
```

Three authenticated streams are standardized: per-session
(`/orgs/:orgId/sessions/:sessionId/events`) for chat, per-graph
(`/orgs/:orgId/graphs/:graphId/events`) for node transitions, and per-org
(`/orgs/:orgId/events`) for approvals inbox/badges and other org-wide
notifications. The org stream is introduced in M6; every stream checks active
membership before opening and closes on revocation. Payloads contain only IDs
and data the caller's role may access; clients fetch the authorized detail via
REST. Recheck authorization on reconnect and avoid sensitive content in push
or event payloads.

## 5. State / Data Layer (brief — not a full frontend architecture doc)

- REST for everything except live event streams: plain `fetch` +
  a thin cache layer (TanStack Query for Vue, or Pinia, or equivalent) — no need for a
  heavier global state library given most screens are "list this
  table, mutate this row."
- `EventSource` (native SSE) for per-session, per-graph, and per-org
  streams (§4), feeding directly into the cache layer's invalidation rather
  than a separate ad-hoc state tree.
- No client-side business logic beyond optimistic UI updates — every
  real decision (can this budget afford this, is this approval
  allowed) is server-side, consistent with the engine-first principle
  (`01` §2 item 3).

## 6. Deferred implementation checks (not user decisions)

1. **DAG rendering library (M7 spike):** compare a maintained Vue Flow
   option against a small custom SVG renderer for accessibility, performance,
   and interaction. This does not block M1–M6's identity or linear graph work.
2. **Markdown editor (M4/M7 spike):** choose a component with a safe drift
   refusal/recovery flow and inline diff support. This does not alter the
   storage/write contract in `03`.
3. **Multi-user approval updates — resolved:** M6 adds a third, authorized
   per-org SSE stream (`/orgs/:orgId/events`) for pending/resolved approval
   events; no polling fallback is required for the inbox. Membership is
   checked on connect/reconnect and revoked streams close (`04`/§4).
