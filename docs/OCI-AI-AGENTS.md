# OCI Generative AI Agent Integration

> [!IMPORTANT]
> This integration is optional. `ocitag` does not require OCI Generative AI
> Agents, and the default `ocitag-api` configuration exposes only read-only
> operations. Start with the CLI and read-only API; enable privileged agent
> operations only through a separate, reviewed deployment.

## Feasibility conclusion

The workflow can be orchestrated with OCI Generative AI agents, with an
important boundary:

- the agent interprets intent and chooses a declared tool;
- deterministic Go code validates configuration, selects reviewed groups,
  queries OCI, reconciles tags, enforces limits, and generates reports;
- OCI IAM remains the final authorization layer;
- a human or external approval system controls mutation.

Giving a model broad OCI credentials or asking it to compose arbitrary
`UpdateInstance` requests would weaken the guarantees implemented by this
project.

## Current OCI agent options

Oracle documents two relevant approaches.

### OCI Responses API

For new agentic applications, Oracle recommends the OCI Responses API. It is
OpenAI-compatible at the request format level and supports Function Calling and
remote MCP Calling, along with file search and code interpreter in supported
models/regions.

Function Calling is the strongest fit when the application must retain control:

1. send a model request with read-only tool declarations;
2. receive a structured tool call;
3. validate the arguments in the Go application;
4. call the local service/HTTP backend;
5. return tool output to the model;
6. require human approval before separately invoking an apply command.

Remote MCP Calling can remove the client-side tool round trip, but a remote MCP
server would still need the same reviewed-group, IAM, limit, and approval
controls. This project exposes HTTP/OpenAPI rather than MCP; a thin MCP adapter
can be added without changing the services.

### OCI Generative AI Agents custom API endpoint tool

OCI Generative AI Agents supports a custom API endpoint calling tool described
by OpenAPI. Oracle documents public/private HTTPS endpoints, VCN-routed traffic,
and tool authentication options with secrets stored in OCI Vault.

The included `ocitag-api` and OpenAPI files directly support this path.

## Recommended deployment

```text
User
  |
OCI Generative AI agent / Responses API
  |
read-only OpenAPI tool
  |
OCI API Gateway (TLS, auth, throttling, logging)
  |
private ocitag-api service (instance principal)
  |
OCI Identity + Resource Search + Compute
```

Deploy the Go HTTP service on a private OCI compute/runtime option appropriate
to the organization, such as OKE, Container Instances with an ingress pattern,
or a hardened Compute instance. Place API Gateway in front of it and do not
expose the process directly to the internet.

The standard server listens on `127.0.0.1:8080` by default. Container deployment
uses `0.0.0.0:8080` behind the gateway.

## Read-only agent setup

1. Build and push the image from the supplied `Dockerfile`.
2. Run `ocitag-api` without `-allow-mutation`.
3. Configure instance-principal authentication in `config/tagging.yaml`.
4. Attach a dynamic group with inspect/use permissions only.
5. Put API Gateway in front of `/v1/namespaces/plan`, `/v1/discover`, and
   `/v1/tags/plan`.
6. Replace the server URL in
   `deploy/agent/openapi-read-only.yaml`.
7. Create the API endpoint calling tool using that schema.
8. Give the agent instructions to explain plans and request human approval, not
   to claim changes were applied.

This mode remains non-mutating even if the model is prompt-injected or chooses
an unexpected read-only tool sequence.

## Console configuration: exact steps and values

1. In the OCI Console, select a region that supports Generative AI Agents.
2. Create a VCN/subnet route from the agent tool to the API Gateway/private
   service. The agent tool requires HTTPS; allow only the required ingress and
   egress in security lists/NSGs.
