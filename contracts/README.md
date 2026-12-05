# Shared contracts

This directory contains versioned contracts shared by the monorepo components. `engine.openapi.json` is the current draft for UI-to-engine task-graph definition, run, and run-history operations. Update the contract and the engine's handler tests together; the UI should consume this spec rather than duplicate request/response shapes.

The spec is intentionally scoped: it does not claim to describe the full account, identity, vault, or task-run APIs. The run endpoint only exists once an operator explicitly configures a local worker adapter: that adapter is a trusted subprocess, not a security sandbox, and shares the engine OS user's filesystem/network access — never expose it to untrusted or multi-tenant workloads. Demo mode always forbids runs regardless of adapter configuration. Run history stores unredacted step outputs, is retained up to the latest 100 records per organization, and returns at most 20 per graph request; a run left `running` by a crashed or restarted engine process is reclaimed as `failed` the next time its graph's run or history endpoint is called. The run/history contract is still draft and may change before a stable version.

No engine-to-vault API is defined until its service authentication, scoped secret-use semantics, and audit contract are designed and reviewed. Never put credentials or secret values in a shared contract.
