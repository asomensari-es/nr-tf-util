# nr-tf-util

A New Relic Terraform utility with two modes:

- **import mode** (default) — scan accounts via NerdGraph and generate
  [Terraform import blocks](https://developer.hashicorp.com/terraform/language/import)
  ready for `terraform plan -generate-config-out=resources.tf`.
- **audit mode** — scan accounts for two categories of problems: hardcoded entity
  IDs and GUIDs that will break after an account migration, and alert configuration
  issues (disabled conditions, empty policies, policies with no notification, legacy
  metric conditions) that indicate silent or ineffective monitoring.

---

## Modes

### Import mode

1. **Scan** — connects to NerdGraph and enumerates every supported resource type
   across one or more accounts (auto-discovered or explicitly listed).
2. **Generate** — writes one `.tf` file per resource type, plus `provider.tf` and
   `variables.tf`, under a per-account subdirectory of `--out`.
3. **Import** — run `terraform init && terraform plan -generate-config-out=resources.tf`
   inside each generated directory so Terraform produces the matching HCL resource
   blocks from live state.

No Terraform state is created or modified until you explicitly run `terraform apply`.

### Audit mode

Audit mode produces two categories of findings.

**Hardcoded ID references** — New Relic generates a unique `entityGuid` for every
monitored entity (APM services, infrastructure hosts, dashboards, alerts, etc.).
Dashboards and alert conditions often reference entities by these GUIDs or by numeric
IDs such as `appId` or `hostId`. These IDs are **account-specific** — they change when
resources are migrated to a new account, silently breaking any asset that references them.

**Alert configuration health** — Beyond migration risk, audit mode also flags structural
problems in your alert setup that cause monitoring to be ineffective regardless of
migration:

- Conditions that are disabled and therefore never fire.
- Policies with no conditions, which can never generate an alert.
- Policies whose conditions are active but have no notification workflow routing their
  alerts — violations open and close silently with nobody notified.
- Legacy APM/Browser/Mobile metric conditions that predate NRQL alerting and should
  be recreated as NRQL conditions for long-term support and flexibility.

Audit mode:

1. Fetches dashboards, NRQL alert conditions, workloads, service levels, workflows,
   alert policies, and legacy metric conditions for each account.
2. Scans NRQL queries, widget configurations, entity lists, and filter expressions
   for hardcoded ID references, and checks alert policies and conditions for
   configuration problems.
3. Resolves each found entity ID to a name via NerdGraph.
4. Prints a grouped report and optionally writes a CSV file (`--csv`).

---

## Supported resources

| Fetcher name               | Terraform resource type                        |
|----------------------------|------------------------------------------------|
| `alert_policies`           | `newrelic_alert_policy`                        |
| `nrql_conditions`          | `newrelic_nrql_alert_condition`                |
| `muting_rules`             | `newrelic_alert_muting_rule`                   |
| `notification_destinations`| `newrelic_notification_destination`            |
| `notification_channels`    | `newrelic_notification_channel`                |
| `workflows`                | `newrelic_workflow`                            |
| `synthetics_monitors`      | `newrelic_synthetics_monitor` (and variants)   |
| `dashboards`               | `newrelic_one_dashboard`                       |
| `service_levels`           | `newrelic_service_level`                       |
| `workloads`                | `newrelic_workload`                            |

---

## Installation

### Pre-built binary

Download the binary for your platform from the
[GitHub Releases](https://github.com/asomensari/nr-tf-util/releases) page.

```sh
# macOS (Apple Silicon)
curl -L https://github.com/asomensari/nr-tf-util/releases/latest/download/nr-tf-util-darwin-arm64 \
  -o nr-tf-util && chmod +x nr-tf-util

# Linux (x86-64)
curl -L https://github.com/asomensari/nr-tf-util/releases/latest/download/nr-tf-util-linux-amd64 \
  -o nr-tf-util && chmod +x nr-tf-util
```

### Build from source

Requires Go 1.21+.

```sh
git clone https://github.com/asomensari/nr-tf-util.git
cd nr-tf-util
make build          # produces bin/nr-tf-util
```

Cross-compile for all platforms:

```sh
make dist           # produces dist/ with win/mac/linux binaries
```

---

## Quick start

```sh
export NEW_RELIC_API_KEY="NRAK-..."

# --- Import mode (default) ---

# Generate import blocks for all accessible accounts
nr-tf-util

# Scan specific accounts, EU region, dry-run
nr-tf-util --region EU --account-id 2883194 --account-id 1234567 --dry-run

# Skip dashboards and workloads
nr-tf-util --skip dashboards --skip workloads

# Then for each generated account directory:
cd output/2883194-my-account/
terraform init
terraform plan -generate-config-out=resources.tf
terraform apply

# --- Audit mode ---

# Full audit: hardcoded ID refs + alert config health
nr-tf-util --mode audit

# Audit a single account and export findings to CSV
nr-tf-util --mode audit --account-id 2883194 --csv findings.csv

# Skip legacy-condition and uncovered-policy checks
nr-tf-util --mode audit --skip legacy_conditions --skip uncovered_alert_policies

# ID-reference checks only (skip all config health checks)
nr-tf-util --mode audit \
  --skip disabled_conditions \
  --skip legacy_conditions \
  --skip uncovered_alert_policies
```

---

## Flags

### Shared flags (both modes)

| Flag | Default | Description |
|---|---|---|
| `--mode` | `import` | Operation mode: `import` or `audit`. |
| `--api-key` | `$NEW_RELIC_API_KEY` | New Relic User API key (`NRAK-...`). Falls back to `NEW_RELIC_API_KEY` env var. |
| `--account-id` | auto-discover | Account ID to scan. Repeat for multiple. Omit to scan all accessible accounts. |
| `--region` | `US` | NerdGraph region: `US`, `EU`, `FedRAMP`, or `JP`. |
| `--skip` | — | Fetcher/asset type to skip. Repeat for multiple. |
| `--rate-limit` | `25` | Max NerdGraph API requests per second. |
| `--max-retries` | `3` | Max retries for failed API calls. |
| `--timeout` | `5m` | Per-account scan timeout (Go duration string, e.g. `2m30s`). |
| `--verbose` | `false` | Show additional detail in progress output. |
| `--quiet` | `false` | Suppress all non-error output. |

### Import mode flags

| Flag | Default | Description |
|---|---|---|
| `--out` | `./output` | Root directory for output. One subdirectory is created per account. |
| `--dry-run` | `false` | Print what would be written without writing any files. |

### Audit mode flags

| Flag | Default | Description |
|---|---|---|
| `--csv` | — | Write findings to a CSV file (e.g. `--csv findings.csv`). |

---

## Regions

| Value     | NerdGraph endpoint                        | Notes                                                  |
|-----------|-------------------------------------------|--------------------------------------------------------|
| `US`      | `https://api.newrelic.com/graphql`        | Default                                                |
| `EU`      | `https://api.eu.newrelic.com/graphql`     |                                                        |
| `FedRAMP` | `https://gov-api.newrelic.com/graphql`    | Generates `nerdgraph_api_url` override in provider.tf  |
| `JP`      | `https://api.jp.newrelic.com/graphql`     | Japanese datacenter                                    |

---

## Output structure

```
output/
└── 2883194-my-account/
    ├── provider.tf              # newrelic provider block + terraform required_providers
    ├── variables.tf             # account_id and api_key input variables
    ├── alert_policies.tf        # import blocks for alert policies
    ├── nrql_conditions.tf
    ├── workflows.tf
    ├── dashboards.tf
    └── ...
```

Each resource file contains one import block per resource:

```hcl
import {
  # My Alert Policy
  to = newrelic_alert_policy.my_alert_policy
  id = "12345"
}
```

Only files with at least one resource are written.

---

## Audit mode reference

### Asset types scanned

#### Hardcoded ID reference checks

| Asset type | `--skip` value | What is scanned |
|---|---|---|
| Dashboards | `dashboards` | NRQL queries in every widget (`rawConfiguration`) |
| NRQL alert conditions | `nrql_conditions` | Condition NRQL query string |
| Workloads | `workloads` | Static entity GUID list + dynamic entity filter expressions |
| Service levels | `service_levels` | Monitored entity GUID + events WHERE clauses |
| Workflows | `workflows` | Issue filter predicate values |

#### Alert configuration health checks

| Check | `--skip` value | What is flagged | Rationale |
|---|---|---|---|
| Disabled NRQL conditions | `disabled_conditions` | Conditions with `enabled=false` | A disabled condition never fires. It should be re-enabled if monitoring is still needed, or removed to keep the policy readable. |
| Legacy metric conditions | `legacy_conditions` | APM/Browser/Mobile metric conditions (non-NRQL) | These predate NRQL alerting and are no longer the recommended format. NRQL conditions offer finer control, support streaming alerts, and will receive future New Relic improvements; legacy conditions will not. |
| Policies with no conditions | `uncovered_alert_policies` | Alert policies that have zero conditions | An empty policy can never generate an alert. It is dead configuration that clutters the policy list and may give a false sense of coverage. |
| Policies with no notification | `uncovered_alert_policies` | Policies with at least one enabled condition but no aiWorkflow routing their alerts | When a condition fires, New Relic creates a violation and opens an issue — but if no workflow routes that issue to a destination, nobody is notified. This is one of the most common causes of silent alerting failures. |

> **Note on notification detection:** The tool checks for aiWorkflows that explicitly
> target a policy via `labels.policyIds` predicates, or for a catch-all workflow
> (`VIEW_ALL` filter type). Workflows that match by policy *name* or other attributes
> are not detected as coverage — review those policies manually.

### Hardcoded ID patterns detected

| ID type | Example | Why it breaks |
|---|---|---|
| `entityGuid` | `WHERE entity.guid = 'MTIz...'` | GUIDs are account-specific; change on migration |
| `appId` | `WHERE appId = 99887766` | Numeric APM application ID; reassigned in new account |
| `hostId` | `WHERE hostId = 44556677` | Numeric infrastructure host ID; reassigned in new account |
| `entityId` | `WHERE entityId = 12345` | Generic numeric entity ID; account-specific |
| `monitorId` | `WHERE monitorId = 'abc-123'` | Synthetics monitor ID; changes after re-import |

`IN (...)` lists are exploded into individual findings so each value is resolved separately.

### Migration suggestions

The audit report includes a per-finding suggestion:

| ID type | Resolved | Suggestion |
|---|---|---|
| `appId` | yes | `Replace with: appName = '<name>'` |
| `hostId` | yes | `Replace with: hostname = '<name>'` |
| `entityGuid` | yes | `GUID is account-specific; after migration find '<name>' by name to get the new GUID` |
| `monitorId` | yes | `Monitor ID changes on migration; after re-import reference '<name>' by name` |
| any | no | Entity could not be resolved — may have been deleted or is in another account |

### CSV export

Pass `--csv <file>` to write all findings to a CSV file alongside the text report.
The CSV has 12 columns:

```
account_id, account_name, asset_type, asset_id, asset_name,
location, id_type, id_value, resolved, entity_name, entity_type, suggestion
```

Configuration health findings (disabled conditions, empty policies, etc.) appear as
rows with blank `id_type`, `id_value`, `entity_name`, and `entity_type` columns.

### Sample audit output

```
══════════════════════════════════════════════════════════════
Account: Production (2883194)   findings: 7   assets affected: 5
──────────────────────────────────────────────────────────────

  DASHBOARD  "APM Overview"  (id: MTIzNDU2N3xWS...)
  ├─ page "Overview" · widget: Error Rate
  │    appId 99887766 → Checkout Service (APPLICATION)
  │    suggestion: Replace with: appName = 'Checkout Service'
  │
  └─ page "Overview" · widget: Throughput
       entityGuid MTIzNDU2N3x... → Checkout Service (APPLICATION)
       suggestion: GUID is account-specific; after migration find 'Checkout Service' by name to get the new GUID

  NRQL_CONDITION  "Latency P99 — Deprecated"  (id: 2883194:555)
  └─ condition configuration
       Condition is disabled — enable it or remove it to reduce policy noise

  ALERT_CONDITION  "Response Time"  (id: 2883194:10)
  └─ policy: APM Alerts
       Legacy APM_APP_METRIC condition — recreate as a NRQL alert condition for long-term support

  ALERT_POLICY  "Infra Monitoring"  (id: 77701)
  └─ policy conditions
       Policy has no conditions — it will never generate alerts

  ALERT_POLICY  "Checkout Alerts"  (id: 77702)
  └─ policy notification
       Policy has active conditions but no workflow is routing its alerts — they will fire silently

══════════════════════════════════════════════════════════════
Overall summary
  Accounts           : 1
  Hardcoded ID refs  : 2 total  (2 resolved, 0 unresolved)
  Config issues      : 5
  Assets affected    : 5
```

---

## Next steps after generation

```sh
cd output/<account-dir>/

# 1. Initialise Terraform (downloads the New Relic provider)
terraform init

# 2. Generate resource configuration from the import blocks
terraform plan -generate-config-out=resources.tf

# 3. Review resources.tf, adjust as needed, then apply
terraform apply
```

After `apply`, your New Relic resources are under Terraform management.

---

## API key permissions

The tool requires a **User API key** (`NRAK-...`) with read access to the accounts you
want to scan. No write permissions are needed — the tool only performs NerdGraph queries.

---

## Rate limiting and retries

- A token-bucket rate limiter (default 25 req/s) prevents hitting New Relic's API limits.
- The underlying `newrelic-client-go/v2` library retries transient failures automatically
  using exponential back-off (`hashicorp/go-retryablehttp`).
- Adjust `--rate-limit` if you have many accounts or see throttling errors.

---

## Skipping resource types

```sh
# Skip dashboards and workloads
./nr-tf-util --skip dashboards --skip workloads
```

Valid values match the **Fetcher name** column in the [Supported resources](#supported-resources) table.

---

## Contributing

```sh
make test           # run all unit tests
make test-cover     # test with coverage report
make vet            # go vet
make lint           # golangci-lint (must be installed)
```

Bug reports and pull requests are welcome at
[github.com/asomensari/nr-tf-util/issues](https://github.com/asomensari/nr-tf-util/issues).

---

## Planned modes

| Mode | Status | Description |
|---|---|---|
| `import` | available | Generate Terraform import blocks from existing resources |
| `audit` | available | Detect hardcoded entity IDs that break on migration |
| `generate` | planned | Generate baseline alert policies and dashboards for live entities |

See [docs/generate-mode.md](docs/generate-mode.md) for the generate mode design.

---

## License

MIT — see [LICENSE](LICENSE).