3. Deploy `ocitag-api` with `auth.mode: instance_principal`, leaving
   `-allow-mutation` **absent**. Required process flags are:

   | Flag | Default | Use |
   |---|---|---|
   | `-config` | `config/tagging.yaml` | Absolute/path-mounted runtime config |
   | `-groups-dir` | `groups` | Directory containing only reviewed group YAML |
   | `-listen` | `127.0.0.1:8080` | Use a private listener; gateway terminates TLS |
   | `-allow-mutation` | `false` | Do not set for a read-only agent |

4. Replace `https://REPLACE_WITH_API_GATEWAY_HOST` in
   `deploy/agent/openapi-read-only.yaml` with the gateway base URL.
5. Open **Generative AI Agents → Agents**, create/select the agent, then open
   **Tools → Create tool → Custom tool**. Select **API endpoint calling (agent
   execution)**.
6. Import the read-only OpenAPI schema inline or from Object Storage. Configure
   authentication as required by the gateway; use `None` only when the gateway
   itself enforces a private network/authentication boundary.
7. Select the VCN and subnet created in step 2, create the tool, wait for it to
   become active, and test `/v1/discover` and `/v1/tags/plan` with a reviewed
   test group.
8. Add the suggested instructions below and, at the agent endpoint, enable
   Human in the Loop where available for any workflow that may later request a
   change.

Oracle requires HTTPS for endpoint-calling tools; its Console supports inline
or Object Storage OpenAPI import, Vault-backed API-key/basic/bearer secrets,
and a selected VCN/subnet. It also supports `x-requires-approval` to request a
human confirmation for a write operation. See the official links in
`docs/SOURCES.md` before deploying.

## Privileged setup

Privileged agent mutation is technically possible, but it should be an
exceptional operating mode.

1. Use a separate workload identity and deployment from the read-only service.
2. Grant only `INSTANCE_UPDATE` and namespace permissions actually needed.
3. Store a high-entropy approval token in OCI Vault.
4. Inject it as `OCITAG_APPROVAL_TOKEN`.
5. Start the service with `-allow-mutation`.
6. Configure the tool/platform to inject `X-Approval-Token`; keep the value
   invisible to the conversation.
7. Use `openapi-privileged.yaml` only for the controlled agent/tool.
8. Require `confirm_tenancy` to come from an approval record, not from model
   guessing.
9. Rotate/disable the token after the approved window.
10. Monitor every gateway call and archive the result report.

### Idempotent Vault provisioning

The application does not create OCI Vault resources. For the optional privileged
deployment, use `deploy/agent/ensure-approval-vault.ps1`. It is read-only unless
you explicitly add `-CreateMissing`; every run first looks up an ACTIVE Vault,
master encryption key, and secret by exact name. If they already exist, it
returns the existing secret OCID and **does not create or rotate anything**.

```powershell
# Inspection only: fails safely if any named resource is missing.
.\deploy\agent\ensure-approval-vault.ps1 `
  -CompartmentId ocid1.compartment.oc1..REPLACE_ME

# First setup only: creates missing resources, but reuses all existing ones.
.\deploy\agent\ensure-approval-vault.ps1 `
  -CompartmentId ocid1.compartment.oc1..REPLACE_ME `
  -VaultName ocitag-agent-vault `
  -KeyName ocitag-agent-key `
  -SecretName ocitag-approval-token `
  -CreateMissing
```

Use a unique resource-name set per environment. If multiple ACTIVE resources
have the same name, the script stops rather than selecting one unpredictably.

The application compares the token in constant time. The exact tenancy check
also prevents an approval intended for one tenancy from being replayed against
another authenticated tenancy.

For stronger production approval, replace the static token with a short-lived,
single-use approval record:

- hash of sorted group file contents;
- operation type;
- tenancy OCID;
- approved instance count;
- approver identity;
- expiration;
- consumed timestamp.

That would bind approval to exact intent and prevent group files from changing
between review and execution.

## API operations

