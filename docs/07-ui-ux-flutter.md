# Genesis — Flutter UI/UX v0.1 (Draft) — Mobile (v2) + Desktop (v3)

> Status: **Planning only — no code yet.** Builds on `01` decision #6
> (one shared Flutter codebase, adaptive layouts, both pure thin
> clients of the Go engine API) and §4.6 (mobile = monitor+approve+
> chat; desktop = full control-plane parity + local-first, meaning
> desktop can **run the engine itself**, not just point at a remote
> one). Sequenced after `06-ui-ux-web.md` deliberately — the engine
> API, SSE event shapes, and screen information architecture are
> already proven against a real client there; this doc reuses that
> contract rather than re-deriving it.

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
- When running local-first, the single-org-auto-resolve login flow
  (`06` §1) still applies — a local instance is just an org of one,
  not a different UI mode.

## 4. Realtime & Data Layer (reuses `06`'s contract, different plumbing)

- Same REST endpoints, same two SSE stream shapes (per-session,
  per-graph — `06` §4) as web. Flutter has no native `EventSource`;
  needs a package or a manual `http` streamed-response parser for SSE
  (§6.1 — not evaluated yet).
- Push notifications (§2.1) are the one data-layer piece with no web
  equivalent — everything else in the data layer is identical to `06`
  §5's approach, just via Flutter's HTTP/state-management stack
  instead of `fetch`/React Query.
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

## 6. Open Questions From This Pass

1. **SSE client approach in Flutter isn't chosen** — a package
   (e.g. a maintained SSE client) vs. manually parsing `http`'s
   streamed response body. Needs a quick spike once Flutter work
   actually starts; not a design-level decision, just unresolved.
2. **Bundled-binary packaging per platform** (§5.1) — how the Go
   `genesisd` binary actually gets bundled into a Flutter desktop
   build (Windows/macOS/Linux each have different bundling
   conventions) isn't worked out; this is real packaging-pipeline
   work, not a UI/UX question, but it blocks §5.1 shipping as
   described.
3. ~~**Push notification hook's exact trigger scope**~~ (§2.1) —
   **resolved: fire for anything important, not just approvals.**
   Trigger set: `human_approval` node created, a task node entering
   `failed` status, a budget threshold crossed (e.g. 80%/100% of
   ceiling), and a worker entering `error` status. All four route
   through the same `hooks`-mechanism push-notification action type
   (§2.1) — no separate code path per trigger. Per-user notification
   preferences (mute a category) are a natural Settings-screen
   addition once this ships, not required for the first version.
