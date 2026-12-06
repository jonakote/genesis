# Genesis — Roadmap v0.1 (Draft)

> Status: M0 per-org storage foundation is implemented and verified. M1 now has
> an implementation-ready account/org/security scope in `04`: one account per
> user per deployment, password + explicitly linked OIDC, multiple org
> memberships, user-created orgs, and owner/admin/member access. M1 implementation
> is in progress; the local identity/auth baseline includes password accounts and
> sessions plus allowlisted OIDC login/linking. Credential persistence and hosted
> production remain gated; completing M0/M1 does not imply deployment readiness.

## 1. The Three Phases, Restated

- **v1 — adapters-only engine + Vue + TypeScript web UI.** No native agent. Every
  worker is a CLI/ACP subprocess or a human. Proves the org chart,
  task graph, governance layer, files+SQLite storage, and `.gnx` archive all
  work end to end. Linear graphs land in M3; M7 adds branching/parallel
  flows, Conductor/spec stages, and workflow fan-out/judge stages. Ad-hoc
  subagent-like work is represented as child work items/sessions, not a
  separate runtime primitive.
- **v2 — native agent runtime + ACP server + Flutter mobile.** Genesis
  gets its own first-party agent loop (`02` §5), can expose it over
  ACP, and ships a monitor/approve/chat mobile client.
- **v3 — Flutter desktop + local-first mode.** Full control-plane
  parity with web, on a desktop build sharing the mobile codebase,
  with an offline/local-first operating mode.

## 2. v1 Milestones (in build/dependency order)