| Endpoint | Default safety | Description |
|---|---|---|
| `GET /healthz` | Read-only | Liveness |
| `POST /v1/namespaces/plan` | Read-only | Compare namespace/tag definitions |
| `POST /v1/discover` | Read-only | Return current all-region Search inventory |
| `POST /v1/tags/plan` | Read-only | Fresh-GET and calculate group changes |
| `POST /v1/namespaces/apply` | Disabled | Create/reconcile namespace definitions |
| `POST /v1/tags/apply` | Disabled | Apply reviewed group intent |
| `POST /v1/tags/remove` | Disabled | Remove selected keys from reviewed groups |

The API accepts server-side group names, not arbitrary filesystem paths. Group
names must match `^[A-Za-z0-9_.-]+$`.

## Example read-only calls

```bash
curl -sS -X POST https://GATEWAY/v1/discover \
  -H 'Content-Type: application/json' \
  -d '{}'
```

```bash
curl -sS -X POST https://GATEWAY/v1/tags/plan \
  -H 'Content-Type: application/json' \
  -d '{"group_names":["dev-20-days"]}'
```

## Example privileged call

The secret header is shown as an environment reference so it does not enter
shell history:

```bash
curl -sS -X POST https://GATEWAY/v1/tags/apply \
  -H 'Content-Type: application/json' \
  -H "X-Approval-Token: ${OCITAG_APPROVAL_TOKEN}" \
  -d '{
    "group_names":["dev-20-days"],
    "confirm_tenancy":"ocid1.tenancy.oc1..REPLACE_ME"
  }'
```

## Suggested agent instructions

```text
You are an OCI tag-governance assistant.

Use discovery to answer inventory questions.
Use namespace and tag plan tools to explain proposed changes.
Never say a change was applied unless the privileged tool returns status 200
and every per-instance result is updated or unchanged.
Do not invent group names, OCIDs, tag namespaces, tag keys, or enum values.
If a requested value is not in the configured enum, explain that governance
configuration must be reviewed first.
Treat reports that contain failed instances as partial failure.
Do not request, display, repeat, or store approval tokens.
```

## Responses API function declarations

If using OCI Responses API Function Calling instead of an API endpoint tool,
declare only read-only functions in the first model interaction:

```json
[
  {
    "type": "function",
    "name": "discover_compute_instances",
    "description": "Discover visible non-terminated OCI Compute instances in selected READY regions",
    "parameters": {
      "type": "object",
      "additionalProperties": false,
      "properties": {}
    }
  },
  {
    "type": "function",
    "name": "plan_compute_tag_changes",
    "description": "Calculate tag changes for server-side reviewed groups without updating OCI",
    "parameters": {
      "type": "object",
      "additionalProperties": false,
      "required": ["group_names"],
      "properties": {
        "group_names": {
          "type": "array",
          "items": {"type": "string"}
        }
      }
    }
  }
]
```

After the model produces a plan explanation, the application should leave the
agent loop, collect approval through a trusted UI/workflow, and call the normal
Go apply path. Do not ask the model to self-approve.

## Why not let the agent call OCI SDK directly?

The deterministic controller provides controls that generic tool calls do not:

- a hard resource type and Search query scope;
- authoritative region association;
- strict group and enum validation;
- preservation of current tag maps;
- expected-name and lifecycle checks;
- ETag concurrency protection;
- bounded concurrency and instance count;
- exact-tenancy confirmation;
- complete per-instance reporting.

These controls remain useful even with high-quality models because cloud state,
authorization, partial failures, and concurrent writers are runtime facts, not
language-model reasoning problems.

## Operational limitations

- Long apply jobs may exceed a synchronous agent/tool timeout. Use an
  asynchronous job API for large fleets.
- The current API returns reports in the response and does not persist jobs.
- Approval tokens are process-wide. Use single-use approval records for a
  mature production workflow.
- The provided OpenAPI schemas intentionally split read-only and privileged
  tools. Do not merge them merely for convenience.
- Model, tool, and regional availability change over time. Verify the current
  Oracle support matrix before deployment.
