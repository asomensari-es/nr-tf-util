// Package resources defines the Fetcher interface and all resource-type
// implementations that scan a New Relic account via NerdGraph.
package resources

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// NerdGrapher is the minimal interface required from the New Relic client.
// Defining a narrow interface keeps each fetcher independently testable —
// tests supply a mock rather than a real HTTP client.
//
// *nerdgraph.NerdGraph from newrelic-client-go/v2 satisfies this interface.
type NerdGrapher interface {
	QueryWithResponseAndContext(
		ctx context.Context,
		query string,
		variables map[string]interface{},
		response interface{},
	) error
}

// Resource represents a single New Relic asset to be imported into Terraform.
type Resource struct {
	// TFType is the Terraform resource type, e.g. "newrelic_alert_policy".
	TFType string
	// TFName is the slugified identifier used in the import block.
	TFName string
	// ImportID is the value placed in the import block's id field.
	ImportID string
	// Comment is the human-readable original name, written as a # comment.
	Comment string
}

// Fetcher scans one category of New Relic resources from a single account.
type Fetcher interface {
	// Name is shown in progress output, e.g. "alert_policies".
	Name() string
	// OutputFile is the .tf filename without extension, e.g. "alert_policies".
	OutputFile() string
	// Fetch retrieves every resource of this type for accountID.
	// It calls limiter.Wait before each paginated API request.
	Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error)
}

// Account is a New Relic account discovered during the accounts query.
type Account struct {
	ID   int
	Name string
}

// ScanResult holds the resources discovered for one account plus any
// per-fetcher errors that did not abort the overall scan.
type ScanResult struct {
	Account Account
	// ByFile maps OutputFile() → resources, preserving insertion order via
	// the ordered slice below.
	ByFile   map[string][]Resource
	FileOrder []string // maintains display / write order
	Errors   map[string]error // keyed by Fetcher.Name()
}

// NewScanResult creates an empty ScanResult for the given account.
func NewScanResult(a Account) *ScanResult {
	return &ScanResult{
		Account:  a,
		ByFile:   make(map[string][]Resource),
		Errors:   make(map[string]error),
	}
}

// Add stores resources under the given output file key.
func (r *ScanResult) Add(file string, items []Resource) {
	r.ByFile[file] = items
	r.FileOrder = append(r.FileOrder, file)
}

// Total returns the sum of all discovered resources across all files.
func (r *ScanResult) Total() int {
	n := 0
	for _, items := range r.ByFile {
		n += len(items)
	}
	return n
}

// AllFetchers returns every registered Fetcher in the order they are
// displayed and written. Add new resource types here.
func AllFetchers() []Fetcher {
	return []Fetcher{
		&alertPoliciesFetcher{},
		&nrqlConditionsFetcher{},
		&mutingRulesFetcher{},
		&notificationDestinationsFetcher{},
		&notificationChannelsFetcher{},
		&workflowsFetcher{},
		&syntheticsMonitorsFetcher{},
		&dashboardsFetcher{},
		&serviceLevelsFetcher{},
		&workloadsFetcher{},
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// slugify converts a display name to a unique, valid Terraform identifier.
// seen tracks already-used slugs within a single file; duplicates get a
// numeric suffix (_2, _3 …).
func slugify(name string, seen map[string]bool) string {
	s := nonAlnum.ReplaceAllString(strings.ToLower(name), "_")
	s = strings.Trim(s, "_")
	if s == "" {
		s = "unnamed"
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "r_" + s
	}
	base := s
	for i := 2; seen[s]; i++ {
		s = fmt.Sprintf("%s_%d", base, i)
	}
	seen[s] = true
	return s
}

// paginate calls fn for each page, threading the cursor, until fn returns an
// empty next-cursor string. fn must not be called after ctx is cancelled.
func paginate(ctx context.Context, fn func(cursor string) (nextCursor string, err error)) error {
	cursor := ""
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		next, err := fn(cursor)
		if err != nil {
			return err
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}
