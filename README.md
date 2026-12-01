# Genesis

A model-agnostic, agent-agnostic multi-agent orchestration engine with a
synced knowledge layer and a portable data archive — combining the agent
management/governance model of **Paperclip**, the spec-driven planning
discipline of **Kiro**, the durable runtime substrate of **Hermes**
(studied, not depended on), and the cross-session coordination model of
**Kiro Crew** (Conductor mode, Bots, Subagents, Workflows) into one
engine, exposed through a web UI (React) first, then mobile and desktop
(Flutter).

**Status:** M0 per-org storage foundation is implemented and verified on the
current Linux host. The M1 product model is now explicit: one deployment-wide
account per user, membership across organizations, self-service org creation,
password sign-in, and account-linked OIDC. M1 identity/auth implementation is
next; credential persistence remains gated on key-provider controls. See
`docs/08-roadmap.md` for implementation order and release gates. This is not a
production-readiness claim.

## Start here

1. [`docs/01-vision-and-high-level-plan.md`](docs/01-vision-and-high-level-plan.md)
   — product scope, phase boundaries, and resolved decisions.
2. [`docs/02-architecture.md`](docs/02-architecture.md) — service boundaries,
   hybrid per-org storage plus deployment-wide identity store, worker adapters,
   topology, backup/recovery constraints.
3. [`docs/03-data-model.md`](docs/03-data-model.md) — org-local schema/files,
   identity-store boundary, credential envelope, and adapter interface.
4. [`docs/04-platform-identity-and-access-control.md`](docs/04-platform-identity-and-access-control.md)
   — account lifecycle, password/OIDC authentication, membership/RBAC,
   sessions, and M1 security acceptance criteria.
5. [`docs/05-archive-format-spec.md`](docs/05-archive-format-spec.md)
   — portable `.gnx` scope, import/export rules, and explicit exclusion of
   identity credentials and instance recovery state.
6. [`docs/06-ui-ux-web.md`](docs/06-ui-ux-web.md) — React information
   architecture, org switching, auth screens, roadmap screens, SSE contract.
7. [`docs/07-ui-ux-flutter.md`](docs/07-ui-ux-flutter.md) — Flutter mobile
   and desktop phases and local-engine constraints.
8. [`docs/08-roadmap.md`](docs/08-roadmap.md) — dependency-ordered M0–M11
   implementation plan and v1/v2/v3 gates.
9. [`docs/09-context-efficiency-and-learning.md`](docs/09-context-efficiency-and-learning.md)
   — context optimization and governed knowledge learning, distinguishing
   external-adapter behavior from future native-runtime scope.

The docs are an implementation specification baseline, not proof that every
technical assumption is validated. Remaining implementation checks are
assigned to the milestone they gate; they do not block unrelated work. Review
`08` and the owning document before each milestone.
