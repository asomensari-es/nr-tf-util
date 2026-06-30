package resources

import (
	"context"
	"fmt"
)

// workloadsFetcher fetches New Relic Workloads.
// The Terraform import ID is the numeric workload ID (not the entity GUID).
type workloadsFetcher struct{}

func (f *workloadsFetcher) Name() string       { return "workloads" }
func (f *workloadsFetcher) OutputFile() string { return "workloads" }

func (f *workloadsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	// Workloads are returned in a single page under the account's workloads field.
	// NerdGraph uses the singular "workload" field on Account, not "workloads".
	const query = `
query($accountId: Int!) {
  actor {
    account(id: $accountId) {
      workload {
        collections {
          id
          name
          guid
        }
      }
    }
  }
}`

	var resp struct {
		Actor struct {
			Account struct {
				Workload struct {
					Collections []struct {
						ID   int    `json:"id"`
						Name string `json:"name"`
						GUID string `json:"guid"`
					} `json:"collections"`
				} `json:"workload"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(
		ctx, query, map[string]interface{}{"accountId": accountID}, &resp,
	); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	results := make([]Resource, 0, len(resp.Actor.Account.Workload.Collections))

	for _, w := range resp.Actor.Account.Workload.Collections {
		results = append(results, Resource{
			TFType:   "newrelic_workload",
			TFName:   slugify(w.Name, seen),
			ImportID: fmt.Sprint(w.ID), // numeric workload ID, not GUID
			Comment:  w.Name,
		})
	}

	return results, nil
}
