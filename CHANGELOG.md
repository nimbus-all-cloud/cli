# Changelog

All notable source releases are recorded here. Dates use the repository
maintainer's release date.

## Unreleased

### Fixed

- Added `COPY serverkit/ ./serverkit/` to `apps/emulator/Dockerfile` (in the `server` builder stage), fixing container image and `docker build --target test` test stage failures caused by `nimbus/terratest` failing to resolve `nimbus/serverkit` inside container builds.
- Restored tracked `apps/emulator/dashboard/dist/.gitkeep` placeholder and set `emptyOutDir: false` in `apps/emulator/dashboard/vite.config.js` to ensure Vite production builds do not delete the `.gitkeep` placeholder file required by `dashboard/embed.go` (`//go:embed all:dist`) during source-only and CI Go build/test stages.
- Fixed hardcoded macOS Homebrew Go binary path `/opt/homebrew/bin/go` in `apps/emulator/project.json` targets (`test` and `test:race`), ensuring consistent Go execution across Linux runners and developer environments.

### Added

- Enhanced Terraform module compatibility to >= 90% (achieving 100% across all popular AWS Terraform modules):
  - Supported all 21 resource types in `terraform-aws-modules/s3-bucket/aws` (increased compatibility from 4.8% to 100%).
  - Added Terraform-to-emulator mappings for subresources and configurations: `aws_s3_bucket_*` (accelerate, acl, analytics, cors, intelligent tiering, inventory, lifecycle, logging, metadata, metric, object lock, ownership controls, policy, public access block, replication, request payment, server side encryption, versioning, website), `aws_s3_directory_bucket`, `aws_s3_object`, and `aws_s3_account_public_access_block`.
  - Added full Terraform-to-emulator mappings for VPC networking (`aws_vpc`, `aws_subnet`, `aws_route_table`, `aws_route`, `aws_route_table_association`, `aws_internet_gateway`, `aws_nat_gateway`, `aws_eip`, `aws_network_acl`, `aws_network_acl_rule`, `aws_default_*`, `aws_vpn_gateway*`, `aws_flow_log`, `aws_vpc_dhcp_options*`, `aws_vpc_block_public_access*`, and subnet groups).
  - Implemented missing native EC2 query and lifecycle endpoints in emulator (`apps/emulator/internal/aws/ec2.go`): `CreateDefaultVpc`, `ModifyVpcAttribute`, `DescribeVpcAttribute`, `DescribeVpcClassicLink`, `DescribeVpcClassicLinkDnsSupport`, `DescribeVpcEndpoints`, `DescribePrefixLists`, `DescribeDhcpOptions`, `DescribeFlowLogs`, `DescribeVpcPeeringConnections`, `CreateInternetGateway`, `DescribeInternetGateways`, `AttachInternetGateway`, `DetachInternetGateway`, `DeleteInternetGateway`, `CreateRouteTable`, `DescribeRouteTables`, `DeleteRouteTable`, `AssociateRouteTable`, `ReplaceRouteTableAssociation`, `DisassociateRouteTable`, `CreateRoute`, `DeleteRoute`, `AllocateAddress`, `DescribeAddresses`, `ReleaseAddress`, `AssociateAddress`, `DisassociateAddress`, `CreateNatGateway`, `DescribeNatGateways`, `DeleteNatGateway`, `CreateNetworkAcl`, `DescribeNetworkAcls`, `DeleteNetworkAcl`, `CreateNetworkAclEntry`, `DeleteNetworkAclEntry`, `ReplaceNetworkAclAssociation`, `ReplaceNetworkAclEntry`, `CreateVpnGateway`, `DescribeVpnGateways`, `AttachVpnGateway`, `DetachVpnGateway`, `DeleteVpnGateway`, `CreateTags`, `DeleteTags`, `DescribeTags`.
  - Fixed EC2 Query protocol XML envelope serialization between root creates (`<vpc>`, `<subnet>`, `<routeTable>`) and describe operations (`<item>` in collection sets), preventing HashiCorp AWS provider v6 nil pointer dereference panics.
  - Implemented transactional row locking (`FOR UPDATE` in `apps/emulator/internal/aws/helpers.go`) for atomic state updates on concurrent Terraform resource associations.
  - Added full IAM group lifecycle and management (`CreateGroup`, `GetGroup`, `DeleteGroup`, `AddUserToGroup`, `RemoveUserFromGroup`, `AttachGroupPolicy`, `DetachGroupPolicy`, `ListAttachedGroupPolicies`, `ListGroupPolicies`, `PutGroupPolicy`, `GetGroupPolicy`, `DeleteGroupPolicy`) and user login profile / tag management.
  - Added mappings for Security Groups (`aws_security_group`, `aws_security_group_rule`, `aws_vpc_security_group_*_rule`).
  - Added mappings for SQS and SNS policies, dead-letter redrive, and subscriptions (`aws_sqs_queue_policy`, `aws_sqs_queue_redrive_*`, `aws_sns_topic_policy`, `aws_sns_topic_subscription`, `aws_sns_topic_data_protection_policy`).
  - Added mappings for IAM roles, policies, and attachments (`aws_iam_role`, `aws_iam_policy`, `aws_iam_role_policy*`, `aws_iam_policy_attachment`, `aws_iam_instance_profile`, `aws_iam_openid_connect_provider`).
  - Added mappings for Lambda configurations and CloudWatch Logs (`aws_lambda_permission`, `aws_lambda_event_source_mapping`, `aws_lambda_function_url`, `aws_lambda_layer_version`, `aws_lambda_provisioned_concurrency_config`, `aws_cloudwatch_log_group`, `aws_cloudwatch_log_resource_policy`, `aws_cloudwatch_log_delivery*`).
  - Added mappings for KMS keys, aliases, grants, and replicas (`aws_kms_key`, `aws_kms_alias`, `aws_kms_external_key`, `aws_kms_replica_key`, `aws_kms_replica_external_key`, `aws_kms_grant`).
  - Added mappings for Route53 records, DNSSEC, key signing keys, and VPC associations (`aws_route53_record`, `aws_route53_hosted_zone_dnssec`, `aws_route53_key_signing_key`, `aws_route53_vpc_association_authorization`).
  - Added mappings for ALB/ELBv2 listeners, rules, certs, target attachments, and WAF associations (`aws_lb_listener`, `aws_lb_listener_rule`, `aws_lb_listener_certificate`, `aws_lb_target_group_attachment`, `aws_wafv2_web_acl_association`).
  - Added mappings for EC2 instances, spot requests, EBS volumes, volume attachments, tags, and launch templates (`aws_instance`, `aws_spot_instance_request`, `aws_ebs_volume`, `aws_volume_attachment`, `aws_ec2_tag`, `aws_launch_template`).
  - Added mappings for DynamoDB resource policies and Application AutoScaling (`aws_dynamodb_resource_policy`, `aws_appautoscaling_target`, `aws_appautoscaling_policy`).
  - Added mappings for CloudFront OAC, VPC origins, cache/request/response headers policies, functions, and monitoring (`aws_cloudfront_origin_access_control`, `aws_cloudfront_vpc_origin`, `aws_cloudfront_cache_policy`, `aws_cloudfront_origin_request_policy`, `aws_cloudfront_response_headers_policy`, `aws_cloudfront_function`, `aws_cloudfront_connection_function`, `aws_cloudfront_monitoring_subscription`).
  - Added mappings for AutoScaling policies, schedules, and traffic source attachments (`aws_autoscaling_policy`, `aws_autoscaling_schedule`, `aws_autoscaling_traffic_source_attachment`).
  - Added mappings for ECR repository/registry policies, lifecycle policies, scanning, replication, pull through cache, and public repos (`aws_ecr_repository_policy`, `aws_ecr_lifecycle_policy`, `aws_ecr_registry_policy`, `aws_ecr_registry_scanning_configuration`, `aws_ecr_replication_configuration`, `aws_ecr_pull_through_cache_rule`, `aws_ecrpublic_repository*`).
  - Added mappings for Secrets Manager versions, resource policies, and rotations (`aws_secretsmanager_secret_version`, `aws_secretsmanager_secret_policy`, `aws_secretsmanager_secret_rotation`).
  - Added mappings for OpenSearch domain policies, SAML options, VPC endpoints, outbound connections, and package associations (`aws_opensearch_domain_policy`, `aws_opensearch_domain_saml_options`, `aws_opensearch_vpc_endpoint`, `aws_opensearch_outbound_connection`, `aws_opensearch_package_association`).
  - Added mappings for EKS clusters, addons, identity providers, and access entries/policies (`aws_eks_cluster`, `aws_eks_addon`, `aws_eks_identity_provider_config`, `aws_eks_access_entry`, `aws_eks_access_policy_association`).
  - Added mappings for ACM certificate validation (`aws_acm_certificate_validation`).
  - Extended S3 subresource lifecycle handling in the emulator for `analytics`, `metrics`, `inventory`, and `intelligent-tiering`.
  - Added Terraform-to-emulator mappings for popular production Azure DevOps/SRE modules (`Azure/vnet`, `Azure/aks`, `Azure/loadbalancer`, `Azure/network-security-group`, `Azure/postgresql`, Key Vault): `azurerm_virtual_network`, `azurerm_subnet*`, `azurerm_network_security_*`, `azurerm_lb*`, `azurerm_public_ip`, `azurerm_storage_account`, `azurerm_key_vault_*`, `azurerm_kubernetes_cluster*`, `azurerm_log_analytics_*`, `azurerm_monitor_data_collection_*`, `azurerm_role_assignment`, `azurerm_user_assigned_identity`, `azurerm_postgresql_*`.
  - Added Terraform-to-emulator mappings for popular production GCP DevOps/SRE modules (`terraform-google-modules/kubernetes-engine`, `cloud-storage`, `network`, `pubsub`, `kms`, `cloud-router`, `cloud-nat`, `service-accounts`, `sql-db`): `google_container_cluster*`, `google_compute_network*`, `google_compute_subnetwork*`, `google_compute_firewall*`, `google_compute_router*`, `google_compute_address*`, `google_compute_forwarding_rule*`, `google_storage_bucket*`, `google_pubsub_*`, `google_secret_manager_*`, `google_kms_*`, `google_sql_*`, `google_service_account*`, `google_project_iam_*`, `google_organization_iam_*`, `google_billing_account_iam_*`, `google_cloud_run_*`.
  - Added local helper classification in marketplace analysis for Terraform helper/meta providers (`modtm`, `azapi`, `kubernetes`, `terraform`).
