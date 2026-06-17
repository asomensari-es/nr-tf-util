# nr-tf-scanner

Scan existing New Relic accounts via the NerdGraph API and generate
[Terraform import block](https://developer.hashicorp.com/terraform/language/import) files
ready for `terraform plan -generate-config-out=resources.tf`.

---

## How it works

1. **Scan** — connects to New Relic NerdGraph and enumerates every supported resource type
   across one or more accounts (auto-discovered or explicitly listed).
2. **Generate** — writes one `.tf` file per resource type, plus a `provider.tf` and
   `variables.tf`, under a per-account subdirectory of `--out`.
3. **Import** — you run `terraform init && terraform plan -generate-config-out=resources.tf`
   inside each generated directory to let Terraform produce the matching resource blocks from
   the live state.

No Terraform state is created or modified until you explicitly run `terraform apply`.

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
[GitHub Releases](https://github.com/asomensari/nr-tf-scanner/releases) page.

```sh
# macOS (Apple Silicon)
curl -L https://github.com/asomensari/nr-tf-scanner/releases/latest/download/nr-tf-scanner-darwin-arm64 \
  -o nr-tf-scanner && chmod +x nr-tf-scanner

# Linux (x86-64)
curl -L https://github.com/asomensari/nr-tf-scanner/releases/latest/download/nr-tf-scanner-linux-amd64 \
  -o nr-tf-scanner && chmod +x nr-tf-scanner
```

### Build from source

Requires Go 1.21+.

```sh
git clone https://github.com/asomensari/nr-tf-scanner.git
cd nr-tf-scanner
make build          # produces bin/nr-tf-scanner
```

Cross-compile for all platforms:

```sh
make dist           # produces dist/ with win/mac/linux binaries
```

---

## Quick start

```sh
export NEW_RELIC_API_KEY="NRAK-..."

# Scan all accounts your key can access, write to ./output/
./nr-tf-scanner

# Scan specific accounts
./nr-tf-scanner --account-id 2883194 --account-id 1234567

# Dry-run: show what would be generated without writing anything
./nr-tf-scanner --dry-run

# EU region
./nr-tf-scanner --region EU

# Then, for each account directory:
cd output/2883194-my-account/
terraform init
terraform plan -generate-config-out=resources.tf
terraform apply
```

---

## Flags

| Flag              | Default         | Description                                                                     |
|-------------------|-----------------|---------------------------------------------------------------------------------|
| `--api-key`       | (env)           | New Relic User API key. Falls back to `NEW_RELIC_API_KEY` environment variable. |
| `--account-id`    | (auto-discover) | Account ID to scan. Repeat to scan multiple. Omit to auto-discover all accounts. |
| `--region`        | `US`            | New Relic region. See [Regions](#regions) below.                               |
| `--out`           | `./output`      | Root directory where per-account subdirectories are created.                    |
| `--skip`          | (none)          | Fetcher name to exclude. Repeat for multiple (e.g. `--skip dashboards`).       |
| `--rate-limit`    | `25`            | Max NerdGraph API requests per second.                                          |
| `--max-retries`   | `3`             | Max retries for failed API calls (handled by the SDK's built-in retry logic).   |
| `--timeout`       | `5m`            | Per-account scan timeout (Go duration string, e.g. `2m30s`).                   |
| `--dry-run`       | `false`         | Print what would be written without writing any files.                          |
| `--verbose`       | `false`         | Show additional detail in progress output.                                      |
| `--quiet`         | `false`         | Suppress all non-error output.                                                  |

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
./nr-tf-scanner --skip dashboards --skip workloads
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
[github.com/asomensari/nr-tf-scanner/issues](https://github.com/asomensari/nr-tf-scanner/issues).

---

## Future: generate mode

A planned "generate mode" (`--mode generate`) will scan live APM applications, infrastructure
hosts, Synthetics monitors, and Browser apps, then produce ready-to-apply Terraform that
**creates** baseline alert policies and dashboards for them — rather than importing existing ones.

See [docs/generate-mode.md](docs/generate-mode.md) for the detailed design.

---

## License

MIT — see [LICENSE](LICENSE).
