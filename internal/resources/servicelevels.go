package resources

import (
	"context"
	"fmt"
)

// serviceLevelsFetcher fetches New Relic Service Level Indicators (SLIs).
// The Terraform import ID is "<entityGuid>:<sliId>".
type serviceLevelsFetcher struct{}

func (f *serviceLevelsFetcher) Name() string       { return "service_levels" }
func (f *serviceLevelsFetcher) OutputFile() string { return "service_levels" }

func (f *serviceLevelsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	// Service level indicators are not paginated in NerdGraph.
	const query = `
query($accountId: Int!) {
  actor {
    account(id: $accountId) {
      serviceLevel {
        indicators {
          id
          name
          guid
          entityGuid
        }
      }
    }
  }
}`

	var resp struct {
		Actor struct {
			Account struct {
				ServiceLevel struct {
					Indicators []struct {
						ID         string `json:"id"`
						Name       string `json:"name"`
						GUID       string `json:"guid"`
						EntityGUID string `json:"entityGuid"`
					} `json:"indicators"`
				} `json:"serviceLevel"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(
		ctx, query, map[string]interface{}{"accountId": accountID}, &resp,
	); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	results := make([]Resource, 0, len(resp.Actor.Account.ServiceLevel.Indicators))

	for _, sli := range resp.Actor.Account.ServiceLevel.Indicators {
		results = append(results, Resource{
			TFType:   "newrelic_service_level",
			TFName:   slugify(sli.Name, seen),
			ImportID: fmt.Sprintf("%s:%s", sli.EntityGUID, sli.ID),
			Comment:  sli.Name,
		})
	}

	return results, nil
}
