# Shared contracts

This directory contains versioned contracts shared by the monorepo components. `engine.openapi.json` is the current draft for UI-to-engine task-graph definition operations. Update the contract and the engine's handler tests together; the UI should consume this spec rather than duplicate request/response shapes.

The spec is intentionally scoped: it does not claim to describe the full account, identity, vault, or task-run APIs. Authenticated task-graph run and history handlers now exist, but remain experimental and are omitted from the shared contract: the executor is opt-in, the local command adapter is not a sandbox, demo mode forbids runs, and history stores unredacted outputs. Do not build client dependencies on these routes until worker isolation, output handling, pagination/retention, and a stable response contract are reviewed.

No engine-to-vault API is defined until its service authentication, scoped secret-use semantics, and audit contract are designed and reviewed. Never put credentials or secret values in a shared contract.