### M0 — Storage + skeleton binary
The one thing everything else sits on. Per-org directory layout (`03`
§1), `state.db` migration runner (lazy, per-org — `03` §2.2), the
ported `atomic_write_text` primitive + drift-check (`02` §1a, `03`
§5.2's refuse-and-surface rule). Output: a `genesisd` binary that can
create an org directory and pass a round-trip read/write test on every
table and file type in `03`'s schema. No API, no UI yet — this is the
foundation everything else is graded against.

**M0 acceptance gate:**
- Fresh org creation and migration from an empty database; reopening the
  org and rerunning migrations is idempotent.
- CRUD/constraint/foreign-key coverage for every v1 table, plus verified
  FTS5 create/query behavior and transaction rollback on migration error.
- File read/write round trips for each planned file type; atomic-write
  tests cover permissions, replacement, and interrupted-write behavior.
  Drift detection refuses a stale write and preserves the recovery backup.
- Two org stores remain isolated even when test fixtures reuse record
  IDs; no store method can access another org's directory/database.
- Corrupt-database handling quarantines the damaged DB without crossing
  org boundaries or silently accepting partial data.
- Credential persistence is not implemented until the envelope described
  in `03` §3.6 has passing tests for key-provider access, rotation,
  backup/restore, and key loss/recovery. M0 may establish interfaces, but
  must not introduce plaintext-at-rest storage as a temporary shortcut.

**Current implementation progress:** M0's non-credential storage foundation
is implemented. `genesisd init-org` creates the private org layout and
applies contiguous embedded SQLite migrations. Tests cover idempotent reopen,
transactional rollback, CRUD/constraints/foreign keys for every v1 table,
message/audit FTS search and trigger updates, org isolation, and corrupt-DB
quarantine. Atomic file replacement covers new-file/secret permissions,
mode preservation, replacement, and failure-before-rename safety. Unencrypted
planned files (memory, skills and subfiles, specs, steering, config, and an
archive fixture) have round-trip coverage. Memory reads are strict UTF-8;
writes use version drift detection, conflict backups, private sidecar locks,
validation, and path/symlink protections. The built binary was smoke-tested
for fresh org creation and idempotent reopen on Linux.

Credential persistence has no implementation. Do not add an engine-side
`credentials/` path: secret values and ciphertext belong to the planned
`genesis-vault` component, while engine state may hold opaque references only.
The authenticated engine-to-vault contract, scoped-use flow, key-provider
selection, rotation, backup/restore, and key-loss/recovery gates in `03` §3.6
must be designed and verified before any secret use is enabled. Multi-process
and crash/durability validation on the chosen hosted POSIX platform remains an
M11 release-hardening gate, not a claim established by this local M0 verification.

### M1 — Deployment identity, authentication, orgs, and authorization
M1 builds the account boundary required by `04` before any org API is exposed.
Add a deployment-root `identity.db` with versioned migrations, private
permissions, accounts, password credentials, external `(issuer, subject)`
identities, sessions, org registry, memberships, and invitations. Keep each
org's existing `state.db` and files independent; do not copy users or
memberships into tenant DBs. Implement password auth, allowlisted OIDC
Authorization Code + PKCE, explicit authenticated account linking, session
rotation/revocation, owner/admin/member checks, bootstrap, invite acceptance,
org creation, and verified-email registration behind a mailer interface.
OIDC provider secrets are deployment secret configuration, not `identity.db`.

Self-host bootstrap creates the initial owner and org. Users may create more
orgs; a user may join any org that invites them. Add a minimal usable web
account/org shell in M1 (login, registration, invitations, org list/switch,
create org); M4 adds the full Vue + TypeScript navigation/dashboard. Hosted public signup
and invitations remain disabled until a delivery provider is configured and
abuse controls are verified; local development uses a test mailer, while
self-host operators may use the explicit CLI invitation/recovery path in `04`.

**M1 acceptance gate:**
- Identity migrations/bootstrap are idempotent and recoverable; passwords are
  Argon2id PHC hashes, session/invitation/recovery tokens are random and
  hashed at rest, and `identity.db`/sidecars have verified private modes.
- Password lifecycle and OIDC login/linking pass positive tests and reject
  invalid signature/issuer/audience/state/nonce, expired/replayed callbacks,
  email-only account linking, and untrusted discovery endpoints. Use a
  disposable local OIDC test provider; no production issuer is required.
- A user creates an org, accepts invitation to a second, switches between
  orgs, and is denied access to an unjoined org. Owner/admin/member roles are
  tested; revocation affects new requests and existing SSE streams.
- Every org-scoped API, SSE, file/archive, and background-worker action
  authorizes membership before opening the org store. Cross-org ID guessing,
  path traversal, role escalation, CSRF, cookie flags, and account/email
  enumeration receive regression tests.
- No password, session token, recovery/invite token, or OIDC client secret
  is logged or stored in plaintext. Test reset/invite expiry and single use.
- Partial filesystem/registry failures during org creation recover safely;
  no half-created org becomes writable. Store only org-local domain records
  in `state.db`; the identity boundary is deployment-wide.

M1 completion unblocks M2's adapter registry and M4's protected web surfaces;
it does not authorize hosted worker execution. Hosted service launch additionally
requires M9 credential-boundary tests, M11 recovery/abuse/platform gates, and
configured production OIDC/email settings.

### M2 — `WorkerAdapter` + one real CLI adapter end-to-end
Build the interface (`03` §4) and **one** concrete adapter — CLI,
Claude Code via subprocess (resolved §6.1). Local verification on this
machine: `claude --version` reports `2.1.335`; `claude --help` exposes
`-p`, stream-JSON input/output, partial-message streaming, `--resume`,
`--max-budget-usd`, explicit tool allowlists, and permission modes. The
[official CLI reference](https://code.claude.com/docs/en/cli-reference)
and [headless-use guide](https://code.claude.com/docs/en/headless) confirm
that print mode exits after a run, supports real-time stream-JSON input
and newline-delimited stream-JSON output, and can resume a session by ID.
Therefore the v1 adapter should use a **process-per-turn** design: send
one user turn to `claude -p`, persist the returned session ID, and invoke
`claude -p --resume <id>` for the next turn; stream events for that turn
and terminate the subprocess on cancellation. Do not make `WorkerAdapter`
depend on one permanently live CLI process.

**Pre-implementation compatibility test remains required** against the
minimum supported CLI version: verify the exact stream-JSON input schema,
turn completion/final-result event ordering, resume with Genesis's
controlled working directory, non-zero exits, cancellation and child
process cleanup, auth detection without reading/scraping the user's CLI
credential store, per-org config/state isolation, and whether agent tool
children can read API credentials from the environment. If they can, do
not inject Genesis-managed credentials; require user-managed local auth or
provide an isolated proxy/sandbox before hosted use. Verify tool-permission
behavior. `-p` skips the workspace trust dialog and per-server approval,
and may execute project-configured hooks/MCP unless auto-discovery is
disabled. The adapter must use `--bare` or an equally restrictive,
verified config policy; never silently run unreviewed project hooks or MCP
servers. Tests must use a disposable trusted directory and an explicit
minimal tool allowlist (or no tools). Treat CLI-reported cost
caps as estimates, not a hard billing guarantee; Genesis's own budget
policy is the control-plane limit. No model invocation was run while
planning because it could incur user billing; only local version/help
and public docs were inspected. The adapter must declare its tested CLI
version range and fail clearly for unsupported versions.

**Current compatibility gate (2026-12-03):** Claude Code 2.1.335 is installed.
One text-only print-mode probe ran from a disposable scratch directory with
`--restricted`, `--tools ""`, `--permission-prompts none`,
`--no-session-persistence`, and a low estimated budget cap. The CLI exited
before a model response because the organization has disabled Claude
subscription access and requires an Anthropic API key or administrator
approval. No API key was supplied or read, and no agent tools ran. Stream
parsing, resume, permission behavior, and process cancellation therefore
remain unverified. Keep adapter launches disabled until the operator enables
an approved auth path and the remaining compatibility checks pass.

Prove the whole pipe:
`Start`→`Send`→`Stream` events→`Stop`, persisted to `sessions`/
`messages` (`03` §2.1). If the spike contradicts these documented
semantics, revise `WorkerAdapter` before M2 production work. Claude Code
is the first adapter proof; add a second CLI later to validate portability.

### M3 — Task graph service (linear only)
`task_graphs`/`task_nodes` CRUD + execution for the simplest case:
a linear sequence of `tool_call` nodes, no branching, no Conductor, no
spec mode yet. Enough to run "do step 1, then step 2" through the one
adapter from M2.

**Current implementation status:** Organization-scoped graph CRUD and a web
editor for ordered `tool_call` instruction nodes are implemented. Appending a
node makes it depend on the preceding node, which keeps definitions linear. A
bounded authenticated run endpoint persists each run before execution, captures
bounded partial/final outputs and sanitized status, and exposes an authorized
history endpoint (latest 100 org-wide records retained; latest 20 are returned
per graph request). A real, operator-opt-in command adapter runs one trusted
local executable per step with JSON stdin/stdout and a minimal environment, but
it is **not a sandbox**: it shares the engine process's OS-user filesystem and
network permissions, so it must not serve untrusted or multi-tenant workloads.
Outputs are unredacted, persisted per org, and visible to org members; workers
must not emit secrets. The adapter is unconfigured by default. Normal `genesisd` returns 503 without
an executor, and demo mode unconditionally rejects runs (403). A run left
`running` by a crashed or killed engine process is reclaimed as `failed` the
next time a later process serves that graph's run or history endpoint.
Retries, live progress, richer audit events, and production-grade worker
isolation remain future work.

### M4 — Minimal web UI
Login, worker list, start a session with the CLI adapter, watch a
linear task graph run, see messages stream in. The initial CLI-worker
flow is **self-host/local-development only**. Do not enable hosted
multi-tenant worker execution until M9's per-org provider proxy/auth
isolation is implemented and the M2 tool-child credential exposure test
passes; the hosted admin UI may be developed earlier without enabling
worker launches. This is the first point a local human can use Genesis
for something real, even in a narrow slice — intentionally prioritized
over adding more backend node types first.

### M5 — Second adapter type: ACP
Now that CLI adapter + task graph + UI have all been proven against
each other, add the ACP adapter (`03` §4.2, `coder/acp-go-sdk`). This
is where "adapter-agnostic" actually gets tested for the first time —
if M5 requires touching task-graph or UI code to support it, the
`WorkerAdapter` interface from M2 wasn’t abstracted correctly and needs
fixing before adding more adapter types.

### M6 — Human adapter + approval gates
Human-in-the-loop workers (`03` §4.3) and the policy engine's
approval-gate mechanism (`01` §4.3) — needed before Conductor mode
(M7) and the archive import-review flow (`05` §5.1) can use
`human_approval` nodes for real. Add the third authenticated per-org SSE
stream (`06` §4) for approvals inbox updates; enforce active membership on
connect, reconnect, and event delivery, and close it on revocation.

### M7 — Workflow expansion, Conductor, and spec mode
Extend M3's linear executor with branching/parallel dependencies, checkpoints,
conditional execution, retry/replay rules, and workflow-level fan-out/judge
stages. Add Conductor goal decomposition with acceptance-criteria checks and
spec mode with requirements→design→tasks living documents. Represent
subagent-style parallel research as explicit child work items/sessions in the
graph; do not add a second runtime primitive. Built after M2–M6 because these
features depend on task graphs, adapters, and approval gates. M7 acceptance
covers graph validation, cycles, cancellation, partial failure/retry, replay
safety, and observable/audited human approvals.

### M8 — Hooks, budgets, scheduler
Event-triggered graph advances, cost ceilings, and the cron-equivalent
(`01` §4.1, `03`'s `hooks`/`budgets` tables). Lower-risk, mostly CRUD
+ a ticker loop — intentionally scheduled late since nothing earlier
depends on them.

### M9 — Model provider registry + proxy mode
**Scoped explicitly for an adapters-only world**, which is a real
clarification worth stating plainly: with no native runtime calling
models directly in v1, the provider registry's v1 job is (a) a
centralized credential/model-alias store that adapter configs
reference (`03` §3.6 — a CLI adapter's config says `model_alias: fav`,
not a hardcoded key) and (b) the OpenAI-compatible proxy mode (Hermes
`hermes proxy` pattern) so an external CLI tool can point at
Genesis-managed credentials without Genesis running the inference
loop itself. The *full* Hermes-parity provider catalog (every API-key
and OAuth-device-code provider) is still a v1 target per `01` §4.2 —
not yet feeding a native agent loop. The proxy must issue task-scoped,
short-lived auth handles (not reusable provider keys) to adapter processes,
apply org/model/budget policy server-side, and avoid exposing provider
credentials to tool children. If the selected CLI cannot use this safely,
hosted worker launch stays disabled until a sandboxed credential boundary
is demonstrated.

### M10 — Archive export/import
The `.gnx` format in full (`05`): export, import with the Import
Review graph (`05` §5.1), the secrets policy enforced by construction.
Scheduled last among "core" milestones because it depends on every
entity type (`03`'s full schema) already existing and being stable —
building the exporter against a schema still in flux earlier would
mean rewriting it repeatedly.

### M11 — Hardening pass
Run multi-tenant load tests on the **single-node hosted v1 topology**
(`02` §1a/§8): one active `genesisd` instance, local POSIX org storage,
vertical scaling only. Exercise WAL read/write/checkpoint behavior,
locking, atomic replacement, fsync and crash recovery on the chosen
platform; run backup/restore isolation tests under concurrent org
activity; test archive size/ratio/entry/record boundaries and journal
recovery; exercise audit-log FTS5 search and budget enforcement; execute
scheduled instance recovery cadence, identity-snapshot protection, and exact-
instance restore without cross-org loss. Exercise the self-host/hosted account
recovery runbook, registration abuse controls, and OIDC/email operational
configuration. Do not test or advertise shared-NFS/SMB WAL or active-active
multi-host access as supported: SQLite documents that WAL requires all
processes on the same host and does not work over a network filesystem
([WAL](https://sqlite.org/wal.html), [network use](https://sqlite.org/useovernet.html)).
Horizontal/HA scaling requires a separate design or client-server store.

## 3. v2 Scope (native runtime + ACP server + mobile)

- Native agent runtime (`02` §5): first-party tool-calling loop, its
  own memory/skills store, session branch/resume semantics — built to
  the same `WorkerAdapter` interface, no special treatment.
- Genesis as ACP **server** (`02` §4.2 bullet 2) — only possible once
  the native runtime exists to expose.
- MCP client support for the native runtime (deferred explicitly in
  `03` §4.4, since v1's CLI/ACP adapters bring their own MCP config).
- Mobile app (Flutter): monitor, approve, chat — not full control
  plane (`01` §4.6); per-user push notifications use the M8 hook/event
  infrastructure with membership-scoped recipients (`07` §2.1).
- Implement and evaluate v2 context assembly, compaction, knowledge
  promotion, and retrieval controls against `09`; no automatic shared
  learning or quality claim without approval/evaluation.
- Revisit the model provider registry's role now that a native runtime
  actually calls models directly — M9's "proxy + adapter config" scope
  expands to "the runtime's own model resolution."

## 4. v3 Scope (desktop + local-first)

- Desktop app (Flutter): full control-plane parity with web, sharing
  the mobile codebase with adaptive layouts (`01` decision #6).
- Local-first mode: desktop app can run against a local `genesisd`
  instance with no hosted dependency, for fully offline/self-contained
  use.

## 5. What This Roadmap Deliberately Doesn't Decide

- Calendar dates / time estimates — this is a dependency-ordered
  milestone list, not a schedule. Estimating effort per milestone is
  a separate exercise once real engineering starts.
- Team size / who builds what — out of scope for a solo-founder
  planning doc at this stage.

## 6. Open Questions From This Pass

1. ~~**M2's "one real CLI adapter" choice isn't made**~~ — **resolved:
   Claude Code.** M2 proves the `WorkerAdapter` interface against the
   Claude Code CLI specifically; Codex (or any other CLI agent) comes
   later as the second CLI-type adapter, validating the interface a
   second time rather than being the first proof.
2. ~~**M9's Hermes-parity provider catalog scope for v1 may be
   over-built**~~ — **resolved: full catalog, not a reduced subset.**
   M9 ships every provider class from `01` §4.2 (API-key and
   OAuth-device-code providers alike) *and* the custom-endpoint path,
   together, not one instead of the other. The earlier framing ("ship
   a smaller subset, fill in the rest opportunistically") is rejected
   — Hermes-parity breadth is a stated v1 target, not a nice-to-have
   to cut under time pressure.
