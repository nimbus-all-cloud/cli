# `cmd/nimbus` integration

The operational Nimbus CLI is a separate binary from `cmd/server`. Commands
self-register with the central dispatcher. `nimbus test` boots Nimbus
**in-process** through `internal/app`; shared-instance commands use the public
HTTP API and never start a hidden server process.

## Commands

```
nimbus test [--module DIR] [--fixture STATE] [--junit PATH] [--evidence PATH] [--keep] [--timeout DUR] [--workdir DIR] [-- CMD...]
nimbus reap [--older-than DUR] [--dry-run]
nimbus generate terratest [--module DIR] [--out FILE] [--ai] [--force]
nimbus terragrunt run|render-mocks [flags]
nimbus conformance validate|run --pack FILE [flags]
nimbus drift replay --cassette FILE [flags]
nimbus identity kit okta|entra|keycloak [flags]
nimbus inventory collect aws|azure|gcp [flags]
nimbus marketplace catalog sign|verify|keygen | digest MODULE_DIR
nimbus workspace list|create|delete|current [flags]
nimbus session list|start|show|finish|evidence|delete|cleanup [flags]
nimbus preview create NAME|destroy NAME [flags]
nimbus proxy [--endpoint URL] [--token T] [--workspace W] [--session ID] [--listen ADDR]
nimbus capture --upstream URL --provider P --service S --name NAME [flags]
nimbus replicate source list|create|sync|delete [flags]
nimbus replicate push SOURCE --file inventory.json [flags]
nimbus pod list|save|load|delete|push|pull [flags]
nimbus license verify|issue|keygen [flags]
nimbus version
```

## Container-supervised SDK proxy

The official image uses `scripts/docker-entrypoint.sh` to supervise
`nimbus-server` and this CLI's `nimbus proxy` command as one lifecycle. The
entrypoint creates a fresh `NIMBUS_INTERNAL_PROXY_TOKEN` on every start and
passes it to the proxy without logging or persisting it. Auth accepts that
credential only in HTTP/gRPC provider interceptors as a `developer` in
`NIMBUS_PROXY_WORKSPACE`; normal admin API/session identification deliberately
does not recognize it.

The same entrypoint switches to the operational CLI whenever the image has
arguments. `docker run IMAGE test ...` therefore executes the bundled
`nimbus test` runner instead of starting the persistent gateway/proxy pair;
`terragrunt` receives the same writable unprivileged cache setup.
Test mode creates writable `/tmp` HOME, Go module/build, XDG, and OpenTofu
plugin caches so the image remains usable with an arbitrary `--user` mapping.
It sets `NIMBUS_CONTAINER_TEST=1`, which suppresses the unreachable ephemeral
dashboard URL and points users to `--evidence`. No HTTP endpoint accepts a
command or module archive; test execution remains an explicit local/container
action.

The runtime packages Go 1.27.2, unmodified OpenTofu 1.12.6, and HashiCorp
Terraform 1.16.3. OpenTofu is
available as `tofu` and through a `terraform` symlink for Terratest's default
binary name; Terraform is installed at `/opt/nimbus-tools/terraform` for the
Module Marketplace. `THIRD_PARTY_NOTICES.md` records provenance and licenses.

Docker/Compose enables the proxy on container port `1705`; Compose publishes
it on host loopback. Kubernetes auto-disables it unless
`NIMBUS_PROXY_ENABLED` is explicit, because pod ports are routable on the
cluster network. Provider-owned callback/queue URLs use
`NIMBUS_PROXY_PUBLIC_URL` so clients do not fall back to protected gateway
port `1704` after their first call.

## What it touches

- `internal/app` — `app.New(app.Options{Gateway, DB, Logger})`,
  `App.ListenAndServe(net.Listener)` on `127.0.0.1:0`, `App.Shutdown(ctx)`.
  Gateway config is pinned to `Port "0"`, region `us-east-1` so env never
  leaks into ephemeral runs.
- `internal/db` — `db.Config{SQLitePath: <workdir>/nimbus.db}`; JUnit evidence
  decodes `db.RequestEntry` rows from `GET /api/v1/requests`.
