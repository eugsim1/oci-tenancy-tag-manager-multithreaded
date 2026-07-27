# Software Design Description

## 1. Scope

The system governs defined and free-form tags on OCI Compute instances across
selected tenancy regions. It creates/reconciles the tag schema, discovers
instances, materializes review files, calculates changes from fresh instance
state, applies approved changes, removes selected keys, and records the outcome.

Out of scope:

- deletion of tag namespaces or tag definitions;
- resource deletion based on `days_keep`;
- tagging non-Compute resource types;
- an atomic transaction across instances or regions;
- automatic rollback of arbitrary historical values;
- storing credentials or approval tokens in project files.

## 2. Design goals

1. Preserve tags not owned by the current operation.
2. Make all cloud mutations explicit and reviewable.
3. Detect stale resource identity and concurrent updates.
4. Discover all subscribed regions rather than assuming one region.
5. Separate deterministic policy enforcement from optional LLM orchestration.
6. Keep core logic testable without OCI credentials.
7. Produce deterministic, machine-readable evidence for every run.

## 3. Component model

| Component | Responsibility |
|---|---|
| `model` | Versioned configuration, group, inventory, state, and report types |
| `files` | Strict YAML decoding, glob resolution, overlap detection, atomic YAML/JSON output |
| `tags` | Pure clone/set/remove/preserve reconciliation |
| `service.DiscoverWithParallelism` | Bounded concurrent region selection/search, serial per-region pagination, OCID deduplication, stable sorting |
| `service.EnsureNamespacesWithParallelism` | Bounded concurrent reconciliation of independent namespaces; namespace creation precedes its tag creation |
| `service.ApplyGroups` | Fresh reads, guards, reconciliation, dry-run/apply, ETag retries, report aggregation |
| `oci.Runtime` | Authentication and OCI Identity, Search, and Compute SDK adapters |
| `ocitag` | Operator CLI and explicit confirmation gates |
| `agentapi` | OpenAPI-friendly HTTP boundary with mutation disablement and approval checks |
| `ocitag-api` | OCI-hostable composition root for the agent backend |

The core services depend on small interfaces rather than SDK clients. Tests use
fakes at those boundaries. The OCI adapter is intentionally thin and contains
no policy decisions.

## 4. Data model

### Configuration

The configuration is versioned and defines:

- authentication mode and seed region;
- optional explicit tenancy OCID;
- one or more namespace specifications;
- enum-backed tag definitions;
- Search query and region filters;
- pagination, concurrency, size, and conflict-retry limits.

Unknown YAML fields fail validation. This prevents a misspelled safety field from
silently taking its zero value.

### Inventory

Inventory is evidence from OCI Search:

- instance OCID;
- region;
- compartment;
- display name;
- lifecycle state;
- availability domain;
- indexed tag snapshot.

The tag snapshot is informative only. Apply uses `GetInstance`.

### Group

A group combines:

- reviewed instance references;
- optional expected display names;
- defined/free-form key-value pairs to set;
- defined/free-form keys to remove.

An OCID may not appear twice within a group or across selected group files.
Set/remove collisions are invalid.

### Report

Each result records:

- source group;
- OCID, region, and current display name;
- status: `unchanged`, `planned`, `updated`, or `failed`;
- error message when failed;
- before/after defined and free-form maps.

Reports can contain organization metadata and must be protected accordingly.

## 5. Main algorithms

### Namespace reconciliation

For every configured namespace:

1. list namespaces in the configured/root compartment;
2. match name case-insensitively;
3. plan/create if absent;
4. update description or reactivate if drifted;
5. list tag keys;
6. retrieve each full tag definition to inspect the validator;
7. plan/create missing keys;
8. reconcile description, retired state, cost tracking, and enum value set.

Namespace and tag deletion is deliberately unsupported because it has a broader
blast radius than applying/removing a tag from selected instances.

### Regional discovery

1. Call `ListRegionSubscriptions`.
2. Keep subscriptions with status `READY`.
3. Apply include/exclude filters.
4. Set the Resource Search client region for each selected region.
5. Run the structured query concurrently across regions, bounded by `safety.parallelism`, using a page size no greater than 1,000.
6. Follow every `opc-next-page`.
7. Ignore non-instance results and empty identifiers.
8. Deduplicate by OCID.
9. Sort by region, display name, and OCID.

If Search permissions are incomplete, the inventory is incomplete by design.

### Tag reconciliation

Given current maps `D` and `F`:

1. deep-clone `D` at namespace/key depth;
2. clone `F`;
3. for every desired defined tag, create the namespace map if absent and assign
   the value;
4. assign desired free-form values;
5. delete only named defined keys and remove an empty namespace map;
6. delete only named free-form keys;
7. compare normalized current and result maps.

The function never mutates its inputs.

### Plan/apply

For each instance:

1. create/reuse a Compute client for the recorded region;
2. call `GetInstance`;
3. compare optional expected display name;
4. reject `TERMINATING` or `TERMINATED`;
5. reconcile tags;
6. return `unchanged` if maps are equal;
7. return `planned` in dry-run mode;
8. call `UpdateInstance` with both complete merged maps and `If-Match`;
9. if OCI returns 412, re-read and repeat from step 2;
10. stop after the configured retry bound;
11. record `updated` or `failed`.

