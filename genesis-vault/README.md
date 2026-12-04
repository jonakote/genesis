# genesis-vault

Target home for secret lifecycle and secret-at-rest controls: encryption, key-provider integration, scoped access policy, rotation/revocation, and vault audit. The vault is separate from the engine's workflow state and from every UI client.

## Build-only scaffold status

This component has its own Go module and build-only CLI scaffold. Build and test it alone with:

```sh
go test ./...
go build ./cmd/genesis-vault
go vet ./...
```

`genesis-vault --version` identifies the scaffold. Running it without `--version` exits with an explicit “not implemented” error; it does not listen on a port, store credentials, or expose an API. Do not add raw secrets to this directory, engine configuration, the UI, test fixtures, or Compose. Design and review the authenticated engine-to-vault contract, key-provider controls, tenant scoping, and audit behavior before implementing secret use. The UI must never receive secret values.