- `internal/adminapi` — health polling and workspace/token operations.
- `internal/sessions` — `nimbus test`, `session`, and `preview` use the
  persisted lifecycle, correlated request/audit/topology views, retention, and
  evidence endpoint.
- `internal/fidelity` and `internal/sanitize` — `capture` creates/stops a
  server-side recording and posts only sanitized complete-body envelopes;
  `replicate` manages redacted sources and versioned inventory pushes.
- `internal/conformancepack` — validates ordered HTTP-only customer packs,
  confines requests to the configured endpoint, redacts every variable value,
  and produces JSON/JUnit evidence without a command-execution primitive.
- `internal/inventorycollect` — normalizes bounded official AWS, Azure, and GCP
  CLI inventory output without copying cloud attributes into the mirror.
- `internal/terragruntadapter` and `internal/testgen` — render reviewed native
  dependency mocks and plan-only Terratest source. AI mode sends extracted
  schema metadata only to an explicitly configured HTTPS endpoint.
- `internal/idpkit` — emits secret-free Okta, Entra, or Keycloak OIDC templates
  and can validate exact issuer/discovery endpoint consistency.
- `$TMPDIR/nimbus-test-<yyyymmdd>-<hhmmss>-<rand>/` — ephemeral workdir with
  `meta.json` `{pid, started_at, endpoint, session_id}` and the SQLite file.
  This naming scheme is the contract shared with `nimbus reap`; change both
  together.

## Behavior contracts

- Child env (replaces any pre-existing values): `NIMBUS_ENDPOINT`,
  `AWS_ENDPOINT_URL` (`<endpoint>/aws/`), `AWS_REGION`,
  `AWS_ACCESS_KEY_ID=nimbus`, `AWS_SECRET_ACCESS_KEY=nimbus`,
  `AWS_EC2_METADATA_DISABLED=true`, `AZURE_ENDPOINT` (`/azure/`),
  `GCP_ENDPOINT` (`/gcp/`), `NIMBUS_STATE_DIR`, `NIMBUS_SESSION_ID`,
  `TF_IN_AUTOMATION=1`, and `CHECKPOINT_DISABLE=1`.
- `--module` resolves and validates a directory before Nimbus starts and uses
  it only as the child process working directory. `--workdir` remains the
  separate ephemeral state location, preventing cleanup from touching module
  source.
- A test run explicitly forces `NIMBUS_AUTH=0` for its fresh loopback-only
  store and restores the inherited setting afterward. This keeps published
  image test mode transparent while normal no-argument image startup remains
  authenticated.
- Every `nimbus test` run creates a session before launching the child, routes
  provider traffic through an h2c-capable local proxy that injects
  `X-Nimbus-Session`, and marks the session passed/failed/canceled before
  shutdown. Native `Authorization` headers such as AWS SigV4 are preserved.
- Exit codes: child's code propagated; `124` on `--timeout` (default 30m);
  `130` on SIGINT/SIGTERM. The child runs in its own process group and the
  whole group is SIGKILLed on timeout/signal so `go test` grandchildren die.
- `--junit` reads the correlated session request log **before** shutdown and
  writes one
  `<testsuite name="nimbus-run">` with one `<testcase>` per request
  (`name = "METHOD path"`, `classname = "<provider>.<service>"`, `<failure>`
  when status >= 400). Only calls that route to an emulated service are
  recorded — a bare `GET /aws/` is rejected by the router before the
  inspector middleware, so probes should exercise a real service op (e.g.
  path-style S3).
- `--evidence` downloads a tar-gzip archive with `manifest.json`,
  `requests.json`, `audit.json`, `topology.json`, `findings.sarif`, and
  `junit.xml` after the session reaches a terminal state.
- `nimbus preview create` creates a workspace, short-lived scoped developer
  token, and session; optionally imports tfstate and writes an SDK env file.
  `--replace` safely tears down an existing preview first. `destroy` finishes
  the session when possible, revokes the workspace state/token, and supports
  the pull-request close workflow in `examples/ci/github-preview.yml`.
- Shared admin/API commands accept explicit endpoint/token/workspace flags and
  their documented environment fallbacks. Never send a Nimbus token in the
  provider's cloud-native `Authorization` header; the proxy uses
  `X-Nimbus-Token`.
