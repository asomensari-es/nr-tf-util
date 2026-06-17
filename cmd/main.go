// Command nr-tf-scanner scans one or more New Relic accounts via NerdGraph
// and generates Terraform import-block files ready for `terraform plan
// -generate-config-out=resources.tf`.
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

	"github.com/asomensari/nr-tf-scanner/internal/config"
	"github.com/asomensari/nr-tf-scanner/internal/generator"
	"github.com/asomensari/nr-tf-scanner/internal/ratelimit"
	"github.com/asomensari/nr-tf-scanner/internal/resources"
	"github.com/asomensari/nr-tf-scanner/internal/scanner"
)

// Version is set at build time via -ldflags "-X main.Version=v0.1.0".
var Version = "dev"

// ── Flag helpers ──────────────────────────────────────────────────────────────

// multiString is a flag.Value that accepts multiple --flag=val occurrences.
type multiString []string

func (m *multiString) String() string  { return strings.Join(*m, ",") }
func (m *multiString) Set(v string) error { *m = append(*m, v); return nil }

// ── CLI entry point ───────────────────────────────────────────────────────────

func main() {
	// ── Flags ──────────────────────────────────────────────────────────────────
	var (
		apiKey     = flag.String("api-key", "", "New Relic User API key (env: NEW_RELIC_API_KEY)")
		region     = flag.String("region", "US", "Region: US | EU | FedRAMP | JP")
		outDir     = flag.String("out", "./output", "Root directory for generated files")
		skipList   multiString
		rateLimit  = flag.Int("rate-limit", 25, "Max API requests per second")
		maxRetries = flag.Int("max-retries", 3, "Max retries for failed API calls")
		timeout    = flag.Duration("timeout", 5*time.Minute, "Per-account scan timeout")
		dryRun     = flag.Bool("dry-run", false, "Print what would be written without writing any files")
		verbose    = flag.Bool("verbose", false, "Show per-fetcher timing details")
		quiet      = flag.Bool("quiet", false, "Suppress all non-error output")
	)
	var accountIDs multiString
	flag.Var(&accountIDs, "account-id", "Account ID to scan (repeat for multiple; default: auto-discover)")
	flag.Var(&skipList, "skip", "Fetcher name to skip (repeat for multiple; e.g. --skip dashboards)")
	flag.Parse()

	// ── Resolve API key ────────────────────────────────────────────────────────
	key := *apiKey
	if key == "" {
		key = os.Getenv("NEW_RELIC_API_KEY")
	}
	if key == "" {
		fmt.Fprintln(os.Stderr, "error: --api-key or NEW_RELIC_API_KEY is required")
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
	printf("\nnr-tf-scanner %s\n\n", Version)

	dryTag := ""
	if *dryRun {
		dryTag = "  [DRY-RUN — no files will be written]\n"
	}
	printf("%s", dryTag)

	printf("  Region  ...... %s\n", reg.Name)
	printf("  Endpoint ..... %s\n", reg.NerdGraphURL)
	printf("  Output ....... %s\n", *outDir)
	printf("  Rate limit ... %d req/s\n", *rateLimit)
	if len(skipList) > 0 {
		printf("  Skip ......... %s\n", strings.Join(skipList, ", "))
	}
	printf("\n")

	// ── Build New Relic client ─────────────────────────────────────────────────
	// The SDK uses hashicorp/go-retryablehttp internally for automatic retries;
	// the retry count is not exposed as a constructor option in v2.51.1.
	_ = maxRetries // flag accepted for forward-compatibility; retries handled by SDK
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

	// *nerdgraph.NerdGraph satisfies resources.NerdGrapher directly.
	ng := &nrClient.NerdGraph

	// ── Resolve accounts ───────────────────────────────────────────────────────
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var accounts []resources.Account

	if len(accountIDs) > 0 {
		// Manual list — resolve names via API for nicer display.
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
				// Fallback — ID only, name unknown.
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

	// ── Build scanner ──────────────────────────────────────────────────────────
	skipSet := make(map[string]bool, len(skipList))
	for _, s := range skipList {
		skipSet[s] = true
	}

	limiter := ratelimit.New(*rateLimit)
	scanOpts := scanner.Options{Skip: skipSet, DryRun: *dryRun}

	var scanOut *os.File
	if !*quiet {
		scanOut = os.Stdout
	}
	s := scanner.New(ng, limiter, scanOpts, scanOut)

	// ── Scan ───────────────────────────────────────────────────────────────────
	start := time.Now()
	var allOutputDirs []string
	totalResources := 0

	for i, acct := range accounts {
		sep := strings.Repeat("─", 50)
		printf("%s\n", sep)
		printf("Account %d/%d: %s (%d)\n", i+1, len(accounts), acct.Name, acct.ID)
		printf("%s\n", sep)
		printf("  Scanning resources:\n")

		acctCtx, acctCancel := context.WithTimeout(ctx, *timeout)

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

		// Print per-fetcher errors.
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

		// Verbose: per-fetcher timing is in FetchResult but scanner doesn't
		// expose it via ScanResult; the scanner already printed counts to out.
		if *verbose {
			printf("  (detailed timing requires --verbose; fetcher output above)\n")
		}

		// Generate output.
		acctSlug := slugifyName(acct.Name)
		acctDir := filepath.Join(*outDir, fmt.Sprintf("%d-%s", acct.ID, acctSlug))
		allOutputDirs = append(allOutputDirs, acctDir)

		printf("\n")
		genOpts := generator.Options{DryRun: *dryRun, Version: Version}
		if genErr := generator.Generate(acctDir, result, reg, genOpts, out); genErr != nil {
			fmt.Fprintf(os.Stderr, "  ERROR generating files for account %d: %v\n", acct.ID, genErr)
		}

		totalResources += result.Total()
		printf("\n")
	}

	// ── Summary ────────────────────────────────────────────────────────────────
	elapsed := time.Since(start).Round(time.Millisecond)
	printf("%s\n", strings.Repeat("═", 50))
	printf("Summary\n")
	printf("  Accounts  : %d\n", len(accounts))
	printf("  Resources : %d total\n", totalResources)
	printf("  Duration  : %s\n", elapsed)
	if *dryRun {
		printf("  Mode      : DRY-RUN (no files written)\n")
	}
	printf("\n")

	if !*dryRun && len(allOutputDirs) > 0 {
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