Workers are bounded by `safety.parallelism`. Output order remains group/file
order because results are written to preassigned indexes.

## 6. Safety and security

### Mutation gates

CLI:

- `apply` and `remove` require `--execute`;
- mutation commands require an exact authenticated tenancy OCID;
- namespace apply uses the same exact-tenancy gate.

Agent API:

- mutation endpoints are disabled unless the process starts with
  `-allow-mutation`;
- startup fails if mutation is enabled without a secret;
- each mutation requires an exact tenancy confirmation;
- approval-token comparison is constant-time;
- unknown JSON fields and bodies over 1 MiB are rejected;
- server-side group names cannot contain path separators;
- response caching is disabled and security headers are set.

The approval token is a secondary application control, not a replacement for
OCI IAM, API Gateway authorization, private networking, TLS, or Vault.

### Least privilege

Separate runtime identities are preferable:

- a discovery/planning identity with inspect access;
- an apply identity with `INSTANCE_UPDATE`;
- a governance identity with tag-namespace management.

The supplied all-tenancy examples are convenient starting points. Narrow to
compartments and dedicated dynamic groups in production.

### Threat considerations

| Threat | Control |
|---|---|
| LLM invents an OCID | Only server-side reviewed group names are accepted by the agent API |
| Prompt injection asks for mutation | Mutation endpoint disabled by default; IAM and approval remain authoritative |
| Stale Search tags | Fresh `GetInstance` before plan/apply |
| Concurrent tag writer | ETag, HTTP 412 re-read/reconcile, bounded retry |
| Replacement-style update deletes tags | Clone and send full current merged maps |
| Wrong resource after rename/reuse concern | OCID plus optional expected display name |
| Excessive tenancy blast radius | `max_instances`, reviewed groups, exact tenancy, bounded parallelism |
| Secret disclosure | Environment/Vault injection; token omitted from tool arguments and logs |
| Path traversal through agent request | Restricted group-name grammar and `filepath.Base` check |
| Partial failure | Per-instance report and non-zero error |

## 7. Failure behavior

- Configuration/group errors stop before OCI mutation.
- Region-list or Search failure stops discovery; no partial inventory is written.
- Namespace reconciliation stops on the first OCI failure and returns actions
  already attempted.
- Apply continues across instances so the report contains all reachable results.
- Any failed instance makes the command return non-zero after the report is
  written.
- A worker does not retry authorization, validation, not-found, or general
  service failures; the OCI SDK's standard retry policy still covers supported
  transient failures.
- Only optimistic-concurrency conflicts trigger application-level re-read and
  reconciliation.

## 8. Observability

The CLI prints only status counts and the report location; it does not print
approval tokens or credentials.

Recommended production additions:

- forward API access logs from API Gateway;
- emit application logs to OCI Logging;
- archive reports to a restricted Object Storage bucket with retention policy;
- alert on failed/partial runs, repeated 412 conflicts, or a discovered count
  that changes materially;
- attach an operator/request correlation ID at API Gateway;
- record image digest and source revision with every deployment.

## 9. Scalability

Search pages contain at most 1,000 resources. Discovery, independent namespace
reconciliation, and apply use bounded workers controlled by
`safety.parallelism`; pagination remains serial within each region. The runtime
caches one client per region.

For very large tenancies:

- raise `max_instances` only after measuring inventory;
- split groups by compartment, environment, or wave;
- keep parallelism conservative to avoid service throttling;
- schedule plans separately from applies;
- add a durable job queue and report store behind `ocitag-api`;
- do not turn a long, multi-thousand-instance apply into one synchronous agent
  tool call.

## 10. Test strategy

Automated tests do not require OCI:

| Layer | Tests |
|---|---|
| Model | version, duplicate values, query scope, region overlap, case behavior |
| Files | delivered config/examples, strict unknown fields, output directory creation |
| Tags | set, update, remove, preserve, nil normalization, input immutability |
| Discovery | READY selection, include filters, pagination, deduplication, unavailable region |
| Namespaces | dry-run, create, drift update, unchanged enum order |
| Apply | dry-run, preservation, display guard, max limit, conflict retry |
| Agent API | health/security headers, read-only plan, disabled mutation, bad token, wrong tenancy, remove payload, unknown field |

Recommended preproduction acceptance:

1. create a dedicated compartment and two disposable instances in two regions;
2. attach unrelated defined and free-form tags;
3. create the governance namespace in plan mode, then apply;
4. discover and verify both OCIDs;
5. plan a group and inspect before/after maps;
6. concurrently add a tag between GET and update to exercise 412 handling;
7. apply and verify unrelated tags remain;
8. remove only one governance key and verify all other tags;
9. test an unauthorized compartment and confirm the inventory/report behavior;
10. delete only disposable test resources through a separate approved process.

## 11. Diagrams

![SDD execution flow](diagrams/oci-tag-governance-sdd-flow.svg)

Both `.drawio` sources are editable, and SVG/PNG versions are supplied for
review. The service icons come from Oracle's official OCI architecture toolkit.
