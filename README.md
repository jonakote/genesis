# Genesis

A model-agnostic, agent-agnostic multi-agent orchestration engine with a
synced knowledge layer and a portable data archive — combining the agent
management/governance model of **Paperclip**, the spec-driven planning
discipline of **Kiro**, the durable runtime substrate of **Hermes**
(studied, not depended on), and the cross-session coordination model of
**Kiro Crew** (Conductor mode, Bots, Subagents, Workflows) into one
engine, exposed through a web UI (React) first, then mobile and desktop
(Flutter).

**Status:** Planning phase. No code yet — see `docs/`.

## Start here

- [`docs/01-vision-and-high-level-plan.md`](docs/01-vision-and-high-level-plan.md)
  — vision, concepts, feature set, Decisions Log (hosting, stack, org
  model, Hermes independence, UI stack).
- [`docs/02-architecture.md`](docs/02-architecture.md) — Go service
  decomposition, the files+SQLite hybrid storage design, the
  model-provider registry (custom endpoints + full Hermes-parity
  provider catalog), the CLI/ACP adapter contract, v1's adapters-only
  scope, and all open architecture questions resolved.
- [`docs/03-data-model.md`](docs/03-data-model.md) — the concrete
  per-org directory layout, the full SQLite schema, memory/skill/spec
  file formats, and the `WorkerAdapter` Go interface.
- [`docs/05-archive-format-spec.md`](docs/05-archive-format-spec.md)
  — the `.gnx` container format: manifest, secrets policy, partial
  export/import, additive-not-overwriting import semantics.
- [`docs/08-roadmap.md`](docs/08-roadmap.md) — phased v1/v2/v3 scope
  and v1's dependency-ordered build milestones (M0-M11).
- [`docs/06-ui-ux-web.md`](docs/06-ui-ux-web.md) — React information
  architecture, screens mapped to roadmap milestones, SSE event
  payload shapes.

Further design docs (`07-ui-ux-flutter.md`) will be added to `docs/`
as each area gets planned in detail — see `06-ui-ux-web.md` §6 for
what's next.