- Added `docs/distribution.md`, the maintainer runbook for distribution
  beyond GHCR: Terraform Registry publishing of `terraform-provider-nimbus`
  (dedicated repository, GPG key, exact asset layout, namespace claim),
  making `nimbus-terratest` a publicly importable Go module (the
  `internal/` refactor contract), and OS package-manager taps — each with
  the external decisions still pending.
- Added prebuilt CLI binaries to the release pipeline
  (`scripts/release/build-cli-binaries.sh`): `nimbus` and `nimbus-server`
  are cross-compiled for linux/darwin × amd64/arm64 (CGO off, version stamped
  via ldflags) and attached to the GitHub release as
  `nimbus_<version>_<os>_<arch>.tar.gz` archives plus a SHA256SUMS file that
  is keylessly signed with Cosign (`SHA256SUMS.txt.bundle`). The `publish`
  job builds the production dashboard first so the released `nimbus-server`
  serves the real UI, and the `validate` job runs the same script so a
  release never hits a surprise.
- Added a dashboard browser end-to-end smoke
  (`apps/emulator/dashboard/test/e2e/`): Playwright drives headless system
  Chrome (`playwright-core`, no browser download) against a real emulator
  server through login → Quick Create an S3 bucket → delete with the
  confirmation dialog. Wired as `npm run test:e2e` / the `test:e2e` nx target
  and a step in the CI `frontends` job; it skips cleanly without Chrome and
  honors `E2E_CHROME` for a custom browser binary.
