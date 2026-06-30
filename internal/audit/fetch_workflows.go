package audit

import (
	"context"
	"fmt"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// workflowsAuditFetcher scans notification workflows for hardcoded entity IDs
// in their issue filter predicates. A predicate like
//   attribute="entity.guid", values=["MTIz..."]
// is a hardcoded reference that breaks after migration.
type workflowsAuditFetcher struct{}

func (f *workflowsAuditFetcher) Name() string { return "workflows" }

func (f *workflowsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      aiWorkflows {
        workflows(cursor: $cursor) {
          entities {
            id
            name
            issuesFilter {
              predicates {
                attribute
                operator
                values
              }
            }
          }
          nextCursor
        }
      }
    }
  }
}`

	type workflowPage struct {
		Actor struct {
			Account struct {
				AIWorkflows struct {
					Workflows struct {
						Entities []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
							IssuesFilter struct {
								Predicates []struct {
									Attribute string   `json:"attribute"`
									Operator  string   `json:"operator"`
									Values    []string `json:"values"`
								} `json:"predicates"`
							} `json:"issuesFilter"`
						} `json:"entities"`
						NextCursor string `json:"nextCursor"`
					} `json:"workflows"`
				} `json:"aiWorkflows"`
			} `json:"account"`
		} `json:"actor"`
	}

	var findings []Finding

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp workflowPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, wf := range resp.Actor.Account.AIWorkflows.Workflows.Entities {
			for _, pred := range wf.IssuesFilter.Predicates {
				if len(pred.Values) == 0 {
					continue
				}
				// Build a synthetic text fragment to scan:
				// "attribute = 'value1', 'value2'" — lets ScanText pick up entity GUIDs
				// and numeric IDs without duplicating pattern logic.
				valueList := "'" + strings.Join(pred.Values, "', '") + "'"
				text := fmt.Sprintf("%s = %s", pred.Attribute, valueList)
				location := fmt.Sprintf("filter predicate: %s", pred.Attribute)

				for _, m := range ScanText(text, location) {
					findings = append(findings, Finding{
						AssetType: "workflow",
						AssetName: wf.Name,
						AssetID:   wf.ID,
						Location:  m.Location,
						IDType:    m.IDType,
						IDValue:   m.IDValue,
					})
				}
			}
		}
		return resp.Actor.Account.AIWorkflows.Workflows.NextCursor, nil
	})

	return findings, err
}
