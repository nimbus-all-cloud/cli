# Nimbus CLI (`github.com/nimbus-all-cloud/cli`)

Standalone CLI and ephemeral test runner for Nimbus, consuming public packages from [`github.com/nimbus-all-cloud/emulator`](https://github.com/nimbus-all-cloud/emulator).

## Quick Start

```bash
# If github.com/nimbus-all-cloud/* repositories are private:
export GOPRIVATE=github.com/nimbus-all-cloud/*

make verify     # fmt-check + go vet + go test + build
make build      # builds ./nimbus
make install    # installs into $(go env GOPATH)/bin
```

## Container / CI Access (Private Org Repos)

Because `github.com/nimbus-all-cloud/emulator` is a private repository, CI runs and external builds need read access to `github.com/nimbus-all-cloud/*`:

- Configure a `NIMBUS_ORG_TOKEN` repository/org secret (read-only `contents:read` for `nimbus-all-cloud/*`) for GitHub Actions workflows.
- Locally, SSH (`git config --global url."git@github.com:".insteadOf "https://github.com/"`) with `GOPRIVATE=github.com/nimbus-all-cloud/*` resolves module downloads automatically.

## Subcommands

- `nimbus test` — run Terratest / IaC suites against an isolated in-process Nimbus instance
- `nimbus terragrunt` — plan/validate-only Terragrunt adapter
- `nimbus serve` — start the Nimbus gateway server (or invoke via a `nimbus-server` symlink)
- `nimbus proxy` — local SDK proxy for scoped workspace tokens
- `nimbus pod`, `nimbus preview`, `nimbus session`, `nimbus capture`, `nimbus drift`, `nimbus replicate`
- `nimbus license`, `nimbus bundle`, `nimbus conformance`, `nimbus generate`, `nimbus identity`, `nimbus inventory`, `nimbus junit`, `nimbus marketplace`, `nimbus reap`, `nimbus workspace`

## Releases

Tagged releases (`v*`) are built across `linux`/`darwin` (`amd64`/`arm64`) using [`.goreleaser.yaml`](.goreleaser.yaml).