- Added OS-level isolation for Marketplace module execution. Engine commands
  (`init`, `validate`, `plan`, `show -json`) now run inside a bubblewrap
  namespace sandbox — user, PID, IPC, UTS, and cgroup namespaces as
  unprivileged UID 10001 with a scrubbed environment, read-only engine binary
  and TLS/DNS binds, a private `/tmp`, no `/proc`, and writes confined to the
  disposable workspace and provider plugin cache — selected with
  `NIMBUS_MARKETPLACE_SANDBOX=auto|require|off` (default `auto`, with a
  fail-closed `require` mode) and recorded per report as
  `sandbox: bubblewrap|none`. Because Docker's default seccomp profile blocks
  user-namespace creation, Compose deployments load the vendored
  `apps/emulator/seccomp/nimbus.json` profile (regenerable from the moby
  default with `apps/emulator/scripts/generate-seccomp-profile.sh`);
  Kubernetes deployments on the `RuntimeDefault` profile automatically fall
  back with a report warning until their runtime allows user namespaces. The
  sandbox shares the container network and does not cap CPU/memory, so it is a
  filesystem/environment boundary rather than a microVM. The release workflow
  probes the built image with
  `apps/emulator/scripts/verify-marketplace-sandbox.sh`, and the CI Go job
  installs bubblewrap to run the sandbox isolation tests.
- Added Git/OpenSSH toolchain access to the Marketplace sandbox so Terraform
  Registry modules that reference git sources can initialize. The runtime
  image now asserts `git` at build time; the sandbox binds Git, `ssh`,
  `ssh-keygen`, Git's helper/template trees, and the dynamic-library
  directories read-only while still excluding `/app`, data volumes, and the
  Docker socket. Git's shell-based commands (notably `git-submodule`, which
  git-backed module sources use) also receive a POSIX shell and the small
  set of utilities they invoke. The image and validation runs set
  `GIT_TERMINAL_PROMPT=0` so a missing credential fails instead of hanging.
  A Linux integration test executes `git --version` and `git submodule`
  inside the same bubblewrap bind set.
- Added `NIMBUS_ADMIN_PASSWORD_RESET`, an explicit opt-in that applies a
  configured `NIMBUS_ADMIN_PASSWORD` to the existing `admin` account on the
  next restart, recovering deployments whose first start used the generated
  password. The reset flag without a configured password changes nothing.
  Compose passes it through, and the emulator README, core spec, and
  quickstart document the workflow.

### Fixed

- Marketplace validations no longer persist provider plugin downloads in the
  `/app/data` volume by default. Large providers, including `hashicorp/aws`
  v6 (about 730 MiB unpacked), previously accumulated there until Terraform
  failed with `no space left on device`. Provider plugins now live in the
  disposable validation workspace and are removed with it. On startup, the
  container removes the legacy `/app/data/terraform-plugin-cache` unless an
  operator explicitly selects that path as the persistent cache; operators
  can still opt into a reusable cache by setting `TF_PLUGIN_CACHE_DIR` and
  sizing the target filesystem for the providers they validate.
- Restored the tracked `apps/emulator/dashboard/dist/.gitkeep` placeholder
  required by the `//go:embed all:dist` contract; its accidental deletion in
  an earlier commit broke every source-only Go build (the CI Go job) with
  `pattern all:dist: no matching files found`.
- A configured `NIMBUS_ADMIN_PASSWORD` is no longer silently ignored once the
  auth database has users: the server now logs an actionable WARN explaining
  that the value only bootstraps an empty database and how
  `NIMBUS_ADMIN_PASSWORD_RESET=1` applies it to the existing `admin` account.
  Root cause and prevention are recorded in `docs/bug-history.md`.

## 1.1.0 — 2026-10-10

### Added

- Added a bounded in-memory OTLP/HTTP traces receiver completing the
  OpenTelemetry story: `POST /api/v1/otel/traces` ingests protojson
  `ExportTraceServiceRequest` payloads and `GET /api/v1/otel/spans` returns a
  newest-first snapshot (optional `?trace_id=` filter) from a ring buffer
  (default 2048 spans, never persisted). Enabled by default, disabled with
  `NIMBUS_OTEL_RECEIVER=0`; spans produced by Nimbus itself are never stored,
  so browsing the dashboard cannot self-ingest.
- Added `terraform-provider-nimbus` (`apps/provider`): a Terraform provider with
  a `nimbus_module_validation` data source that runs Nimbus's plan-only module
  validation during `terraform plan`. It validates Registry modules by address
  or canonical URL and local module directories (streamed as a capped tar.gz
  upload), exposes status, engine/version, source digest, plan counts,
  compatibility percentage, monthly cost estimate, warnings, and the full
  report JSON, fails the plan when the report status is `failed`, and warns on
  `incompatible`. Configuration is env-backed (`NIMBUS_ENDPOINT`,
  `NIMBUS_TOKEN`, `NIMBUS_WORKSPACE`); install is via CLI dev overrides or a
  filesystem mirror (see `apps/provider/README.md` and the Terraform Provider
  guide on the docs site).
- Added `POST /api/v1/marketplace/validations/local`, a multipart upload
  endpoint that validates a local Terraform module tar.gz (≤8 MiB compressed,
  512 entries, ≤4 MiB per file) against the same plan-only runner. Archives
  are extracted into a confined workspace with absolute-path, traversal,
  symlink, and non-regular-file rejection; `acknowledge_untrusted_code=true`
  is always required, and reports use the `0.0.0-local` evidence version.
- Added an emulator-only GitHub Actions release workflow
  (`.github/workflows/emulator-release.yml`) that builds, tests, validates,
  and publishes the emulator image to GitHub Container Registry (GHCR). It
  runs the emulator nx gates and containerized test stage, the
  multi-architecture and local image builds, and the packaged-image smoke
  battery before publishing via `scripts/nx/publish-emulator.sh` (provenance,
  SBOM, keyless Cosign signing, Docker Hub Overview sync when targeting Hub).
  Publishing triggers on manual dispatch with `publish=true` or on a push to
  `master`/`main` that bumps `apps/emulator/VERSION`, and every publish
  remains gated by the protected `release-production` environment approval.
  GitHub releases and source tags remain owned by the full `release.yml`
  workflow.