- `nimbus capture` passes only GET/HEAD unless `--allow-mutations` is explicit,
  preserves native upstream Authorization, requires HTTPS except for loopback
  testing, rejects credential-bearing/query/fragment base URLs, verifies
  normal TLS, computes the full body hash while retaining only a bounded
  sanitized prefix, and does not persist a response when the downstream
  client disconnects before EOF. Its Nimbus control endpoint must be an
  absolute HTTP(S) URL without credentials, query, or fragment; control API
  redirects are refused so a bearer token cannot cross origins.
- `nimbus replicate` uses `NIMBUS_ENDPOINT`, `NIMBUS_TOKEN`, and
  `NIMBUS_WORKSPACE` fallbacks. Source reads never reveal an authorization
  environment-variable name or value; `--authorization-env` is write-only.
- `nimbus drift replay` imports a reviewed `nimbus-cassette-v1`, runs the
  existing replay engine in an isolated disposable workspace, downloads all
  diffs, and exits nonzero for mismatches, skips, or errors. The cassette
  SHA-256 is recorded in JSON and JUnit evidence.
- `nimbus conformance run` accepts only declarative endpoint-relative HTTP
  steps. `${NAME}` values may flow between ordered steps via JSON Pointer,
  but every value is bounded and redacted from its report. Packs cannot invoke
  a shell, redirect off the configured endpoint, target Nimbus control/UI
  routes, or supply cookies, bearer/Nimbus credentials, or hop-by-hop headers.
- `nimbus terragrunt run` permits only `plan` and `validate`, invokes the
  current `terragrunt run --all` form, and inherits the full isolated
  `nimbus test` lifecycle. With `--mocks`, at least one HCL file must explicitly
  include the generated file through `NIMBUS_TERRAGRUNT_MOCKS_FILE`; comments
  and unrelated string mentions do not satisfy this check. Nimbus refuses to
  claim mocks were applied when that integration is absent.
- `nimbus generate terratest` never executes generated code. `--ai` is
  explicit and sends only extracted variable/resource/output names and types;
  generated tests remain skipped until a reviewer replaces placeholders and
  sets `NIMBUS_RUN_GENERATED_TESTS=1`.
- `nimbus marketplace catalog keygen` can print a keypair or create a new
  `--public-out`/`--private-out` pair. File mode is `0600` for the private key,
  existing paths are never overwritten, and sign/verify reject trailing JSON.
- `nimbus inventory collect` invokes only the selected provider's official
  CLI, caps stdout at 50 MiB and stderr at 64 KiB, and normalizes at most
  10,000 unique resources with bounded identity fields. `nimbus drift replay`
  validates its Nimbus endpoint, refuses redirects, caps all API replies, and
  stores only the cassette filename—not an absolute local path—in portable
  evidence.
- `nimbus reap` deletes `$TMPDIR/nimbus-test-*` dirs older than `--older-than`
  (default 1h) whose `meta.json` pid is dead (`kill(pid, 0)` → ESRCH). Dirs
  without a parseable `meta.json` are treated as ownerless (pid 0) and aged
  by directory mtime. `--dry-run` lists without deleting.

## Testing

`go test ./cmd/nimbus/` builds the real CLI once and covers the full
`nimbus test` module-directory/S3/session/JUnit/evidence lifecycle, image-level
auth override, environment injection, exit propagation, timeout,
version, reaping, proxy header preservation, preview
workspace/session/fixture teardown, capture safety/proxying, replication
transport, pod transport, and license round trips.

`scripts/verify-test-runner.sh IMAGE` is the packaged-runtime gate. It boots
test mode and checks the exact Go/OpenTofu/Terraform/Terragrunt tools, the
`terraform` compatibility alias, authentication override, injected automation/endpoints,
and writable JUnit/evidence artifacts. The CI and
manual release workflows run it against the final runtime stage, not only the
Go build/test stage. `scripts/verify-terratest-example.sh IMAGE` then runs the
real locked AWS provider through Terratest and covers S3 initialize, apply,
refresh, output/API assertion, destroy, and runner cleanup.

## Extending

- New subcommand: add its own file and call
  `registerCommand(name, usage, runFn)` from `init`; do not add a dispatcher
  switch.
- The canonical version is `internal/version.Current`, overridden from
  `VERSION` by release build flags for both binaries.
