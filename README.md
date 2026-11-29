# Genesis

A model-agnostic, agent-agnostic multi-agent orchestration engine with a
synced knowledge layer and a portable data archive — combining the agent
management/governance model of **Paperclip**, the spec-driven planning
discipline of **Kiro**, the durable runtime substrate of **Hermes**, and
the crew/flow execution model of **CrewAI** into one engine, exposed
through a web UI first, then mobile and desktop.

**Status:** Planning phase. No code yet — see `docs/`.

## Start here

- [`docs/01-vision-and-high-level-plan.md`](docs/01-vision-and-high-level-plan.md)
  — vision, concepts, feature set, Decisions Log (hosting, stack, org
  model, Hermes independence, UI stack).
- [`docs/02-architecture.md`](docs/02-architecture.md) — Go service
  decomposition, data model sketch, the model-provider registry
  (custom endpoints + full Hermes-parity provider catalog), the
  CLI/ACP/MCP adapter contract, and open architecture questions.

Further design docs (data model, native runtime, archive spec, UI/UX)
will be added to `docs/` as each area gets planned in detail — see §10
of the architecture doc for the list.