- Documented the Helm chart in `deploy/helm/nimbus/README.md` (prerequisites,
  install-from-checkout, key values, topology and upgrade notes), and polished
  the repository README landing with CI/security/release/license badges and a
  dashboard overview screenshot (`docs/dashboard.png`).
- Added a dashboard browser end-to-end smoke
  (`apps/emulator/dashboard/test/e2e/`): Playwright drives headless system
  Chrome (`playwright-core`, no browser download) against a real emulator
  server through login → Quick Create an S3 bucket → delete with the
  confirmation dialog. Wired as `npm run test:e2e` / the `test:e2e` nx target
  and a step in the CI `frontends` job; it skips cleanly without Chrome and
  honors `E2E_CHROME` for a custom browser binary.
- Bundled HashiCorp Terraform 1.16.3 in the official image at
  `/opt/nimbus-tools/terraform`, downloaded from releases.hashicorp.com with
  per-architecture SHA-256 verification (`linux/amd64` + `linux/arm64`), so
  both Marketplace validation engines are available out of the box. Terraform
  is BUSL-1.1 and is bundled per maintainer decision for non-competing use;
  provenance and license are recorded in `THIRD_PARTY_NOTICES.md`.
- Added an Nx task runner as the canonical build/test/validate/version/publish
  engine. Projects (`emulator`, `dashboard`, `site`, `operator`) declare their
  targets in `project.json`; the root `verify` and `release` targets aggregate
  them, multi-architecture (`linux/amd64` + `linux/arm64`) Docker images are
  produced via `docker buildx` with provenance and SBOM attestations, and the
  Makefile now delegates to the same Nx task graph. Version bumps mutate every
  version surface through `scripts/release/bump-version.sh` and re-run the
  canonical `verify-version.sh` gate. See `docs/nx-integration.md`.
- Added the post-1.0 fidelity hardening track: durable workspace-scoped chaos
  scenarios consume deterministic call-count phases; a bounded cross-provider
  protocol fuzz corpus runs on every source gate and mutates weekly; and an
  opt-in 32-process forced-kill/reaper test verifies cleanup after abrupt
  parent termination.
- Added strictly opt-in aggregate product telemetry. It is disabled by default
  in source, Docker Compose, Helm, and raw Kubernetes, permits only HTTPS (or
  loopback HTTP for testing), follows no redirects, and sends fixed-category
  provider/feature counters plus runtime/timing metadata. The authenticated
  read-only API and translated Settings card show the exact policy and current
  payload preview; the dashboard cannot enable telemetry.
- Added immutable Marketplace evidence. Every validation records a canonical
  `sha256-tree-v1` module digest and a redacted, workspace-scoped historical
  report with configurable retention. Expiring Ed25519-signed catalogs can
  bind reviewed private/offline module source trees to those digests; invalid
  signatures, keys, paths, symlinks, expiry, or changed content stop startup.
  The CLI includes non-overwriting key generation, sign/verify, and digest
  commands, with Compose and Helm deployment wiring.
- Added plan-only Terraform developer tooling to the image and CLI:
  deterministic/schema-only-AI Terratest generation with an explicit human
  review gate, current Terragrunt `run --all plan|validate` orchestration with
  reviewed native dependency mocks, and tfstate fixture seeding. Terragrunt
  v1.1.4 is checksum-pinned for both published architectures.
- Added safe enterprise calibration tools: official AWS/Azure/GCP CLI
  inventory normalizers, endpoint-confined declarative customer conformance
  packs with redacted JSON/JUnit evidence, reviewed-cassette Nimbus drift
  replay, and scheduled jobs that distinguish an empty calibration corpus from
  a passing real-cloud comparison.
- Added secret-free Okta, Microsoft Entra ID, and Keycloak OIDC adoption kits.
  The CLI renders exact callback/environment templates and can validate issuer
  discovery consistency without accepting redirects.
- Added an embedded Terraform Module Marketplace backed by the public
  Terraform Registry. The backend requires Registry verification plus an
  explicit vendor-publisher allowlist (`aws-ia`, `Azure`,
  `GoogleCloudPlatform`, and `terraform-google-modules`), caches live catalog
  results with stale fallback, and rejects arbitrary module addresses. The
  dashboard supports provider filtering, search, pinned versions, typed
  required inputs, optional JSON variables, declared-resource preflight, and
  downloadable validation reports. Nimbus automatically runs the selected
  Terraform-compatible engine's `init`, `validate`, and refresh-disabled
  `plan`—never `apply`—inside a timeout-bound disposable workspace, then shows
  planned actions, exact
  Terraform mapping compatibility, static monthly cost prediction, and
  size-bounded/redacted logs. The official image reuses its bundled OpenTofu,
  plugin cache, and authenticated `nimbus proxy`; API, unit, runner, dashboard,
  public usage, and OpenAPI contracts are covered.
- Added bring-your-own public Registry links to the Module Marketplace. Nimbus
  accepts only HTTPS `registry.terraform.io/modules/...` pages targeting AWS,
  Azure, or Google Cloud, ignores browser tab fragments, resolves `latest` to
  a canonical exact version, and leaves the curated catalog unchanged.
  Modules outside the curated publisher allowlist show their Registry
  verification state and risk warnings and require a per-run UI/API
  untrusted-code acknowledgement before plan-only execution.
- Added per-validation OpenTofu/HashiCorp Terraform selection to the Module
  Marketplace. Both engines are bundled in the official image and Terraform is
  the zero-configuration default; operators may override the bundled Terraform
  with their own verified binary, and the operator
  remains responsible for provenance verification of any supplied binary. The API accepts fixed
  engine identifiers rather than executable paths, the dashboard exposes only
  available choices, and JSON reports record the selected product and version.
  The existing `terraform -> tofu` Terratest compatibility symlink is
  explicitly detected as OpenTofu rather than mislabeled as Terraform.
