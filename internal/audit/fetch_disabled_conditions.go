package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// disabledConditionsAuditFetcher flags NRQL alert conditions that are disabled.
type disabledConditionsAuditFetcher struct{}

func (f *disabledConditionsAuditFetcher) Name() string { return "disabled_conditions" }

func (f *disabledConditionsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        nrqlConditionsSearch(cursor: $cursor) {
          nrqlConditions {
            id
            name
            enabled
            nrql { query }
          }
          nextCursor
        }
      }
    }
  }
}`

	type condPage struct {
		Actor struct {
			Account struct {
				Alerts struct {
					NrqlConditionsSearch struct {
						NrqlConditions []struct {
							ID      string `json:"id"`
							Name    string `json:"name"`
							Enabled bool   `json:"enabled"`
							NRQL    struct {
								Query string `json:"query"`
							} `json:"nrql"`
						} `json:"nrqlConditions"`
						NextCursor string `json:"nextCursor"`
					} `json:"nrqlConditionsSearch"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	var findings []Finding

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp condPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, c := range resp.Actor.Account.Alerts.NrqlConditionsSearch.NrqlConditions {
			if !c.Enabled {
				findings = append(findings, Finding{
					AssetType:  "nrql_condition",
					AssetName:  c.Name,
					AssetID:    fmt.Sprintf("%d:%s", accountID, c.ID),
					NRQLQuery:  c.NRQL.Query,
					Location:   "condition configuration",
					Suggestion: "Condition is disabled — enable it or remove it to reduce policy noise",
				})
			}
		}
		return resp.Actor.Account.Alerts.NrqlConditionsSearch.NextCursor, nil
	})

	return findings, err
}
