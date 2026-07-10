// Package cleanup parses an audit CSV and deletes or updates assets via NerdGraph.
package cleanup

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// Target is a single operation derived from one or more audit CSV rows.
//
// For full-deletion types (nrql_condition, alert_policy), IDValue is empty.
// For entity-removal types (workload_entity, workflow_entity), IDValue holds
// the entity GUID to remove from the parent asset.
type Target struct {
	AccountID   int
	AccountName string
	AssetType   string // virtual type: nrql_condition | alert_policy | workload_entity | workflow_entity
	AssetID     string // parent asset ID
	AssetName   string
	IDValue     string // entity GUID to remove; empty for full-deletion types
	Suggestion  string
}

// SupportedAssetTypes are the virtual --asset-type values this package handles.
var SupportedAssetTypes = map[string]bool{
	"nrql_condition":     true,
	"alert_policy":       true,
	"workload_entity":    true,
	"workflow_entity":    true,
	"synthetics_monitor": true,
	"legacy_condition":   true,
}

// configFindingTypes map a virtual asset type to the asset_type column value it
// matches. These require id_type == "" (config findings).
var configFindingTypes = map[string]string{
	"nrql_condition":     "nrql_condition",
	"alert_policy":       "alert_policy",
	"synthetics_monitor": "synthetics_monitor",
	"legacy_condition":   "legacy_condition",
}

// ParseCSV reads an audit CSV, filters rows to those matching assetTypes,
// deduplicates, and returns the list in file order.
//
// Config-finding types (nrql_condition, alert_policy, synthetics_monitor) select
// rows with an empty id_type column. Entity-removal types (workload_entity,
// workflow_entity) select rows with id_type=entityGuid from their respective
// parent asset types.
// If assetTypes is empty all supported types are included.
func ParseCSV(r io.Reader, assetTypes []string) ([]Target, error) {
	activeTypes := assetTypes
	if len(activeTypes) == 0 {
		activeTypes = make([]string, 0, len(SupportedAssetTypes))
		for t := range SupportedAssetTypes {
			activeTypes = append(activeTypes, t)
		}
	}

	cr := csv.NewReader(r)

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}

	col := make(map[string]int, len(header))
	for i, h := range header {
		col[h] = i
	}

	for _, required := range []string{
		"account_id", "account_name", "asset_type", "asset_id", "asset_name",
		"id_type", "id_value", "location", "suggestion",
	} {
		if _, ok := col[required]; !ok {
			return nil, fmt.Errorf("CSV missing required column %q", required)
		}
	}

	seen := make(map[string]bool)
	var targets []Target

	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV row: %w", err)
		}

		t, matched := matchRow(row, col, activeTypes)
		if !matched {
			continue
		}

		accountIDStr := row[col["account_id"]]
		key := accountIDStr + "|" + t.AssetID + "|" + t.IDValue
		if seen[key] {
			continue
		}
		seen[key] = true
		targets = append(targets, t)
	}

	return targets, nil
}

// matchRow checks whether row matches any of the requested virtual asset types
// and returns the resulting Target. Returns (Target{}, false) if no match.
func matchRow(row []string, col map[string]int, activeTypes []string) (Target, bool) {
	accountIDStr := row[col["account_id"]]
	accountID, err := strconv.Atoi(accountIDStr)
	if err != nil {
		return Target{}, false
	}

	csvAssetType := row[col["asset_type"]]
	idType := row[col["id_type"]]
	idValue := row[col["id_value"]]
	location := row[col["location"]]

	for _, vt := range activeTypes {
		switch vt {
		case "nrql_condition", "alert_policy", "synthetics_monitor", "legacy_condition":
			if idType == "" && csvAssetType == configFindingTypes[vt] {
				return Target{
					AccountID:   accountID,
					AccountName: row[col["account_name"]],
					AssetType:   vt,
					AssetID:     row[col["asset_id"]],
					AssetName:   row[col["asset_name"]],
					Suggestion:  row[col["suggestion"]],
				}, true
			}

		case "workload_entity":
			if csvAssetType == "workload" && idType == "entityGuid" && location == "static entity list" {
				return Target{
					AccountID:   accountID,
					AccountName: row[col["account_name"]],
					AssetType:   "workload_entity",
					AssetID:     row[col["asset_id"]],
					AssetName:   row[col["asset_name"]],
					IDValue:     idValue,
					Suggestion:  row[col["suggestion"]],
				}, true
			}

		case "workflow_entity":
			if csvAssetType == "workflow" && idType == "entityGuid" {
				return Target{
					AccountID:   accountID,
					AccountName: row[col["account_name"]],
					AssetType:   "workflow_entity",
					AssetID:     row[col["asset_id"]],
					AssetName:   row[col["asset_name"]],
					IDValue:     idValue,
					Suggestion:  row[col["suggestion"]],
				}, true
			}
		}
	}

	return Target{}, false
}

