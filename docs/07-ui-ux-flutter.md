# Genesis — Flutter UI/UX v0.1 (Draft) — Mobile (v2) + Desktop (v3)

> Status: M0 storage is implemented; account and org behavior is resolved in
> `01` §10 and `04`. Flutter remains post-v1 (mobile v2, desktop v3): all
> Flutter clients use the same authenticated account and may access any org
> in which that account has membership. Desktop local-first mode points to a
> local deployment with its own account namespace; it is not a single-org UI
> exception. SSE/package and platform packaging details are milestone-scoped
> implementation spikes.

## 1. One Codebase, Two Shells

Single Flutter app, platform/screen-size breakpoints choosing between
two navigation shells — not two apps, not a shared-package-plus-two-
apps split. Business logic (API client, SSE handling, state) is
shared unconditionally; only the shell and which screens are reachable
differ:

- **Mobile shell** (phone/tablet-compact): bottom tab bar — Dashboard,
  Sessions, Approvals, More (Knowledge/Settings tucked behind "More").
  Matches `01` §4.6's mobile scope: monitor + approve + chat, not full
  graph editing on a small screen.
- **Desktop shell** (wide layout, mouse+keyboard): the same sidebar
  structure as `06-ui-ux-web.md` §2, verbatim — Dashboard, Workers,
  Task Graphs, Sessions, Approvals, Knowledge, Hooks, Budgets, Audit
  Log, Archive, Settings. Desktop is explicitly full control-plane
  parity with web (`01` §4.6), so there's no screen-reduction logic
  here the way there is for mobile.

## 2. Mobile (v2) Screen Scope

Deliberately a subset of `06`'s full screen list, not a shrunk version
of every screen:

- **Dashboard** — same content as web §3.1, condensed to a card list.
- **Sessions / chat** (`06` §3.3) — full parity with web here; chat is
  explicitly in-scope for mobile (`01` §4.6), not cut down.
- **Approvals inbox** (`06` §3.5) — full parity; this is the other
  explicitly-named mobile use case.
- Everything else (Task Graph DAG editing, Spec editing, Hooks,
  Budgets CRUD, Archive export/import) is **view-only or absent** on
  mobile in v2 — a worker's task graph can be *viewed* read-only from
  the Dashboard, but editing/creating flows is a desktop/web action.
  This isn't a technical limitation, it's the scope `01` §4.6 already
  drew; don't quietly expand it screen-by-screen during implementation
  without it being a deliberate call.

### 2.1 Push notifications — a real mobile-only requirement

Web and desktop both stay open and connected to SSE (`06` §4) while in
use; mobile apps get backgrounded or killed, so an approval raised
while the app isn't foregrounded needs a **push notification** path
(FCM for Android, APNs for iOS), not just an SSE stream that silently
stops delivering. The engine needs a notification-dispatch hook on
`human_approval` node creation (ties into `03`'s `hooks` mechanism —
a push notification is just another hook action type, not a special
mobile-only backend feature) rather than inventing a parallel
mobile-specific push service.

## 3. Desktop (v3) Scope

- Full control-plane parity with web — every screen in `06` §3,
  unreduced, in the sidebar shell (§1).
- **Local-first mode**: the desktop app can launch and manage a local
  `genesisd` process directly (bundled binary or a documented
  "point at your own locally-running instance" fallback — see §5.1),
  not just act as a thin client against a remote engine. This is the
  one place in the whole system where a client is more than a thin
  client, and it's an explicit, scoped exception (`01` §4.6), not a
  precedent for adding engine logic to any other surface.
- When running local-first, the client signs into the local deployment and
  lists its organizations/memberships. An installation with one org may
  auto-navigate after login, but org selection and membership checks remain
  available; `04` applies equally to local and hosted deployments.

## 4. Realtime & Data Layer (reuses `06`'s contract, different plumbing)

- Same REST endpoints and all three authenticated SSE stream shapes
  (per-session, per-graph, per-org — `06` §4) as web. Flutter has no native
  `EventSource`; it needs a package or a manual `http` streamed-response parser
  (§6.1 — implementation spike at the start of mobile v2).
- Push notifications (§2.1) are the one data-layer piece with no web
  equivalent — everything else in the data layer is identical to `06`
  §5's approach, just via Flutter's HTTP/state-management stack
  instead of `fetch`/a Vue data-fetching layer (e.g. TanStack Query).
- No client-side business logic beyond optimistic UI, same principle
  as web (`06` §5) — strictly truer here, since mobile explicitly
  isn't meant to carry engine logic at all (§1).

## 5. Local-First Mode, In More Detail (desktop only)

### 5.1 How the desktop app gets a local engine running
Two paths, not mutually exclusive:
- **Bundled binary**: the desktop app ships the `genesisd` binary
  (same Go binary as any self-hosted deployment, `02` §1) and manages
  its lifecycle (start on app launch, stop on quit) — true "it just
  works," no separate install step.
- **Bring your own instance**: the app can also point at any
  already-running `genesisd` (local or remote) via a connection
  settings screen — this is also how desktop acts as a thin client
  against a hosted or team-shared instance, same codepath as "local,"
  just a different `baseUrl`.

### 5.2 What local-first actually buys the user
Fully offline operation: no hosted dependency, no network required,
data stays in the user's own `genesis-home/` directory (`03` §1) on
their machine. This matters most for the adapters-only v1→v2 story —
a user driving Claude Code or Codex through Genesis entirely offline
(aside from whatever the adapted CLI tool itself needs network for)
is a real, differentiated use case worth designing for deliberately,
not a side effect.

## 6. Deferred Flutter implementation checks (not user decisions)

1. **SSE client approach (v2 spike):** compare a maintained package with a
   streamed-response parser for reconnection, cookie auth, and cancellation.
   Flutter must support the three authenticated stream shapes in `06` §4.
2. **Bundled-binary packaging (v3 gate):** prove lifecycle, signing, upgrades,
   and data-directory permissions for each supported desktop OS before
   shipping local-engine mode. This does not block v1 or mobile v2.
3. **Push trigger scope — resolved for v2:** approval-created, task failure,
   budget threshold, and worker error use one notification dispatcher. The
   dispatch path must resolve each recipient's account and active org
   membership; notifications carry no sensitive task contents. Per-user
   category preferences may follow after initial delivery works.