- Standardized every dashboard selection menu on one reusable React dropdown.
  The language selector and all 23 former native selects now share identical
  styling, selected-state checkmarks, grouped options, disabled states,
  click-outside and Escape closure, Arrow/Home/End navigation, focus-safe Tab
  behavior, dark mode, and viewport-aware portal positioning. Regression tests
  prevent native selects or one-off menu implementations from returning.
- Replaced the generic provider dot in the dashboard Services grid with the
  corresponding AWS, Azure, and Google Cloud SVG marks sourced from DataDef.
  All 77 cataloged services resolve to a locally bundled asset with its
  original color and aspect ratio; API variants without a distinct published
  mark reuse the closest official service or product-family icon. Runtime
  aliases are covered, failed or unknown future assets use a neutral Nimbus cloud fallback,
  and the emulator never depends on DataDef at runtime. Attribution and
  provider usage-guideline links are recorded in the emulator image notices.
- Added first-class internationalization to the public site and embedded
  dashboard with `i18next`/`react-i18next`. English, Brazilian Portuguese,
  German, Spanish, Simplified Chinese, Japanese, French, Korean, and Russian
  are selectable from an accessible React dropdown beside the dark-mode
  control. Nimbus detects a supported browser locale on first visit, persists
  an explicit choice under `nimbus-language`, synchronizes it across tabs, and
  updates the document language for assistive technology. The public landing
  experience and documentation chrome are localized; dashboard navigation,
  authentication, Resources, Topology, and core Settings workflows include
  localized text, feedback, dialogs, and accessibility labels while cloud/API
  identifiers and canonical command-oriented Markdown remain stable.
- Rebuilt the dashboard Topology view around a deterministic, non-overlapping
  dependency layout. Resource cards expose provider/service/type and connection
  counts; directional links carry readable relationship labels; selecting a
  resource separates outgoing and incoming relationships. Cards support
  mouse/touch dragging, keyboard movement, per-card reset, and full automatic
  re-layout without adding a client-side graph dependency.
- Added configurable emulator runtime verbosity through `NIMBUS_LOG_LEVEL`.
  `DEBUG`, `INFO` (default), `WARN`, and `ERROR` are validated at startup and
  applied consistently to the server, embedded-image startup output, and
  automatic SDK proxy. DEBUG adds structured HTTP/gRPC request summaries that
  omit query strings, credential headers, and bodies; safe 4xx summaries remain
  visible at WARN and server-side 5xx summaries at ERROR. Compose, air-gap,
  Helm, raw Kubernetes, and operator-managed deployments expose the same
  setting.
- Added Terraform-state cost estimation to the Cost dashboard. A state file
  uploaded to any emulated object store (an AWS S3 object, GCP GCS object, or
  Azure blob) can be read, parsed, and priced without ever being imported:
  `GET /api/v1/cost/state-files` lists candidate state objects in a bucket,
  and `POST /api/v1/cost/estimate-state` returns a `Breakdown` plus per-file
  resource and skipped reports. The estimate reuses the terraform importer
  registry and static pricing tables, is fully read-only (the resources
  registry and `cost_monthly` are never mutated), and is capped at 10 state
  files of 10 MiB each per request.

### Changed

- HashiCorp Terraform is now the default Module Marketplace engine
  (`NIMBUS_MARKETPLACE_DEFAULT_ENGINE=terraform` in the image and Compose;
  unset or invalid values fall back to Terraform), replacing the previous
  OpenTofu default. `NIMBUS_MARKETPLACE_DEFAULT_ENGINE` still overrides per
  deployment, and individual validations can still select `opentofu`.
- Repurposed `apps/emulator/compose.terraform.yaml` from a bring-your-own
  Terraform enabler into a binary-override mechanism: the image already bundles
  Terraform 1.16.3, and the overlay bind-mounts an operator-verified binary
  over `/opt/nimbus-tools/terraform` via `NIMBUS_HASHICORP_TERRAFORM_HOST_BIN`.
- Rebound the dashboard and public site provider colors to the official cloud
  brand schemes: AWS orange `#FF9900` (with dark text on orange tints in light
  mode), Azure blue `#0078D4`, and GCP Google Blue `#4285F4` (with Google's
  `#8AB4F8` dark-theme variant and a brightened `#4DA3E8` Azure dark variant).
  Status, success, and info colors that previously piggybacked on the provider
  tokens were decoupled onto emerald/blue/amber, so brand colors now
  exclusively mean cloud providers.
- Moved published image coordinates from Docker Hub (`nimbus/emulator`,
  `nimbus/site`, `nimbus/operator`) to GitHub Container Registry
  (`ghcr.io/nimbus-emulator/emulator`, `…/site`, `…/operator`) because the
  project does not operate a Docker Hub organization yet. Release workflows
  authenticate to GHCR with the workflow `GITHUB_TOKEN` (`packages: write`),
  the publish gate environment is renamed `release-production`, and the
  version bump/verify tooling tracks the new coordinates. Docker Hub remains
  supported via `NIMBUS_REGISTRY`/`NIMBUS_EMULATOR_IMAGE` overrides and is
  planned once the org exists. See `docs/container-release.md`.
- Moved the Go build toolchain from the end-of-life 1.25 line to pinned
  `1.27.2` across all three modules' `go.mod` directives, the emulator and
  operator Dockerfiles (including the in-image Terratest toolchain), and the
  Dockerized test script, so builds pick up current standard-library security
  fixes. `golang.org/x/net` is upgraded to v0.61.0 in the emulator, and the
  Terraform provider's gRPC/x-net/x-text dependencies are refreshed.

### Security

- `POST /api/v1/auth/login` now throttles online password guessing: failures
  are counted per client address and username, five consecutive failures lock
  the pair with a doubling cooldown (`429` + `Retry-After`, capped at five
  minutes), and a successful login clears the counter.
