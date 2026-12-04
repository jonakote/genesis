# genesis-engine

Genesis's Go API and orchestration service: deployment identity, organization authorization, org-scoped storage, workflows, adapters, policy, and audit. The engine is the only component that evaluates user/org authorization for workflow operations. It must not read the vault's storage directly; secret use will go through a separately versioned, authenticated engine-to-vault contract.

## Build and boundaries

This directory is the independent Go module for the Genesis engine: `go.mod`, `cmd/genesisd/`, `internal/`, and its Docker build context live here. Build and test it alone with:

```sh
go test ./...
go build ./cmd/genesisd
go vet ./...
docker build -t genesis-engine:local .
```

The engine serves APIs only; UI assets and the UI server are owned by `genesis-ui/`. The engine is the only component that evaluates user/org authorization for workflow operations. It must not read vault storage directly; secret use remains disabled until a separately versioned, authenticated engine-to-vault contract is designed and reviewed.

The default `genesisd serve` path configures no task executor. An operator may explicitly opt into a trusted local command with `--worker-adapter-cmd /abs/path`; the listener must remain loopback-only and demo mode cannot be combined with the adapter. This subprocess is **not a sandbox** and shares the engine user's filesystem/network privileges, so never use it for untrusted or multi-tenant workloads. Task-graph runs are persisted before execution; status and bounded outputs are recorded in the org database, with the latest 100 completed/failed records retained. Authenticated active org members can fetch the latest 20 records per graph. Outputs are not redacted and are visible to authorized org members: do not emit credentials or other secrets. This run history is not a session transcript or complete audit log; task-node state, retries, live progress, crash recovery, and production-grade worker isolation are not implemented. Demo mode still rejects runs unconditionally.

See [`../contracts/engine.openapi.json`](../contracts/engine.openapi.json) for the current UI-facing task-graph definition API subset and [`../docs/02-architecture.md`](../docs/02-architecture.md) for component boundaries.
