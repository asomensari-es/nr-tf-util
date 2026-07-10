package audit

import (
	"fmt"
	"io"
	"strings"
)

// Print writes a human-readable audit report to w, grouped by account and asset.
func Print(w io.Writer, results []*AuditResult) {
	totalIDRefs := 0
	totalConfigIssues := 0
	totalAssets := 0
	totalUnresolved := 0

	for _, r := range results {
		printAccount(w, r)
		totalAssets += countAffectedAssets(r.Findings)
		for _, f := range r.Findings {
			if f.IDType == "" {
				totalConfigIssues++
			} else {
				totalIDRefs++
				if !f.Resolved {
					totalUnresolved++
				}
			}
		}
	}

	fmt.Fprintf(w, "\n%s\n", strings.Repeat("═", 62))
	fmt.Fprintf(w, "Overall summary\n")
	fmt.Fprintf(w, "  Accounts           : %d\n", len(results))
	if totalIDRefs > 0 {
		fmt.Fprintf(w, "  Hardcoded ID refs  : %d total  (%d resolved, %d unresolved)\n",
			totalIDRefs, totalIDRefs-totalUnresolved, totalUnresolved)
	}
	if totalConfigIssues > 0 {
		fmt.Fprintf(w, "  Config issues      : %d\n", totalConfigIssues)
	}
	if totalIDRefs == 0 && totalConfigIssues == 0 {
		fmt.Fprintf(w, "  Findings           : none\n")
	}
	fmt.Fprintf(w, "  Assets affected    : %d\n", totalAssets)
	fmt.Fprintln(w)
}

func printAccount(w io.Writer, r *AuditResult) {
	fmt.Fprintf(w, "\n%s\n", strings.Repeat("═", 62))

	if len(r.Findings) == 0 {
		fmt.Fprintf(w, "Account: %s (%d)   ✓ no issues found\n",
			r.Account.Name, r.Account.ID)
	} else {
		affected := countAffectedAssets(r.Findings)
		fmt.Fprintf(w, "Account: %s (%d)   findings: %d   assets affected: %d\n",
			r.Account.Name, r.Account.ID, len(r.Findings), affected)
	}
	fmt.Fprintf(w, "%s\n", strings.Repeat("─", 62))

	if len(r.Errors) > 0 {
		fmt.Fprintln(w)
		hasTimeout := false
		for name, err := range r.Errors {
			fmt.Fprintf(w, "  [error] %s: %v\n", name, err)
			if strings.Contains(err.Error(), "deadline exceeded") {
				hasTimeout = true
			}
		}
		if hasTimeout {
			fmt.Fprintln(w, "  hint: one or more fetchers timed out — try --timeout 20m, or use --skip <fetcher> to exclude slow checks")
		}
	}

	if len(r.Findings) == 0 {
		return
	}

	// Group findings by asset (type + ID) preserving the sorted order.
	type assetKey struct{ assetType, assetID string }
	var order []assetKey
	groups := make(map[assetKey][]Finding)

	for _, f := range r.Findings {
		k := assetKey{f.AssetType, f.AssetID}
		if _, exists := groups[k]; !exists {
			order = append(order, k)
		}
		groups[k] = append(groups[k], f)
	}

	for _, k := range order {
		findings := groups[k]
		first := findings[0]

		fmt.Fprintln(w)
		fmt.Fprintf(w, "  %s  %q  (id: %s)\n",
			strings.ToUpper(k.assetType), first.AssetName, first.AssetID)

		// Group by location within this asset.
		type locKey struct{ location string }
		var locOrder []string
		locGroups := make(map[string][]Finding)
		for _, f := range findings {
			if _, exists := locGroups[f.Location]; !exists {
				locOrder = append(locOrder, f.Location)
			}
			locGroups[f.Location] = append(locGroups[f.Location], f)
		}

		for li, loc := range locOrder {
			locFindings := locGroups[loc]
			isLastLoc := li == len(locOrder)-1

			connector := "├─"
			indent := "│  "
			if isLastLoc {
				connector = "└─"
				indent = "   "
			}

			fmt.Fprintf(w, "  %s %s\n", connector, loc)
			for _, f := range locFindings {
				if f.IDType == "" {
					// Config finding — no ID to resolve, just show the suggestion.
					fmt.Fprintf(w, "  %s    %s\n", indent, f.Suggestion)
				} else {
					entityDesc := "[unresolved]"
					if f.Resolved {
						entityDesc = fmt.Sprintf("%s (%s)", f.EntityName, f.EntityType)
					}
					fmt.Fprintf(w, "  %s    %s %s → %s\n", indent, f.IDType, f.IDValue, entityDesc)
					fmt.Fprintf(w, "  %s    suggestion: %s\n", indent, f.Suggestion)
				}
			}
		}
	}
}

func countAffectedAssets(findings []Finding) int {
	seen := make(map[string]bool)
	for _, f := range findings {
		seen[f.AssetType+":"+f.AssetID] = true
	}
	return len(seen)
}