- All three Go modules are now govulncheck-clean: the toolchain bump above
  resolves the reachable HTTP/2 standard-library advisories, and the
  dependency refresh resolves the reachable `golang.org/x/net` advisories.
  The Security workflow's govulncheck matrix now covers `apps/provider`
  alongside the emulator and operator.
- The README and quick start now state the network posture explicitly — Nimbus
  is a local testing tool whose gateway speaks plain HTTP — and every direct
  `docker run` example binds both ports to loopback
  (`-p 127.0.0.1:1704:1704`).

- Catalog signing now rejects trailing JSON and can write a new public/private
  key pair directly with `0644`/`0600` permissions without overwriting an
  existing key. Terragrunt mock validation requires a real HCL `include` block;
  comments and unrelated strings cannot satisfy the safety check.
- Drift and upstream-capture clients cap response bodies, refuse redirects,
  and keep local absolute cassette paths out of portable evidence.
- Declarative conformance packs now reject control-plane/UI paths, cookie and
  Nimbus bearer credentials, hop-by-hop headers, oversized expanded values,
  encoded path escapes, and redirects. Their endpoint-relative provider
  protocol surface remains available for reviewed customer contracts.
- Official-CLI inventory collection now caps stdout/stderr, rejects more than
  10,000 or duplicate resources, and validates every identity field. The
  Terratest generator accepts only regular module-local Terraform source
  files, preventing an optional AI request from following an external
  symlink. Nimbus control clients validate their base URL and never forward a
  bearer token across redirects.
- Marketplace catalog configuration and validation-history retention now fail
  closed at startup for invalid modes, ambiguous/orphaned keys, an incomplete
  offline catalog, or retention below 24 hours. Catalog copying and hashing
  resolve relative symlinks and reject any target outside the signed root.

### Fixed

- Fixed authenticated dashboard Quick Create returning 401 for AWS, Azure, and
  GCP. Provider HTTP routes now accept signed dashboard sessions while keeping
  SDK/proxy credentials isolated in `X-Nimbus-Token`. Every request receives a
  correlation ID before routing; safe 4xx summaries and actionable provider
  authorization denials are visible at WARN. Dashboard JSON/REST-XML failures
  now show the server message and request ID instead of only the HTTP status.
- Fixed the 32-way forced-kill gate hanging when orphaned children inherited
  command-capture pipes. Test children now use a real null descriptor, and
  cleanup validates each process group against the isolated test root before
  signaling it.
- Fixed documentation that pointed at not-yet-published release artifacts.
  Helm snippets now install `deploy/helm/nimbus` from a repository checkout
  instead of a nonexistent `oci://ghcr.io/nimbus-emulator/charts/nimbus`
  (chart registry publishing is deferred), image tags in the user guides were
  bumped from `1.0.1` to `1.1.0`, a doubled-backslash line continuation in
  the teams guide was corrected, and the GitHub issue-template contact links
  now target the `master` branch.
- `SECURITY.md` now names the concrete vulnerability-reporting channel
  (GitHub private vulnerability reporting via the repository Security tab)
  instead of referring to an unpublished profile address; enabling the feature
  is part of the go-public checklist in `docs/container-release.md`.
- The public Supported Services guide now carries the control-plane-subset
  fidelity caveats (CloudFormation templates are not evaluated, Step Functions
  has no ASL interpretation, ECS `RunTask` is simulation, and similar) that
  previously lived only in the internal expansion tracker.
- Fixed the dashboard Test Sessions test asserting the retired Docker Hub
  image coordinate and `1.0.1` tag; it now matches the current
  `ghcr.io/nimbus-emulator/emulator:1.1.0` runner command.

## 1.0.1 — 2026-09-01

### Added

- Restored Nimbus as one all-in-one source repository. The emulator gateway,
  built-in dashboard, public site, Helm chart, raw Kubernetes manifests,
  operator, distribution tooling, examples, and internal project records now
  share one tagged and independently testable source tree.
- Added a backend-owned, immutable feature-delivery seam for staged product
  surfaces. Its initial dashboard gate returns explicit headless status,
  blocks dashboard/login/assets when disabled, preserves public docs redirects,
  validates configuration at startup, and is covered in both runtime modes.
- The published emulator image is now also a self-contained `nimbus test`
  runner. Supplying `test` to the image boots an isolated in-process Nimbus,
  runs a mounted Terraform/Terratest module with bundled Go 1.27.1 and
  OpenTofu 1.12.6, and can emit JUnit plus full session evidence. OpenTofu is
  available as `tofu` and the Terratest-compatible `terraform` alias; the
  dashboard exposes a copyable command without adding remote code execution.
- The emulator image now supervises its bundled `nimbus proxy` alongside the
  gateway and publishes a dedicated SDK endpoint on port `1705`. AWS CLI and
  other provider clients need only dummy native credentials plus an endpoint
  override; no host CLI, sidecar, copied token, or custom header is required.
- Public documentation now uses a fail-closed end-user allowlist across site
  navigation, Vite imports, Dockerfile copies, and the Docker build context.
  Repository-only planning, engineering, release, status, support-policy, and
  vendor-operation pages are neither routed nor shipped in public site assets;
  future documents remain repository-only by default.
- Fixed, independently scrollable dashboard and public-docs navigation menus
  can now be hidden and restored with an accessible control or `Ctrl+B` /
  `⌘B`. Desktop visibility is remembered locally, while mobile keeps its
  overlay behavior and supports `Escape` to close.
- Terraform state import now has a read-only validation endpoint and dashboard
  review step that classifies module-aware resource addresses as supported,
  unsupported, or ignored before any state is written. Import responses and
  server logs provide attribute-free lifecycle diagnostics without exposing
  Terraform values or secrets.
- Repository publication foundations now include root licensing/contribution/
  conduct policies, structured issue and pull-request templates, Dependabot,
  continuous backend/frontend/deployment gates, scheduled security scanning,
  and a protected manual multi-architecture release workflow with SBOM and
  keyless image signing.

### Changed

- The published emulator image, source runtime, Compose stack, Helm chart, and
  raw Kubernetes manifest now include and enable the operational dashboard by
  default. `NIMBUS_DASHBOARD_ENABLED=0` remains an explicit recovery/headless
  option; auth, APIs, SDK proxy, licensing, migrations, and the test runner are
  independent of this presentation switch.
