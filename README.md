# Genesis

A model-agnostic, agent-agnostic multi-agent orchestration engine with a
synced knowledge layer and a portable data archive — combining the agent
management/governance model of **Paperclip**, the spec-driven planning
discipline of **Kiro**, the durable runtime substrate of **Hermes**
(studied, not depended on), and the cross-session coordination model of
**Kiro Crew** (Conductor mode, Bots, Subagents, Workflows) into one
engine, exposed through a web UI (Vue + TypeScript) first, then mobile and desktop
(Flutter).

**Status:** M0 per-org storage foundation is implemented and verified on the
current Linux host. The M1 product model is now explicit: one deployment-wide
account per user, membership across organizations, and self-service org creation.
Local M1 identity/auth foundations include password sign-in, sessions, and
allowlisted OIDC login/linking. Task-graph definitions and ordered steps have
organization-scoped CRUD. The authenticated run API is bounded to linear
`tool_call` plans and only executes through an internal executor seam;
normal `genesisd` configures none (503), demo mode rejects runs (403), and
results are ephemeral rather than persisted. No public or remote executor
configuration and no real worker adapter are wired.
The M1 exit criteria and deployment-readiness gates are not yet fully verified;
credential persistence remains gated on key-provider controls. See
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
6. [`docs/06-ui-ux-web.md`](docs/06-ui-ux-web.md) — Vue + TypeScript information
   architecture, org switching, auth screens, roadmap screens, SSE contract.
7. [`docs/07-ui-ux-flutter.md`](docs/07-ui-ux-flutter.md) — Flutter mobile
   and desktop phases and local-engine constraints.
8. [`docs/08-roadmap.md`](docs/08-roadmap.md) — dependency-ordered M0–M11
   implementation plan and v1/v2/v3 gates.
9. [`docs/09-context-efficiency-and-learning.md`](docs/09-context-efficiency-and-learning.md)
   — context optimization and governed knowledge learning, distinguishing
   external-adapter behavior from future native-runtime scope.

## Monorepo components

This repository is a monorepo with separately buildable component modules:

- [`genesis-ui/`](genesis-ui/README.md) — standalone Go UI server plus embedded web assets; no direct database or vault access.
- [`genesis-engine/`](genesis-engine/README.md) — independent Go API, identity, organization data, and orchestration module.
- [`genesis-vault/`](genesis-vault/README.md) — independent Go build scaffold; secret-service behavior is deliberately not implemented.
- [`contracts/`](contracts/README.md) — shared, versioned API contracts.

Each component has its own `go.mod`, build/test commands, and Docker build context where it is runnable. Use `make verify` to build and test all three modules. The Compose demo builds the UI and engine as separate images; it does not start Vault.

## Run locally with Docker

```sh
docker compose up --build -d
```

Open <http://127.0.0.1:8080>. Compose builds and runs separate UI and engine containers: the UI listens on loopback port `8080` and proxies only engine API/OIDC callback paths to the engine on loopback port `8081`. Both ports are loopback-only; the engine runs explicit local demo mode and stores data in the persistent `genesis-demo-data` volume. It seeds a disposable preview account so you can create organizations and generate invitation links without signing in. Invitation email is disabled; the local preview reveals a share token.

The demo UI saves real task-graph definitions and ordered step instructions to the selected organization. It also displays read-only run history for graphs, if present; the demo blocks new workflow runs (403 regardless of adapter configuration), so no agent is called and no project files are modified. The UI does not start runs. Outside the demo, an operator can opt into task execution with `genesisd serve --worker-adapter-cmd /abs/path/to/adapter`: the engine runs that executable as a subprocess per step (JSON invocation on stdin, stdout as output), with no inherited process environment or credentials injected by the engine. **This is not a security sandbox**: the command runs as the engine OS user and retains that user's filesystem and network access. Only use a trusted local executable; do not expose it to untrusted or multi-tenant workloads. Completed/failed run records and bounded step outputs are persisted in the organization database (latest 100 retained; the API returns at most 20 per graph). A run left `running` by a crashed or restarted engine process is reclaimed as `failed` the next time its graph's run or history endpoint is served. Outputs are not redacted and can be read by authorized organization members, so workers must never emit credentials or secrets. Other sample screens for agents, sessions, approvals, knowledge, budgets, audit, and archives remain synthetic and are not connected to server APIs. No remote provider configuration is included in the Compose demo.

Auth bypass is limited to this explicit preview mode. The normal `genesisd serve` command keeps authentication enabled, and `--demo-mode` refuses to start unless insecure HTTP is explicitly enabled on a loopback address. Stop the preview with `docker compose down`; the dedicated data volume remains. OIDC stays disabled unless an operator configures it separately for a non-demo deployment. See `docs/04-platform-identity-and-access-control.md` for the provider format.

The docs are an implementation specification baseline, not proof that every
technical assumption is validated. Remaining implementation checks are
assigned to the milestone they gate; they do not block unrelated work. Review
`08` and the owning document before each milestone.
