# genesis-ui

Target home for Genesis web, mobile, and desktop clients. UI clients call versioned engine APIs described in `../contracts/` (the current OpenAPI draft covers only task-graph definitions); they must not connect directly to engine databases or vault storage and must never hold provider secrets.

## Build and boundaries

This is an independent Go module. Its web source/assets live under `internal/server/web/` and are embedded in the UI binary; the UI component contains no engine database code. The server serves the assets and proxies only `/api` and `/auth/oidc/` paths to a configured engine origin, preserving the browser-visible Host and Origin so engine CSRF checks remain effective. Build/test it alone with:

```sh
go test ./...
go build ./cmd/genesis-ui
go vet ./...
docker build -t genesis-ui:local .
```

The demo UI listens on `127.0.0.1:8080`; its engine API is separately bound to `127.0.0.1:8081`. The product specification's Vue + TypeScript web client and Flutter clients remain future work.

The workflow-run control remains disabled in the demo. UI changes should be verified against the OpenAPI contract and must not imply that the engine can execute agent work in demo mode.
