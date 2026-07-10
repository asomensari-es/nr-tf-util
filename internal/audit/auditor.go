// Package audit scans New Relic accounts for hardcoded entity IDs and GUIDs
// that will break during account migrations.
package audit

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/asomensari-es/nr-tf-util/internal/ratelimit"
	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// AuditFetcher scans one category of New Relic assets for hardcoded ID references.
type AuditFetcher interface {
	Name() string
	Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error)
}

// Finding is a single hardcoded ID reference or configuration issue found within a New Relic asset.
type Finding struct {
	AssetType  string // "dashboard", "nrql_condition", "workload", "service_level", "workflow"
	AssetName  string // human-readable asset name
	AssetID    string // GUID or numeric ID of the containing asset
	NRQLQuery  string // NRQL query where the issue was found; empty for non-query assets
	Location   string // e.g. "widget: Error Rate", "condition query", "static entity list"
	IDType     string // "entityGuid", "appId", "hostId", "entityId", "monitorId"
	IDValue    string // the raw hardcoded value found in the asset
	EntityName string // resolved entity name; empty if unresolved
	EntityType string // resolved entity type; empty if unresolved
	Resolved   bool   // true when IDValue was matched to a live entity
	Suggestion string // migration advice generated after resolution
}

// AuditResult holds all findings for one account.
type AuditResult struct {
	Account  resources.Account
	Findings []Finding
	Errors   map[string]error // keyed by AuditFetcher.Name()
}

// Options controls Auditor behaviour.
type Options struct {
	// Skip is a set of AuditFetcher.Name() values to exclude from the audit.
	Skip map[string]bool
}

// Auditor orchestrates all audit fetchers across accounts.
type Auditor struct {
	ng      resources.NerdGrapher
	limiter *ratelimit.Limiter
	opts    Options
	out     io.Writer
}

// New creates an Auditor. out receives progress lines; pass nil to silence.
func New(ng resources.NerdGrapher, limiter *ratelimit.Limiter, opts Options, out io.Writer) *Auditor {
	if out == nil {
		out = io.Discard
	}
	return &Auditor{ng: ng, limiter: limiter, opts: opts, out: out}
}

// Audit runs all enabled fetchers for each account in sequence (fetchers run
// concurrently within each account). Resolution is done separately via
// Resolver.ResolveAll after this call.
func (a *Auditor) Audit(ctx context.Context, accounts []resources.Account) ([]*AuditResult, error) {
	results := make([]*AuditResult, 0, len(accounts))
	for _, acct := range accounts {
		res, err := a.auditOne(ctx, acct)
		if err != nil {
			return results, fmt.Errorf("account %d (%s): %w", acct.ID, acct.Name, err)
		}
		results = append(results, res)
	}
	return results, nil
}

type fetchResult struct {
	name     string
	findings []Finding
	err      error
}

// auditOne runs all enabled fetchers concurrently for a single account.
func (a *Auditor) auditOne(ctx context.Context, acct resources.Account) (*AuditResult, error) {
	rlng := &rateLimitedNG{ng: a.ng, limiter: a.limiter}
	fetchers := AllFetchers()

	ch := make(chan fetchResult, len(fetchers))
	var wg sync.WaitGroup

	for _, f := range fetchers {
		if a.opts.Skip[f.Name()] {
			continue
		}
		wg.Add(1)
		go func(f AuditFetcher) {
			defer wg.Done()
			findings, err := f.Fetch(ctx, rlng, acct.ID)
			ch <- fetchResult{name: f.Name(), findings: findings, err: err}
		}(f)
	}
	go func() { wg.Wait(); close(ch) }()

	// Buffer in map, then re-order to match AllFetchers() for deterministic output.
	type entry struct {
		findings []Finding
		err      error
	}
	resultMap := make(map[string]entry)
	for fr := range ch {
		resultMap[fr.name] = entry{findings: fr.findings, err: fr.err}
	}

	result := &AuditResult{Account: acct, Errors: make(map[string]error)}

	for _, f := range fetchers {
		if a.opts.Skip[f.Name()] {
			continue
		}
		e, ok := resultMap[f.Name()]
		if !ok {
			continue
		}
		if e.err != nil {
			result.Errors[f.Name()] = e.err
			fmt.Fprintf(a.out, "    %-30s ERROR: %v\n", f.Name(), e.err)
		} else {
			result.Findings = append(result.Findings, e.findings...)
			fmt.Fprintf(a.out, "    %-30s %4d finding(s)\n", f.Name(), len(e.findings))
		}
	}

	// Static notices for checks that cannot be performed via NerdGraph.
	if !a.opts.Skip["legacy_conditions"] {
		result.Findings = append(result.Findings, Finding{
			AssetType: "legacy_condition",
			AssetName: "legacy conditions",
			AssetID:   "n/a",
			Location:  "audit limitation",
			Suggestion: "Legacy APM/Browser/Mobile metric conditions cannot be scanned — " +
				"the NerdGraph API field has been removed. Check alert policies manually " +
				"and recreate any remaining legacy conditions as NRQL alert conditions.",
		})
		fmt.Fprintf(a.out, "    %-30s    1 notice(s)\n", "legacy_conditions")
	}

	// Sort for deterministic output: asset type → asset name → location.
	sort.Slice(result.Findings, func(i, j int) bool {
		a, b := result.Findings[i], result.Findings[j]
		if a.AssetType != b.AssetType {
			return a.AssetType < b.AssetType
		}
		if a.AssetName != b.AssetName {
			return a.AssetName < b.AssetName
		}
		return a.Location < b.Location
	})

	return result, nil
}

// AllFetchers returns every registered AuditFetcher in display order.
// Add new asset types here.
func AllFetchers() []AuditFetcher {
	return []AuditFetcher{
		&dashboardsAuditFetcher{},
		&conditionsAuditFetcher{},
		&disabledConditionsAuditFetcher{},
		&workloadsAuditFetcher{},
		&serviceLevelsAuditFetcher{},
		&workflowsAuditFetcher{},
		&syntheticsAuditFetcher{},
		&uncoveredPoliciesAuditFetcher{},
	}
}

// rateLimitedNG wraps a NerdGrapher, acquiring one rate-limiter token before
// each query so individual fetchers stay free of rate-limit concerns.
type rateLimitedNG struct {
	ng      resources.NerdGrapher
	limiter *ratelimit.Limiter
}

func (r *rateLimitedNG) QueryWithResponseAndContext(
	ctx context.Context,
	query string,
	variables map[string]interface{},
	response interface{},
) error {
	if err := r.limiter.Wait(ctx); err != nil {
		return err
	}
	return r.ng.QueryWithResponseAndContext(ctx, query, variables, response)
}

// paginate drives cursor-based pagination, calling fn on each page until it
// returns an empty next-cursor.
func paginate(ctx context.Context, fn func(cursor string) (string, error)) error {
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

// entitySearchCursor returns nil for the first page (required by NerdGraph
// entitySearch) or the cursor string for subsequent pages.
func entitySearchCursor(cursor string) interface{} {
	if cursor == "" {
		return nil
	}
	return cursor
}