// Run prints the operation plan, confirms with the user (unless dryRun), and
// executes each operation sequentially. Progress is written to out; the
// confirmation token is read from in. rest may be nil when REST API access is
// unavailable; legacy_condition targets will error at execution time if so.
func Run(ctx context.Context, ng resources.NerdGrapher, rest LegacyConditionDeleter, targets []Target, dryRun bool, out io.Writer, in io.Reader) error {
	if len(targets) == 0 {
		fmt.Fprintln(out, "No assets matched the filter — nothing to delete.")
		return nil
	}

	// Group targets by account for readable output.
	type acctGroup struct {
		id      int
		name    string
		targets []Target
	}
	var groups []acctGroup
	acctIdx := make(map[int]int)
	for _, t := range targets {
		idx, ok := acctIdx[t.AccountID]
		if !ok {
			idx = len(groups)
			acctIdx[t.AccountID] = idx
			groups = append(groups, acctGroup{id: t.AccountID, name: t.AccountName})
		}
		groups[idx].targets = append(groups[idx].targets, t)
	}

	fmt.Fprintf(out, "The following operations will be executed:\n\n")
	for _, g := range groups {
		fmt.Fprintf(out, "  Account %d %q (%d operation(s)):\n", g.id, g.name, len(g.targets))
		for _, t := range g.targets {
			if t.IDValue != "" {
				fmt.Fprintf(out, "    [%-16s] %-36q  id: %-20s  remove: %s\n",
					t.AssetType, t.AssetName, t.AssetID, t.IDValue)
			} else {
				fmt.Fprintf(out, "    [%-16s] %-36q  id: %s\n",
					t.AssetType, t.AssetName, t.AssetID)
			}
		}
		fmt.Fprintln(out)
	}

	token := fmt.Sprintf("delete %d assets", len(targets))
	fmt.Fprintf(out, "Total: %d operation(s) across %d account(s)\n\n", len(targets), len(groups))

	if dryRun {
		fmt.Fprint(out, "[DRY-RUN — no changes will be made]\n")
		return nil
	}

	fmt.Fprintf(out, "Type %q to confirm (Ctrl-C to cancel): ", token)
	scanner := bufio.NewScanner(in)
	scanner.Scan()
	input := strings.TrimSpace(scanner.Text())
	if input != token {
		return fmt.Errorf("confirmation mismatch — aborting (expected %q, got %q)", token, input)
	}

	fmt.Fprintln(out)
	var succeeded, failed int
	for _, t := range targets {
		if err := deleteAsset(ctx, ng, rest, t); err != nil {
			if t.IDValue != "" {
				fmt.Fprintf(out, "  FAIL  [%s] %q (remove %s): %v\n", t.AssetType, t.AssetName, t.IDValue, err)
			} else {
				fmt.Fprintf(out, "  FAIL  [%s] %q: %v\n", t.AssetType, t.AssetName, err)
			}
			failed++
		} else {
			if t.IDValue != "" {
				fmt.Fprintf(out, "  OK    [%s] %q (removed %s)\n", t.AssetType, t.AssetName, t.IDValue)
			} else {
				fmt.Fprintf(out, "  OK    [%s] %q\n", t.AssetType, t.AssetName)
			}
			succeeded++
		}
	}

	fmt.Fprintf(out, "\nSucceeded: %d   Failed: %d\n", succeeded, failed)
	if failed > 0 {
		return fmt.Errorf("%d operation(s) failed", failed)
	}
	return nil
}
