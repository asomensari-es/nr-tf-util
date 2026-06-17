package resources

import "context"

// workloadsFetcher fetches New Relic Workloads.
// The Terraform import ID is the numeric workload ID (not the entity GUID).
type workloadsFetcher struct{}

func (f *workloadsFetcher) Name() string       { return "workloads" }
func (f *workloadsFetcher) OutputFile() string { return "workloads" }

func (f *workloadsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	// Workloads are returned in a single page under the account's workloads field.
	const query = `
query($accountId: Int!) {
  actor {
    account(id: $accountId) {
      workloads {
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
				Workloads struct {
					Collections []struct {
						ID   string `json:"id"`
						Name string `json:"name"`
						GUID string `json:"guid"`
					} `json:"collections"`
				} `json:"workloads"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(
		ctx, query, map[string]interface{}{"accountId": accountID}, &resp,
	); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	results := make([]Resource, 0, len(resp.Actor.Account.Workloads.Collections))

	for _, w := range resp.Actor.Account.Workloads.Collections {
		results = append(results, Resource{
			TFType:   "newrelic_workload",
			TFName:   slugify(w.Name, seen),
			ImportID: w.ID, // numeric workload ID, not GUID
			Comment:  w.Name,
		})
	}

	return results, nil
}