- Official Docker runs now default `NIMBUS_AUTH=1`, so the control-plane API is
  protected from first boot and an enabled dashboard presents its login gate.
  Compose exposes the automatic SDK proxy on host loopback and advertises it
  in startup output and provider-owned URLs such as SQS queue URLs; the
  unconfigured source runtime retains its backward-compatible open behavior.
- The canonical emulator gateway port is now `1704` across the server default,
  container image, Compose, Kubernetes/Helm/operator assets, OpenAPI examples,
  automated checks, public-site commands, and documentation. The independently
  deployed public site keeps its own `8080` container port.
- Reorganized the monorepo around explicit `apps/emulator` and `apps/site`
  deliverables. Shared docs, deployment assets, distribution tooling, examples,
  tests, project specifications, and release scripts now have clear canonical
  locations with root `make` commands for routine development.
- Removed tracked Go toolchain/module-cache archives, the generated roadmap
  document, environment-specific bootstrap tooling, duplicate license and
  OpenAPI files, and the tracked dashboard build output placeholder. The
  canonical OpenAPI document is now embedded directly from
  `apps/emulator/api/openapi.yaml`.
- All live application, dashboard, public-site, OpenAPI, Compose, Helm,
  Kubernetes, operator, and packaging version surfaces now report `1.0.1`.
- Source and image builds now use Go `1.25.14`. Docker lifecycle calls moved
  from the deprecated `github.com/docker/docker` root module to the supported
  versioned Moby client/API modules without changing runtime behavior.
- Local developer worktrees were moved outside the repository checkout and
  remain ignored alongside local state, credentials, session exports, and
  generated release artifacts.

### Security

- The automatic SDK proxy uses a fresh, unprinted, non-persisted credential
  accepted only by HTTP/gRPC provider interceptors. It is a developer identity
  for one workspace, cannot authenticate dashboard/admin routes, and Compose
  binds its host port to `127.0.0.1` by default.
- Direct and transitive Go dependencies were refreshed across gRPC,
  OpenTelemetry, SAML XML signatures, and `golang.org/x` security libraries.
  `govulncheck v1.7.0` reports zero reachable vulnerabilities for Nimbus.
- Runtime Alpine packages are upgraded during image builds, and the public
  site now uses the patched unprivileged NGINX `1.30.4-alpine3.24` image as
  UID 101. Both publishable images scan clean for fixed HIGH/CRITICAL findings.
- Pull requests and scheduled runs now scan tracked history, source-aware Go
  call paths, npm trees, filesystems/configuration, and CodeQL results.

### Fixed

- S3 bucket refresh now returns AWS-compatible missing/default responses for
  policy, CORS, website, lifecycle, encryption, object-lock, replication,
  acceleration, request-payment, logging, notification, ownership, and public
  access queries. Current AWS provider/OpenTofu refresh no longer receives a
  successful ListObjects XML document where policy JSON is expected, so the
  built-in Terratest S3 apply/read/destroy example completes end to end.
- Signed S3 `GET /` requests now route to `ListBuckets` instead of colliding
  with the browser-only root-to-dashboard redirect. This restores `aws s3 ls`
  through both the automatic Docker proxy and direct authenticated gateway.
- `NIMBUS_AUTH=0/false/no/off` now explicitly overrides a persisted
  `auth_enabled` setting, providing a safe local recovery path without deleting
  volumes. The startup banner no longer advertises an anonymous AWS CLI command
  when auth is active, and S3 returns an actionable REST-XML authentication
  error that the AWS CLI can display.
- Compose and quick-start documentation now consistently use the canonical
  emulator endpoint, show how to inspect effective auth mode, and document
  both open-mode recovery and the authenticated `nimbus proxy` workflow for
  SDKs that cannot add Nimbus headers.
- Terraform states containing third-party or otherwise unsupported resources
  no longer crash the dashboard after import. The supported subset can be
  reviewed and imported explicitly; all-unsupported states remain read-only.
- The startup banner now reports the active PostgreSQL store selected through
  `NIMBUS_POSTGRES_AUTO_URL` instead of incorrectly describing its SQLite
  fallback configuration.
- Dashboard single-resource and select-all deletion now invokes app-scoped
  provider lifecycle cleanup for every built-in service. Table-backed AWS,
  Azure, and GCP resources clear their primary and dependent rows; EKS, RDS,
  AKS, Azure Functions, Cloud SQL, and GKE additionally remove persistent
  Docker children. Registry-canonical services remain a direct registry
  cleanup. Failures retain the resource for a visible retry instead of
  reporting success with orphaned state or a running container.
- Docker container removal is idempotent when a recorded child has already
  disappeared, so stale metadata cannot block resource cleanup.
- EKS, AKS, and GKE now start their K3s child with the privilege required for
  cgroup/container-runtime management on Docker Desktop and cgroup v2 hosts.
- Kubernetes clusters are reported as Docker-backed only after an in-container
  `/readyz` healthcheck passes. Failed children are logged, removed, and
  represented by the existing simulated fallback instead of a dead endpoint.
- K3s uses the pinned `rancher/k3s:v1.34.1-k3s1` image by default, with an
  explicit `NIMBUS_K3S_IMAGE` override for private and air-gapped registries.
- Docker conformance now verifies that EKS, AKS, and GKE child containers
  remain running and healthy rather than checking only resource metadata.
- App-level regressions now exercise real HTTP creation followed by bulk
  dashboard deletion of nested S3, Azure Blob, GCS, Pub/Sub, and Firestore
  state, in addition to simulated and opt-in live Docker lifecycle coverage.

### Verified

- Passed the complete Dockerized Go suite and both final-image delivery modes.
  Headless and dashboard-enabled packaged smokes each exercised the same
  authenticated 77-service, Terraform import, session/evidence, deletion,
  fidelity/replication, governance, and token-revocation path. Invalid gate
  values fail startup; Compose/offline Compose, Helm lint and both gate renders,
  shell syntax, Markdown boundaries, and the 12-test public-site image build
  also pass.
