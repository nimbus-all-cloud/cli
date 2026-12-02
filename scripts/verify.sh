#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repo_root}"

export GOPRIVATE="${GOPRIVATE:-github.com/nimbus-all-cloud/*}"

unformatted="$(gofmt -l .)"
if [[ -n "${unformatted}" ]]; then
  echo "unformatted Go files:" >&2
  echo "${unformatted}" >&2
  exit 1
fi

go vet ./...
NIMBUS_AUTH=0 go test -count=1 ./...
go build -o /tmp/nimbus-cli-verify ./cmd/nimbus
rm -f /tmp/nimbus-cli-verify
echo "cli verification passed"
