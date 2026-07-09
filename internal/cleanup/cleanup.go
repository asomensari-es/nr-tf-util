// Package cleanup parses an audit CSV and deletes the identified assets via NerdGraph.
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

// Target is a single asset to be deleted, derived from one audit CSV row.
type Target struct {
	AccountID   int
	AccountName string
	AssetType   string
	AssetID     string
	AssetName   string
	Suggestion  string
}

// SupportedAssetTypes are the asset_type values this package can delete.
var SupportedAssetTypes = map[string]bool{
	"nrql_condition": true,
	"alert_policy":   true,
}

// ParseCSV reads an audit CSV, keeps only config-finding rows (empty id_type)
// that match assetTypes, deduplicates by (account_id, asset_id), and returns
// the list in file order. If assetTypes is empty all supported types are included.
func ParseCSV(r io.Reader, assetTypes []string) ([]Target, error) {
	typeFilter := make(map[string]bool, len(assetTypes))
	for _, t := range assetTypes {
		typeFilter[t] = true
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
		"account_id", "account_name", "asset_type", "asset_id", "asset_name", "id_type", "suggestion",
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

		// Only act on config findings — rows with a non-empty id_type are
		// hardcoded-ID references, not structural issues we can delete away.
		if row[col["id_type"]] != "" {
			continue
		}

		assetType := row[col["asset_type"]]
		if !SupportedAssetTypes[assetType] {
			continue
		}
		if len(typeFilter) > 0 && !typeFilter[assetType] {
			continue
		}

		accountIDStr := row[col["account_id"]]
		accountID, err := strconv.Atoi(accountIDStr)
		if err != nil {
			continue
		}

		assetID := row[col["asset_id"]]
		key := accountIDStr + "|" + assetID
		if seen[key] {
			continue
		}
		seen[key] = true

		targets = append(targets, Target{
			AccountID:   accountID,
			AccountName: row[col["account_name"]],
			AssetType:   assetType,
			AssetID:     assetID,
			AssetName:   row[col["asset_name"]],
			Suggestion:  row[col["suggestion"]],
		})
	}

	return targets, nil
}

// Run prints the deletion plan, confirms with the user (unless dryRun), and
// executes each deletion sequentially. Progress is written to out; the
// confirmation token is read from in.
func Run(ctx context.Context, ng resources.NerdGrapher, targets []Target, dryRun bool, out io.Writer, in io.Reader) error {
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

	fmt.Fprintf(out, "The following assets will be permanently deleted:\n\n")
	for _, g := range groups {
		fmt.Fprintf(out, "  Account %d %q (%d asset(s)):\n", g.id, g.name, len(g.targets))
		for _, t := range g.targets {
			fmt.Fprintf(out, "    [%-16s] %-40q  id: %s\n", t.AssetType, t.AssetName, t.AssetID)
		}
		fmt.Fprintln(out)
	}

	token := fmt.Sprintf("delete %d assets", len(targets))
	fmt.Fprintf(out, "Total: %d asset(s) across %d account(s)\n\n", len(targets), len(groups))

	if dryRun {
		fmt.Fprint(out, "[DRY-RUN — no assets will be deleted]\n")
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
	var deleted, failed int
	for _, t := range targets {
		if err := deleteAsset(ctx, ng, t); err != nil {
			fmt.Fprintf(out, "  FAIL  [%s] %q: %v\n", t.AssetType, t.AssetName, err)
			failed++
		} else {
			fmt.Fprintf(out, "  OK    [%s] %q\n", t.AssetType, t.AssetName)
			deleted++
		}
	}

	fmt.Fprintf(out, "\nDeleted: %d   Failed: %d\n", deleted, failed)
	if failed > 0 {
		return fmt.Errorf("%d deletion(s) failed", failed)
	}
	return nil
}