- The final runtime stage (not only the Go test target) boots `nimbus test`,
  verifies its bundled Go/OpenTofu tools and compatibility alias, preserves
  transparent test auth/environment injection, and runs the repository's
  executable S3 Terratest example against an isolated emulator.
- Passed every Go package, 77-service conformance (300 operations passing,
  zero failures), vet/build, focused race tests, dashboard/site tests and
  builds, synchronized OpenAPI, Compose/Helm/workflow/shell validation, and
  authenticated SQLite/PostgreSQL packaged-runtime smoke.
- The packaged smoke now validates and imports a mixed Terraform state,
  creates the supported resource, records the unsupported GitHub resource and
  safe diagnostics, and completes bulk cleanup.
- Passed real K3s readiness and persistent-container deletion, a two-replica
  PostgreSQL HA check, and a 5,000-request load gate at 815.0 requests/second
  with 240.7 ms p95.
- Passed a persisted `1.0.0` → `1.0.1` → `1.0.0` → `1.0.1` PostgreSQL
  rehearsal without losing three pre-existing resources, plus clean arm64 and
  amd64 emulator/site image scans.

## 1.0.0 — 2026-08-30

### Added

- Stable `nimbus.plugin/v1` public SDK and TLS-first out-of-process plugins,
  including dynamic custom-provider/service discovery.
- Workspace-scoped durable events, HMAC-SHA256 webhooks, retry delivery state,
  delivery inspection, and explicit redelivery.
- Persistent OpenAPI 3.x generated mocks with examples and deterministic
  schema synthesis.
- Reviewed, perfect fidelity replay promotion into deterministic conformance
  fixtures.
- 22 AWS P4/P5 services: Cognito, AppSync, Cloud Map, AppConfig, Backup,
  CloudTrail, Config, Resource Groups, Cloud Control, Inspector2,
  Organizations, Account, Bedrock, IoT, Scheduler, Transfer, Batch, Aurora
  DSQL, RDS Data API, S3 Tables, S3 Files, and classic WAF.
- Firestore official gRPC compatibility and a custom Nimbus KMS gRPC
  compatibility API.

### Changed

- Expanded the catalog from 55 to 77 services (63 AWS, 7 Azure, 7 GCP).
- Expanded conformance to 300 passing operations, zero failures, and four
  documented Docker-only skips.
- Promoted application, CLI, health, OpenAPI, Helm, manifests, dashboard,
  public site, and image examples to `1.0.0`.
- Completed the identity/directory, governance, fidelity/replication,
  Kubernetes/HA, licensing, support, signed distribution, and air-gap source
  contracts planned across the 0.x enterprise phases.

### Compatibility and operations

- Database changes are additive for SQLite and PostgreSQL.
- Auth, plugin loading, license enforcement, chaos, and external integrations
  remain opt-in; an unset configuration preserves open Community behavior.
- Existing provider endpoints, state, workspaces, tokens, pods, sessions, and
  exports remain compatible with 0.6.
- External Docker Hub/marketplace publication, customer production
  signatures, and staffed SLA operations are tracked outside the source tree
  and are not claimed by this release.

### Verified

- Passed the full source, race-sensitive, dashboard/site, conformance,
  OpenAPI, Helm, Compose, cross-architecture, and clean-image release gates.
- Passed authenticated packaged-runtime smoke tests on SQLite and PostgreSQL
  16, plus an explicit persisted `0.6.0` to `1.0.0` SQLite upgrade with state
  preservation and additive extension migrations.

## 0.6.0 — 2026-08-28

- Delivered Kubernetes operator/CRDs, HA feeds and cache invalidation,
  observability, multi-region and AWS partition behavior, distributed
  schedules, and AWS P2/P3 expansion to 55 services.

## [Unreleased] - 2026-11-19
### Changed
- **UI Redesign (Stitch Alignment)**:
  - Re-implemented public site (`apps/site`) landing page according to the Stitch design layout (`examples/stitch/code.html` and `DESIGN.md`).
  - Added custom Stitch surface color tokens (`surface-container-lowest: #0b0e15`, `surface-dim: #10131a`, `surface-container: #1d1f27`, etc.) and typography (Plus Jakarta Sans, Inter, JetBrains Mono).
  - Modernized `apps/emulator/dashboard` sidebar shell and overview cards with obsidian glassmorphic styling.
  - Enabled direct host port mapping `0.0.0.0:8082:8080` in `apps/site/compose.yaml` alongside Traefik `nimbus.docker.local`.

### Added
- **Docs Page Redesign & Light Mode System (Stitch MCP Alignment)**:
  - Redesigned documentation pages (`apps/site/src/pages/docs/DocsLayout.jsx`) using the Stitch aesthetic, with streamlined navigation, luminous active status indicators, and Stitch typography (`Plus Jakarta Sans`, `Inter`, `JetBrains Mono`).
  - Implemented and calibrated Light Mode across all surfaces:
    - Public Landing page (`apps/site/src/pages/Landing.jsx`)
    - Documentation layout & markdown body (`apps/site/src/pages/docs/DocsLayout.jsx` and `src/index.css`)
    - Operational Dashboard layout (`apps/emulator/dashboard/src/pages/dashboard/DashboardLayout.jsx` and `src/index.css`)
  - Configured persistent theme toggling using `localStorage['nimbus-theme']` with instant transitions and smooth theme switching.

## [1.2.0-beta.1] - 2026-11-22
### Changed
- **Beta Program Activated**:
  - Opened external beta cohort onboarding for design partner teams (`docs/BETA-COHORT-ONBOARDING.md`).
  - Pinned immutable release image: `ghcr.io/nimbus-emulator/emulator@sha256:bd434e6b2b3b172b198889f0d96a30841cb34794d7d73ba5d9aeeb35b2ae8912`.
  - Activated issue forms for structured feedback (`beta_feedback.yml`) and conformance discrepancies (`compatibility_report.yml`).
