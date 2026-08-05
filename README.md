# OCI Tenancy Tag Manager

`ocitag` is a Go toolkit for governing tags on every OCI Compute instance that
the authenticated principal can see, across every selected READY region
subscription in a tenancy.

> [!IMPORTANT]
> **Disclaimer:** This is an independent personal project. It is not an Oracle
> product and is not affiliated with, sponsored by, supported by, or endorsed
> by Oracle Corporation. Use it entirely at your own risk. Review the source
> code, IAM policies, generated plans, and OCI API changes in a non-production
> environment before using it against production resources. Oracle and OCI
> product names and trademarks belong to their respective owners.

> [!CAUTION]
> OCI Generative AI Agent integration is optional and disabled by default. The
> CLI works without an agent. Do not enable the privileged agent API until its
> IAM, network boundary, Vault secret, approval workflow, and test plan have
> been reviewed.

It provides:

- idempotent creation/reconciliation of defined-tag namespaces and enum tag keys;
- bounded-concurrent all-region Compute discovery with OCI Search and full pagination;
- YAML inventory and reviewable server-group files;
- dry-run planning before mutation;
- safe apply/update behavior that preserves unrelated tags;
- explicit tag removal;
- ETag-based optimistic concurrency and bounded conflict retries;
- per-instance JSON audit reports;
- a read-only-by-default HTTPS backend for OCI Generative AI agent tools;
- unit and HTTP-handler tests for the deterministic logic.

No OCI resources have been changed by this delivered project. The example OCIDs
are placeholders, and all mutation paths require explicit acknowledgement.

## Recommendation: defined tags

The delivered [namespace definitions file](config/namespaces.yaml) uses the
defined-tag namespace `ServerGovernance` with these enum-backed tag keys:

| Namespace | Tag key | Allowed values |
|---|---|---|
| `ServerGovernance` | `Region` | `Jeddah`, `Riyadh` |
| `ServerGovernance` | `Environment` | `Non-Production`, `Production`, `Shared` |
| `ServerGovernance` | `Application` | `CRM`, `Corebanking`, `DigitalPlatform`, `DataManagement`, `Networking`, `Devops`, `Security` |
| `ServerGovernance` | `Database` | `PostgreSQL`, `Exadata` |

An OCI namespace is a container for tag keys; values do not belong directly to
the namespace. The main [configuration](config/tagging.yaml) loads the separate
definitions file through `tag_namespaces_file: namespaces.yaml`, resolved
relative to the main config. The definition file must contain `version: 1` and
`tag_namespaces:`. Inline `tag_namespaces` remain supported, but cannot be
combined with `tag_namespaces_file`.

Defined tags are the better choice here because OCI supports predefined enum
values, IAM controls at the namespace level, tag defaults, and consistent
reporting. Oracle describes free-form tags as limited and recommends them mainly
for trying tagging or ad-hoc use. Keep free-form tags for temporary metadata such
as `migration-wave=wave-1`, not for governed environment or retention values.

These tags are metadata only. They do not enact retention, cleanup, or changes
to any resource by themselves.

## Architecture

The editable diagrams use service icons from Oracle's official OCI draw.io
architecture toolkit.

![OCI tag governance architecture](docs/diagrams/oci-tag-governance-architecture.svg)

### Software design flow

The SDD flow below shows the guarded lifecycle from regional discovery and
human-reviewed grouping through planning, optimistic-concurrency updates, and
auditable removal.

![OCI tag governance SDD flow](docs/diagrams/oci-tag-governance-sdd-flow.svg)

![Optional OCI Generative AI Agent integration](docs/diagrams/oci-optional-agent-integration.svg)

- [Editable architecture diagram](docs/diagrams/oci-tag-governance-architecture.drawio)
- [PNG architecture preview](docs/diagrams/oci-tag-governance-architecture.png)
- [Editable SDD flow diagram](docs/diagrams/oci-tag-governance-sdd-flow.drawio)
- [SVG SDD flow](docs/diagrams/oci-tag-governance-sdd-flow.svg)
- [Software design description](docs/SDD.md)
- [Optional OCI Generative AI Agent configuration guide](docs/OCI-AI-AGENTS.md)
- [Non-production test cases and example OCIDs](docs/TEST-CASES.md)
- [Oracle / OCI disclaimer](DISCLAIMER.md)

