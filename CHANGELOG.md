# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2025-06-17

### Added
- Initial release of `nr-tf-scanner`
- `import` mode: scan a New Relic account and generate Terraform `import` blocks
- Auto-discovery of all accounts accessible to the provided API key
- Support for regions: US, EU, FedRAMP, JP
- Resource coverage: alert policies, NRQL conditions, muting rules,
  notification destinations, notification channels, workflows,
  synthetics monitors (all types), dashboards, service levels, workloads
- Token-bucket rate limiter to avoid API throttling
- `--dry-run` flag: scan and preview output without writing files
- `--verbose` / `--quiet` output modes
- Cross-platform binaries: linux/amd64, linux/arm64, darwin/amd64, darwin/arm64,
  windows/amd64, windows/arm64
