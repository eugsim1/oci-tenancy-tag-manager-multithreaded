# Non-production test cases

Every OCID below is fictional and non-routable. They retain OCI prefixes only
so local validation exercises the same parser path as real input. Never run an
apply/remove command against production with an example group.

| Purpose | Example |
|---|---|
| Test tenancy | `ocid1.tenancy.oc1..testonlyexampletenancy0000000000000000000000000000` |
| Paris test instance | `ocid1.instance.oc1.eu-paris-1.testonlyparis000000000000000000000000000` |
| Frankfurt test instance | `ocid1.instance.oc1.eu-frankfurt-1.testonlyfrankfurt0000000000000000000000` |

## 1. Offline group validation

```yaml
version: 1
name: test-dev
description: Non-production test group; fictional OCID only
instances:
  - ocid: ocid1.instance.oc1.eu-paris-1.testonlyparis000000000000000000000000000
    region: eu-paris-1
    expected_display_name: test-dev-api-01
set:
  defined:
    ServerGovernance:
      Region: Jeddah
      Environment: Non-Production
      Application: DigitalPlatform
      Database: PostgreSQL
  freeform:
    test-case: offline-validation
```

Save as `groups/test-dev.yaml` and run:

```bash
ocitag validate --config config/tagging.yaml --groups "groups/test-dev.yaml"
```

Expected: success without OCI credentials or a network call.

## 2. Namespace dry run

In a dedicated test tenancy/compartment, run:

```bash
ocitag namespaces --config config/tagging.yaml
```

Expected: `plan-create`, `plan-update`, or `unchanged`; no OCI mutation.

## 3. Discovery and plan

Create two disposable instances in Paris and Frankfurt, replace the fictional
OCIDs with their real test OCIDs, then run:

```bash
ocitag discover --config config/tagging.yaml --out inventory/test-instances.yaml
ocitag plan --config config/tagging.yaml --groups "groups/test-*.yaml" --report reports/test-plan.json
```

Expected: both visible instances are inventoried; plan reports `planned` or
`unchanged` and makes no update call.

## 4. Controlled apply and tag preservation

First add `keep-me=true` to a disposable instance. After reviewing the plan,
use the **actual** test tenancy OCID:

```bash
ocitag apply --config config/tagging.yaml --groups "groups/test-*.yaml" --report reports/test-apply.json --execute --confirm-tenancy ocid1.tenancy.oc1..REPLACE_WITH_REAL_TEST_TENANCY
```

Expected: governance tags are reconciled and `keep-me=true` remains. The
fictional tenancy OCID above must be rejected by the exact-tenancy check.

## 5. Optional agent API remains read-only

Start without `-allow-mutation`:

```bash
ocitag-api -config config/tagging.yaml -groups-dir groups -listen 127.0.0.1:8080
curl -sS -X POST http://127.0.0.1:8080/v1/tags/plan -H "Content-Type: application/json" -d '{"group_names":["test-dev"]}'
```

Expected: plan succeeds; `POST /v1/tags/apply` returns HTTP 403 even with an
approval-token header.