## Prerequisites

- Go 1.24 or newer.
- An OCI SDK configuration profile, or an OCI runtime that supports instance
  principal authentication.
- IAM permission to inspect Compute instances in scope.
- `INSTANCE_UPDATE` permission to apply or remove tags.
- Permission to use the defined-tag namespace.
- Additional tag-namespace management permission only for the `namespaces
  --execute` command.

The project pins OCI Go SDK `v65.117.1`. Go's toolchain selection can download a
compatible Go toolchain automatically when `GOTOOLCHAIN=auto`.

## Quick start

From the project root:

```bash
go test ./...
go build -o bin/ocitag ./cmd/ocitag
```

Edit [config/tagging.yaml](config/tagging.yaml), especially the authentication
region/profile and `safety.max_instances`.

Validate configuration and example groups without contacting OCI:

```bash
./bin/ocitag validate \
  --config config/tagging.yaml \
  --groups "groups/*.example.yaml"
```

Plan namespace changes:

```bash
./bin/ocitag namespaces --config config/tagging.yaml
```

Create or reconcile the namespace and enum definitions:

```bash
./bin/ocitag namespaces \
  --config config/tagging.yaml \
  --execute \
  --confirm-tenancy ocid1.tenancy.oc1..REPLACE_ME
```

Discover every non-terminated Compute instance in all READY subscribed regions
and create a review template per region:

```bash
./bin/ocitag discover \
  --config config/tagging.yaml \
  --out inventory/instances.yaml \
  --groups-dir groups/discovered
```

Review the generated files. Split or copy instances into intent-based groups,
then add the `set` and/or `remove` blocks. A server OCID can appear in only one
selected group file for a run; the loader rejects ambiguous overlap.

Dry-run current state against a reviewed group:

```bash
./bin/ocitag plan \
  --config config/tagging.yaml \
  --groups "groups/discovered/*.yaml" \
  --report reports/plan.json
```

Only after reviewing the report, apply:

```bash
./bin/ocitag apply \
  --config config/tagging.yaml \
  --groups "groups/discovered/*.yaml" \
  --report reports/apply.json \
  --execute \
  --confirm-tenancy ocid1.tenancy.oc1..REPLACE_ME
```

## Commands

### `validate`

Strictly decodes YAML, rejects unknown fields, checks enum values, validates
instance OCID shape, detects duplicate instances, and enforces configuration
limits. It is the only fully offline command.

### `namespaces`

Reads current namespaces and tag definitions from OCI.

- Without `--execute`, reports `plan-create`, `plan-update`, or `unchanged`.
- With `--execute`, creates missing namespaces/tag keys, reactivates retired
  definitions, and reconciles descriptions, enum values, and cost-tracking
  settings.
- A mutation also requires the exact authenticated tenancy OCID through
  `--confirm-tenancy`.

Namespace administration is sent to the tenancy home region. The initial SDK
region only needs to be a usable subscription so the tool can discover the home
region.

### `discover`

1. Lists tenancy region subscriptions.
2. Selects READY regions using `include_regions` and `exclude_regions`.
3. Creates a regional OCI Search client for each region.
4. Runs the configured structured query concurrently across regions (with pagination serial within each region).
5. Deduplicates OCIDs and writes a deterministically sorted YAML inventory.

OCI Search is regional and returns only resources visible to the caller. An
empty `include_regions` list means all READY region subscriptions, not all
commercial OCI regions.

The default query is:

```text
query instance resources where lifecycleState != 'TERMINATED'
```

This covers OCI Compute VM and bare metal instances represented by the Search
resource type `instance`. It does not mean every managed database node,
Kubernetes worker abstraction, or non-Compute "server" in every OCI service.
Add separate resource-specific adapters if those are also in scope.

### `plan`

