package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// conditionsAuditFetcher scans all NRQL alert conditions for hardcoded IDs
// in their NRQL query strings.
type conditionsAuditFetcher struct{}

func (f *conditionsAuditFetcher) Name() string { return "nrql_conditions" }

func (f *conditionsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        nrqlConditionsSearch(cursor: $cursor) {
          nrqlConditions {
            id
            name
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
							ID   string `json:"id"`
							Name string `json:"name"`
							NRQL struct {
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
			for _, m := range ScanText(c.NRQL.Query, "condition query") {
				findings = append(findings, Finding{
					AssetType: "nrql_condition",
					AssetName: c.Name,
					AssetID:   fmt.Sprintf("%d:%s", accountID, c.ID),
					NRQLQuery: c.NRQL.Query,
					Location:  m.Location,
					IDType:    m.IDType,
					IDValue:   m.IDValue,
				})
			}
		}
		return resp.Actor.Account.Alerts.NrqlConditionsSearch.NextCursor, nil
	})

	return findings, err
}
