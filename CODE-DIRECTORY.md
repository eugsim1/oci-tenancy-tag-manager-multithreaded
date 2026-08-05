# Code directory

This document describes the source layout for OCI Tenancy Tag Manager
`v0.2.0`. Paths are relative to the repository root.

```text
oci-tenancy-tag-manager-multithreaded/
├── cmd/
│   ├── ocitag/
│   │   ├── main.go
│   │   └── main_test.go
│   └── ocitag-api/
│       └── main.go
├── config/
│   ├── tagging.yaml
│   └── namespaces.yaml
├── deploy/
│   └── agent/
│       ├── ensure-approval-vault.ps1
│       ├── openapi-read-only.yaml
│       └── openapi-privileged.yaml
├── docs/
│   ├── diagrams/
│   │   ├── oci-optional-agent-integration.svg
│   │   ├── oci-tag-governance-architecture.drawio
│   │   ├── oci-tag-governance-architecture.png
│   │   ├── oci-tag-governance-architecture.svg
│   │   ├── oci-tag-governance-sdd-flow.drawio
│   │   ├── oci-tag-governance-sdd-flow.png
│   │   └── oci-tag-governance-sdd-flow.svg
│   ├── OCI-AI-AGENTS.md
│   ├── SDD.md
│   ├── SOURCES.md
│   └── TEST-CASES.md
├── groups/
│   ├── dev-20-days.example.yaml
│   └── shared-forever.example.yaml
├── internal/
│   ├── agentapi/
│   │   ├── server.go
│   │   └── server_test.go
│   ├── files/
│   │   ├── files.go
│   │   └── files_test.go
│   ├── model/
│   │   ├── config.go
│   │   ├── config_test.go
│   │   └── group.go
│   ├── oci/
│   │   ├── namespaces.go
│   │   ├── namespaces_test.go
│   │   └── runtime.go
│   ├── service/
│   │   ├── apply.go
│   │   ├── apply_test.go
│   │   ├── discovery.go
│   │   ├── discovery_test.go
│   │   ├── namespaces.go
│   │   └── namespaces_test.go
│   └── tags/
│       ├── reconcile.go
│       └── reconcile_test.go
├── policies/
│   ├── dynamic-group-policy.txt
│   └── operator-policy.txt
├── .dockerignore
├── .gitignore
├── DISCLAIMER.md
├── Dockerfile
├── Makefile
├── README.md
├── go.mod
└── go.sum
```

## Directory responsibilities

| Path | Responsibility |
|---|---|
| `cmd/ocitag` | Operator CLI for validation, namespace reconciliation, discovery, planning, applying, and removing tags. |
| `cmd/ocitag-api` | Optional HTTP backend for OCI Generative AI Agent/OpenAPI integration. |
| `config/tagging.yaml` | Authentication, discovery, safety limits, and reference to the external namespace definition file. |
| `config/namespaces.yaml` | Versioned OCI defined-tag namespaces, keys, descriptions, and allowed enum values. |
| `deploy/agent` | Optional agent OpenAPI schemas and idempotent Vault provisioning helper. |
| `docs` | Software design, test plan, official sources, agent configuration, and architecture diagrams. |
| `groups` | Reviewed example instance groups containing desired tag changes. |
| `internal/agentapi` | Read-only/mutation HTTP routes, approval-token validation, and request safeguards. |
| `internal/files` | Strict YAML loading, external namespace-file resolution, group loading, and atomic report writing. |
| `internal/model` | Versioned configuration, group, inventory, instance-state, and report models. |
| `internal/oci` | OCI Go SDK adapters for Identity, Resource Search, and Compute. |
| `internal/service` | Bounded-concurrent namespace, discovery, plan, apply, and remove orchestration. |
| `internal/tags` | Pure tag-map reconciliation that preserves unrelated tags. |
| `policies` | Starting IAM policy examples for operators and instance-principal deployments. |

## Main execution flow

```text
config/tagging.yaml
        │
        ├── loads config/namespaces.yaml
        │
        ▼
internal/files + internal/model
        │
        ▼
internal/service
        │
        ├── internal/tags (deterministic reconciliation)
        └── internal/oci  (OCI SDK operations)
        │
        ├── cmd/ocitag     (CLI)
        └── cmd/ocitag-api (optional agent API)
```

Generated binaries, inventories, reports, discovered groups, credentials, OCI
configuration files, and approval-token values are runtime artifacts and must
not be committed to the repository.