For every reviewed instance, `plan`:

1. creates a Compute client in the instance's recorded region;
2. calls `GetInstance` to obtain current tags and ETag;
3. verifies an optional expected display name;
4. rejects terminating/terminated instances;
5. clones both tag maps;
6. sets or updates only requested keys;
7. removes only explicitly requested keys;
8. preserves every unrelated tag;
9. writes a JSON report without calling `UpdateInstance`.

Search's indexed tag view is never used as the update source of truth.

### `apply`

`apply` performs the same fresh read and reconciliation as `plan`, then sends
the complete merged maps through `UpdateInstance`. Since OCI tag maps are
replacement-style fields, this read/merge/write behavior is what preserves
existing tags.

The update includes the ETag in `If-Match`. On HTTP 412, the tool re-reads the
instance, merges against the new current state, and retries up to
`safety.conflict_retries`. This protects tags added concurrently by another
operator or service.

Required safeguards:

- `--execute`;
- exact `--confirm-tenancy`;
- reviewed group files;
- `safety.max_instances`;
- bounded `safety.parallelism`;
- current display-name check when supplied;
- per-instance report and non-zero exit if any instance fails.

The run is not a cross-region transaction. Some instances may succeed while
others fail; use the report as the authoritative result.

`safety.parallelism` is the common worker limit for regional discovery,
independent namespace reconciliation, and instance plan/apply/remove work. It
does not parallelize dependent OCI pagination or create a tag before its
namespace exists.

### `remove`

There are two safe removal patterns.

For a dry run, add explicit removals to a group and run `plan`:

```yaml
remove:
  defined:
    - namespace: ServerGovernance
      key: Database
  freeform:
    - legacy-retention
```

For execution without editing group intent, select the instance groups and keys:

```bash
./bin/ocitag remove \
  --config config/tagging.yaml \
  --groups "groups/dev.yaml" \
  --defined ServerGovernance.Environment \
  --defined ServerGovernance.Database \
  --freeform migration-wave \
  --report reports/remove.json \
  --execute \
  --confirm-tenancy ocid1.tenancy.oc1..REPLACE_ME
```

This removes only the named keys and preserves all others. Deleting a defined
tag definition from OCI IAM is intentionally not part of this tool: Oracle can
remove that key from every tagged resource, which is a much broader operation.

## Group-file format

```yaml
version: 1
name: dev-20-days
description: Development instances retained for 20 days

instances:
  - ocid: ocid1.instance.oc1.eu-paris-1.REPLACE_ME
    region: eu-paris-1
    expected_display_name: dev-api-01

set:
  defined:
    ServerGovernance:
      Region: Jeddah
      Environment: Non-Production
      Application: DigitalPlatform
      Database: PostgreSQL
  freeform:
    migration-wave: wave-1

remove:
  defined:
    - namespace: OldNamespace
      key: old_key
  freeform:
    - obsolete-key
```

Quote numeric-looking enum values in YAML. Defined tag namespace/key matching is
case-insensitive in validation, while enum values remain case-sensitive.

## Authentication

### Local OCI profile

```yaml
auth:
  mode: config_file
  config_file: ""
  profile: DEFAULT
  region: eu-paris-1
```

An empty `config_file` uses the normal `~/.oci/config` location. Do not commit
private keys, session tokens, or OCI configuration files.

### Instance principal

```yaml
auth:
  mode: instance_principal
  region: eu-paris-1
```

Use a narrowly scoped dynamic group and policies. Starting examples are in
[policies/dynamic-group-policy.txt](policies/dynamic-group-policy.txt).

## IAM policy examples

See:

- [operator policy](policies/operator-policy.txt)
- [dynamic-group policy](policies/dynamic-group-policy.txt)

Treat these as starting points. Prefer compartment scope over tenancy scope when
your operating model permits it. Search results are permission-filtered, so an
incomplete IAM scope produces an incomplete inventory rather than an omniscient
tenancy list.

## OCI Generative AI agents

Yes, an OCI AI agent can orchestrate these steps, but the model should call a
deterministic tool rather than receive raw OCI credentials or construct OCI
updates itself.

