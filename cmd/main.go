// Command nr-tf-util scans one or more New Relic accounts via NerdGraph and
// either generates Terraform import-block files (import mode, default) or
// produces a report of hardcoded entity IDs that will break during an account
// migration (audit mode).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/newrelic/newrelic-client-go/v2/newrelic"

	"github.com/asomensari-es/nr-tf-util/internal/audit"
	"github.com/asomensari-es/nr-tf-util/internal/config"
	"github.com/asomensari-es/nr-tf-util/internal/generator"
	"github.com/asomensari-es/nr-tf-util/internal/ratelimit"
	"github.com/asomensari-es/nr-tf-util/internal/resources"
	"github.com/asomensari-es/nr-tf-util/internal/scanner"
)

// Version is set at build time via -ldflags "-X main.Version=v0.1.0".
var Version = "dev"

// ── Flag helpers ──────────────────────────────────────────────────────────────

// multiString is a flag.Value that accepts multiple --flag=val occurrences.
type multiString []string

func (m *multiString) String() string        { return strings.Join(*m, ",") }
func (m *multiString) Set(v string) error    { *m = append(*m, v); return nil }

// ── CLI entry point ───────────────────────────────────────────────────────────

func main() {
	// ── Flags ─────────────────────────────────────────────────────────────────
	var (
		mode       = flag.String("mode", "import", "Operation mode: import | audit")
		apiKey     = flag.String("api-key", "", "New Relic User API key (env: NEW_RELIC_API_KEY)")
		region     = flag.String("region", "US", "Region: US | EU | FedRAMP | JP")
		outDir     = flag.String("out", "./output", "Root directory for generated files (import mode only)")
		rateLimit  = flag.Int("rate-limit", 25, "Max API requests per second")
		maxRetries = flag.Int("max-retries", 3, "Max retries for failed API calls")
		timeout    = flag.Duration("timeout", 5*time.Minute, "Per-account scan timeout")
		dryRun     = flag.Bool("dry-run", false, "Print what would be written without writing files (import mode only)")
		verbose    = flag.Bool("verbose", false, "Show per-fetcher timing details")
		quiet      = flag.Bool("quiet", false, "Suppress all non-error output")
		csvOut     = flag.String("csv", "", "Write findings to this CSV file (audit mode only)")
	)
	var accountIDs multiString
	var skipList multiString
	flag.Var(&accountIDs, "account-id", "Account ID to scan (repeat for multiple; default: auto-discover)")
	flag.Var(&skipList, "skip", "Fetcher/asset type to skip (repeat for multiple)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `nr-tf-util %s — New Relic Terraform utility

USAGE
  nr-tf-util [options]

MODES
  --mode import   (default) Scan accounts and generate Terraform import blocks
                  ready for: terraform plan -generate-config-out=resources.tf
  --mode audit    Scan accounts for hardcoded entity IDs and GUIDs that will
                  break during an account migration, and print a report with
                  migration suggestions.

AUTHENTICATION
  --api-key <key>       New Relic User API key (NRAK-...)
                        Can also be set via: NEW_RELIC_API_KEY env var

ACCOUNT SELECTION
  --account-id <id>     Account ID to scan (repeat for multiple accounts)
                        Omit to auto-discover all accessible accounts

REGION
  --region <name>       US (default) | EU | FedRAMP | JP

FILTERING
  --skip <name>         Skip a resource/asset type (repeat for multiple)

  Import mode fetchers:
    alert_policies           nrql_conditions
    muting_rules             notification_destinations
    notification_channels    workflows
    synthetics_monitors      dashboards
    service_levels           workloads

  Audit mode asset types:
    dashboards               nrql_conditions
    workloads                service_levels
    workflows

IMPORT MODE FLAGS
  --out <dir>           Root output directory (default: ./output)
                        One subdirectory per account: <out>/<accountId>-<slug>/
  --dry-run             Show what would be written without writing any files

AUDIT MODE FLAGS
  (no additional flags — uses the same filtering, rate-limit, and timeout options)

BEHAVIOUR
  --verbose             Show additional detail in progress output
  --quiet               Suppress all non-error output
  --rate-limit <n>      Max API requests per second (default: 25)
  --max-retries <n>     Max retries on API failure (default: 3)
  --timeout <duration>  Per-account timeout, e.g. 2m30s (default: 5m)

EXAMPLES — import mode
  # Generate import blocks for all accessible accounts
  nr-tf-util --api-key NRAK-...

  # Two specific accounts, EU region, dry-run
  nr-tf-util --api-key NRAK-... --region EU \
    --account-id 123 --account-id 456 --dry-run

  # Skip dashboards and workloads
  nr-tf-util --api-key NRAK-... --skip dashboards --skip workloads

EXAMPLES — audit mode
  # Audit all accessible accounts for hardcoded IDs
  nr-tf-util --mode audit --api-key NRAK-...

  # Audit a specific account
  nr-tf-util --mode audit --api-key NRAK-... --account-id 2883194

  # Audit only dashboards and NRQL conditions
  nr-tf-util --mode audit --api-key NRAK-... \
    --skip workloads --skip service_levels --skip workflows

  # Use an environment variable for the key
  export NEW_RELIC_API_KEY=NRAK-...
  nr-tf-util --mode audit --account-id 2883194

NEXT STEPS (after import mode)
  cd output/<account-dir>/
  terraform init
  terraform plan -generate-config-out=resources.tf
  terraform apply

`, Version)
	}

	flag.Parse()

	// Show help when called with no arguments and no env var set.
	if flag.NFlag() == 0 && os.Getenv("NEW_RELIC_API_KEY") == "" {
		flag.Usage()
		os.Exit(0)
	}

	// ── Validate mode ──────────────────────────────────────────────────────────
	switch *mode {
	case "import", "audit":
	default:
		fmt.Fprintf(os.Stderr, "error: unknown --mode %q (valid: import, audit)\n\n", *mode)
		flag.Usage()
		os.Exit(1)
	}

	// ── Resolve API key ────────────────────────────────────────────────────────
	key := *apiKey
	if key == "" {
		key = os.Getenv("NEW_RELIC_API_KEY")
	}
	if key == "" {
		fmt.Fprintln(os.Stderr, "error: --api-key or NEW_RELIC_API_KEY is required")
		flag.Usage()
		os.Exit(1)
	}

	// ── Resolve region ─────────────────────────────────────────────────────────
	reg, ok := config.Lookup(*region)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: unknown region %q (valid: %s)\n",
			*region, strings.Join(config.ValidNames(), ", "))
		os.Exit(1)
	}

	// ── Build output writer ────────────────────────────────────────────────────
	out := os.Stdout
	if *quiet {
		out = nil
	}
	printf := func(format string, args ...interface{}) {
		if out != nil {
			fmt.Fprintf(out, format, args...)
		}
	}

	// ── Banner ─────────────────────────────────────────────────────────────────
	printf("\nnr-tf-util %s   [mode: %s]\n\n", Version, *mode)
	printf("  Region   ..... %s\n", reg.Name)
	printf("  Endpoint ..... %s\n", reg.NerdGraphURL)
	if *mode == "import" {
		printf("  Output   ..... %s\n", *outDir)
		if *dryRun {
			printf("  [DRY-RUN — no files will be written]\n")
		}
	}
	printf("  Rate limit ... %d req/s\n", *rateLimit)
	if len(skipList) > 0 {
		printf("  Skip ......... %s\n", strings.Join(skipList, ", "))
	}
	printf("\n")

	// ── Build New Relic client ─────────────────────────────────────────────────
	_ = maxRetries // accepted for forward-compatibility; retries handled by SDK
	clientOpts := []newrelic.ConfigOption{
		newrelic.ConfigPersonalAPIKey(key),
		newrelic.ConfigRegion(reg.ClientRegion),
	}
	if reg.NerdGraphOverride != "" {
		clientOpts = append(clientOpts, newrelic.ConfigNerdGraphBaseURL(reg.NerdGraphOverride))
	}

	nrClient, err := newrelic.New(clientOpts...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to create New Relic client: %v\n", err)
		os.Exit(1)
	}

	ng := &nrClient.NerdGraph

	// ── Resolve accounts ───────────────────────────────────────────────────────
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var accounts []resources.Account

	if len(accountIDs) > 0 {
		printf("Resolving %d account(s)...\n", len(accountIDs))
		discovered, discErr := resources.FetchAccounts(ctx, ng)
		idMap := make(map[string]resources.Account)
		if discErr == nil {
			for _, a := range discovered {
				idMap[fmt.Sprint(a.ID)] = a
			}
		}
		for _, idStr := range accountIDs {
			if a, found := idMap[idStr]; found {
				accounts = append(accounts, a)
			} else {
				var numericID int
				fmt.Sscanf(idStr, "%d", &numericID)
				accounts = append(accounts, resources.Account{ID: numericID, Name: idStr})
			}
		}
	} else {
		printf("Discovering accounts...\n")
		accounts, err = resources.FetchAccounts(ctx, ng)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: auto-discover accounts: %v\n", err)
			os.Exit(1)
		}
		printf("  Found %d account(s):\n", len(accounts))
		for _, a := range accounts {
			printf("    %s (%d)\n", a.Name, a.ID)
		}
	}
	printf("\n")

	if len(accounts) == 0 {
		fmt.Fprintln(os.Stderr, "error: no accounts to scan")
		os.Exit(1)
	}

	// ── Shared setup ───────────────────────────────────────────────────────────
	skipSet := make(map[string]bool, len(skipList))
	for _, s := range skipList {
		skipSet[s] = true
	}
	limiter := ratelimit.New(*rateLimit)

	// ── Mode branch ────────────────────────────────────────────────────────────
	switch *mode {
	case "import":
		runImport(ctx, ng, limiter, accounts, skipSet, reg, *outDir, *dryRun, *verbose, *timeout, Version, printf, out)
	case "audit":
		runAudit(ctx, ng, limiter, accounts, skipSet, *timeout, printf, *csvOut)
	}
}

// ── Import mode ───────────────────────────────────────────────────────────────

func runImport(
	ctx context.Context,
	ng resources.NerdGrapher,
	limiter *ratelimit.Limiter,
	accounts []resources.Account,
	skipSet map[string]bool,
	reg config.Region,
	outDir string,
	dryRun bool,
	verbose bool,
	timeout time.Duration,
	version string,
	printf func(string, ...interface{}),
	out *os.File,
) {
	var scanOut *os.File
	if out != nil {
		scanOut = os.Stdout
	}

	scanOpts := scanner.Options{Skip: skipSet, DryRun: dryRun}
	s := scanner.New(ng, limiter, scanOpts, scanOut)

	start := time.Now()
	var allOutputDirs []string
	totalResources := 0

	for i, acct := range accounts {
		sep := strings.Repeat("─", 50)
		printf("%s\n", sep)
		printf("Account %d/%d: %s (%d)\n", i+1, len(accounts), acct.Name, acct.ID)
		printf("%s\n", sep)
		printf("  Scanning resources:\n")

		acctCtx, acctCancel := context.WithTimeout(ctx, timeout)
		results, scanErr := s.ScanAccounts(acctCtx, []resources.Account{acct})
		acctCancel()

		if scanErr != nil {
			fmt.Fprintf(os.Stderr, "  WARNING: scan error for account %d: %v\n", acct.ID, scanErr)
		}
		if len(results) == 0 {
			printf("  (no results)\n\n")
			continue
		}

		result := results[0]

		if len(result.Errors) > 0 {
			errKeys := make([]string, 0, len(result.Errors))
			for k := range result.Errors {
				errKeys = append(errKeys, k)
			}
			sort.Strings(errKeys)
			printf("  Errors:\n")
			for _, k := range errKeys {
				printf("    %-36s %v\n", k, result.Errors[k])
			}
		}

		if verbose {
			printf("  (detailed timing requires --verbose; fetcher output above)\n")
		}

		acctSlug := slugifyName(acct.Name)
		acctDir := filepath.Join(outDir, fmt.Sprintf("%d-%s", acct.ID, acctSlug))
		allOutputDirs = append(allOutputDirs, acctDir)

		printf("\n")
		genOpts := generator.Options{DryRun: dryRun, Version: version}
		if genErr := generator.Generate(acctDir, result, reg, genOpts, out); genErr != nil {
			fmt.Fprintf(os.Stderr, "  ERROR generating files for account %d: %v\n", acct.ID, genErr)
		}

		totalResources += result.Total()
		printf("\n")
	}

	elapsed := time.Since(start).Round(time.Millisecond)
	printf("%s\n", strings.Repeat("═", 50))
	printf("Summary\n")
	printf("  Accounts  : %d\n", len(accounts))
	printf("  Resources : %d total\n", totalResources)
	printf("  Duration  : %s\n", elapsed)
	if dryRun {
		printf("  Mode      : DRY-RUN (no files written)\n")
	}
	printf("\n")

	if !dryRun && len(allOutputDirs) > 0 {
		printf("Next steps — for each account directory:\n\n")
		for _, d := range allOutputDirs {
			printf("  cd %s\n", d)
			printf("  terraform init\n")
			printf("  terraform plan -generate-config-out=resources.tf\n")
			printf("  terraform apply\n")
			printf("\n")
		}
	}
}

// ── Audit mode ────────────────────────────────────────────────────────────────

func runAudit(
	ctx context.Context,
	ng resources.NerdGrapher,
	limiter *ratelimit.Limiter,
	accounts []resources.Account,
	skipSet map[string]bool,
	timeout time.Duration,
	printf func(string, ...interface{}),
	csvPath string,
) {
	auditor := audit.New(ng, limiter, audit.Options{Skip: skipSet}, os.Stdout)
	resolver := audit.NewResolver(ng, limiter)

	start := time.Now()
	var allResults []*audit.AuditResult

	for i, acct := range accounts {
		sep := strings.Repeat("─", 50)
		printf("%s\n", sep)
		printf("Account %d/%d: %s (%d)\n", i+1, len(accounts), acct.Name, acct.ID)
		printf("%s\n", sep)
		printf("  Scanning assets:\n")

		acctCtx, acctCancel := context.WithTimeout(ctx, timeout)
		results, auditErr := auditor.Audit(acctCtx, []resources.Account{acct})
		acctCancel()

		if auditErr != nil {
			fmt.Fprintf(os.Stderr, "  WARNING: audit error for account %d: %v\n", acct.ID, auditErr)
		}
		if len(results) == 0 {
			printf("  (no results)\n\n")
			continue
		}

		result := results[0]

		if len(result.Findings) > 0 {
			printf("\n  Resolving %d finding(s)...\n", len(result.Findings))
			// Use the parent context for resolution (per-account context is already done).
			result.Findings = resolver.ResolveAll(ctx, result.Account.ID, result.Findings)
		}

		allResults = append(allResults, result)
		printf("\n")
	}

	// Print the full annotated report.
	audit.Print(os.Stdout, allResults)

	if csvPath != "" {
		f, err := os.Create(csvPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: cannot create CSV file %q: %v\n", csvPath, err)
		} else {
			if err := audit.WriteCSV(f, allResults); err != nil {
				fmt.Fprintf(os.Stderr, "error: writing CSV: %v\n", err)
			}
			f.Close()
			printf("CSV report written to %s\n\n", csvPath)
		}
	}

	elapsed := time.Since(start).Round(time.Millisecond)
	printf("Duration: %s\n\n", elapsed)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// slugifyName converts an account name to a directory-safe lowercase slug.
func slugifyName(name string) string {
	s := strings.ToLower(name)
	s = nonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "unknown"
	}
	return s
}

