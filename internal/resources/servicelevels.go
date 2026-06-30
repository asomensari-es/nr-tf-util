package resources

import (
	"context"
	"fmt"
)

// serviceLevelsFetcher fetches New Relic Service Level Indicators (SLIs).
//
// NerdGraph exposes SLIs as entities with domain="EXT" and type="SERVICE_LEVEL".
// The entity GUID is used as the Terraform import ID; the Terraform provider
// also accepts the format "<parentEntityGuid>:<sliId>" but the GUID alone is
// sufficient for `terraform import newrelic_service_level`.
type serviceLevelsFetcher struct{}

func (f *serviceLevelsFetcher) Name() string       { return "service_levels" }
func (f *serviceLevelsFetcher) OutputFile() string { return "service_levels" }

func (f *serviceLevelsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($searchQuery: String!, $cursor: String) {
  actor {
    entitySearch(query: $searchQuery) {
      results(cursor: $cursor) {
        entities {
          guid
          name
        }
        nextCursor
      }
    }
  }
}`

	type entityPage struct {
		Actor struct {
			EntitySearch struct {
				Results struct {
					Entities []struct {
						GUID string `json:"guid"`
						Name string `json:"name"`
					} `json:"entities"`
					NextCursor string `json:"nextCursor"`
				} `json:"results"`
			} `json:"entitySearch"`
		} `json:"actor"`
	}

	searchQuery := fmt.Sprintf(
		"domain = 'EXT' AND type = 'SERVICE_LEVEL' AND accountId = %d",
		accountID,
	)

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp entityPage
		// entitySearch requires null (not "") for the initial cursor.
		var cursorVal interface{}
		if cursor != "" {
			cursorVal = cursor
		}
		vars := map[string]interface{}{"searchQuery": searchQuery, "cursor": cursorVal}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, e := range resp.Actor.EntitySearch.Results.Entities {
			results = append(results, Resource{
				TFType:   "newrelic_service_level",
				TFName:   slugify(e.Name, seen),
				ImportID: e.GUID,
				Comment:  e.Name,
			})
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})

	return results, err
}