The included `ocitag-api` server exposes:

- namespace plan;
- discovery;
- tag plan;
- optional namespace apply;
- optional tag apply;
- optional tag removal.

Mutation is disabled unless `-allow-mutation` is set. Even then, a request must
carry an exact tenancy confirmation and an approval token from
`OCITAG_APPROVAL_TOKEN`. The token belongs in OCI Vault or the tool authentication
layer and must never be placed in a prompt.

Read [OCI-AI-AGENTS.md](docs/OCI-AI-AGENTS.md) for the implementation and
deployment choices. Two OpenAPI documents are supplied:

- [recommended read-only tool](deploy/agent/openapi-read-only.yaml)
- [optional privileged tool](deploy/agent/openapi-privileged.yaml)

## Running the agent tool backend

Read-only:

```bash
go run ./cmd/ocitag-api \
  -config config/tagging.yaml \
  -groups-dir groups \
  -listen 127.0.0.1:8080
```

Privileged mode should be temporary and protected by API Gateway, private
networking, TLS, OCI IAM, and Vault:

```bash
export OCITAG_APPROVAL_TOKEN='REPLACE_WITH_A_SECRET_FROM_VAULT'
go run ./cmd/ocitag-api \
  -config config/tagging.yaml \
  -groups-dir groups \
  -listen 0.0.0.0:8080 \
  -allow-mutation
```

The standard HTTP server is suitable behind OCI API Gateway on a private
container/OKE/Compute endpoint. The included [Dockerfile](Dockerfile) builds a
non-root, static runtime image.

## Build and test

```bash
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/ocitag
go build ./cmd/ocitag-api
```

The test suite covers:

- configuration defaults and unsafe/ambiguous input;
- enum validation and case behavior;
- strict YAML decoding and delivered examples;
- tag merge/update/remove semantics and input immutability;
- regional selection, pagination, deduplication, and templates;
- namespace create/update/no-op planning;
- dry-run, apply, instance limits, expected-name guards;
- ETag conflict retry with preservation of a concurrent tag;
- API mutation disablement, token and tenancy checks;
- request schema rejection and removal payloads.

No live-tenancy integration test runs automatically. That would require OCI
credentials and could mutate resources. A recommended preproduction acceptance
plan is in [SDD.md](docs/SDD.md).

## Project layout

See [CODE-DIRECTORY.md](CODE-DIRECTORY.md) for the complete current file tree,
directory responsibilities, and execution flow.

```text
cmd/ocitag/              CLI
cmd/ocitag-api/          agent tool HTTP server
config/                  tag/discovery/safety configuration
groups/                  reviewed group examples
internal/agentapi/       HTTP API and approval guard
internal/files/          strict YAML and atomic report output
internal/model/          configuration, inventory, groups, reports
internal/oci/            OCI Go SDK adapters
internal/service/        discovery, namespace, apply orchestration
internal/tags/           pure tag reconciliation
deploy/agent/            agent OpenAPI schemas
docs/                    design, agent guidance, diagrams, sources
policies/                IAM policy starting points
```

## Important limitations

- This project has not authenticated to your tenancy, so it has not verified
  your actual region subscriptions, namespace state, instance count, or IAM
  policy behavior.
- Search indexing can lag. A fresh `GetInstance` before every plan/apply is the
  mitigation for tags, lifecycle, and display name.
- Defined-tag creation is asynchronous at the service level. In a newly created
  namespace, wait until definitions are ACTIVE before a large tagging run if OCI
  returns a transient validation error.
- Apply is best-effort across instances, not atomic.
- Defined-tag values are governance metadata; they do not by themselves enact cleanup.
- Reports contain tag metadata. Store them as operational records and avoid
  putting confidential information in tags, descriptions, or friendly names.

## Official references

The documentation decisions are tied to Oracle sources listed in
[SOURCES.md](docs/SOURCES.md), including tagging, Search query syntax, Go SDK,
OCI Generative AI agent tooling, and the official diagram toolkit.
