package audit

import (
	"encoding/csv"
	"fmt"
	"io"
)

var csvHeaders = []string{
	"account_id", "account_name",
	"asset_type", "asset_id", "asset_name",
	"nrql_query",
	"location", "id_type", "id_value",
	"resolved", "entity_name", "entity_type",
	"suggestion",
}

// WriteCSV writes all findings from results to w in CSV format.
// Each finding produces one row; accounts with no findings produce no rows.
func WriteCSV(w io.Writer, results []*AuditResult) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvHeaders); err != nil {
		return err
	}
	for _, r := range results {
		accountID := fmt.Sprint(r.Account.ID)
		for _, f := range r.Findings {
			resolved := "false"
			if f.Resolved {
				resolved = "true"
			}
			row := []string{
				accountID, r.Account.Name,
				f.AssetType, f.AssetID, f.AssetName,
				f.NRQLQuery,
				f.Location, f.IDType, f.IDValue,
				resolved, f.EntityName, f.EntityType,
				f.Suggestion,
			}
			if err := cw.Write(row); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}
