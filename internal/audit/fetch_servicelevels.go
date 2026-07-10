package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// serviceLevelsAuditFetcher scans service level indicators (SLIs) for hardcoded
// entityGuid references (the entity each SLI monitors).
//
// SLI entities (domain=EXT, type=SERVICE_LEVEL) are not accessible via
// actor.entities(guids:) with SLI-specific fields, and actor.account.serviceLevels
// does not exist in NerdGraph. Instead, we use entitySearch (which returns base
// EntityOutline fields) and extract the monitored entity GUID from the entity's
// tags — SLI entities expose it as a tag with key "entityGuid".
//
// Event WHERE clause scanning is not implemented here because the events data
// (validEvents/goodEvents/badEvents) is only accessible through a dedicated
// NerdGraph service-level API that is not part of the entity graph.
type serviceLevelsAuditFetcher struct{}

func (f *serviceLevelsAuditFetcher) Name() string { return "service_levels" }

func (f *serviceLevelsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($searchQuery: String!, $cursor: String) {
  actor {
    entitySearch(query: $searchQuery) {
      results(cursor: $cursor) {
        entities {
          guid
          name
          tags { key values }
        }
        nextCursor
      }
    }
  }
}`

	searchFilter := fmt.Sprintf("domain = 'EXT' AND type = 'SERVICE_LEVEL' AND accountId = %d", accountID)

	type entityTag struct {
		Key    string   `json:"key"`
		Values []string `json:"values"`
	}
	type sliOutline struct {
		GUID string      `json:"guid"`
		Name string      `json:"name"`
		Tags []entityTag `json:"tags"`
	}
	type searchPage struct {
		Actor struct {
			EntitySearch struct {
				Results struct {
					Entities   []sliOutline `json:"entities"`
					NextCursor string       `json:"nextCursor"`
				} `json:"results"`
			} `json:"entitySearch"`
		} `json:"actor"`
	}

	tagValue := func(tags []entityTag, key string) string {
		for _, t := range tags {
			if t.Key == key && len(t.Values) > 0 {
				return t.Values[0]
			}
		}
		return ""
	}

	var findings []Finding

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp searchPage
		vars := map[string]interface{}{
			"searchQuery": searchFilter,
			"cursor":      entitySearchCursor(cursor),
		}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}

		for _, sli := range resp.Actor.EntitySearch.Results.Entities {
			entityGUID := tagValue(sli.Tags, "entityGuid")
			if entityGUID != "" {
				findings = append(findings, Finding{
					AssetType: "service_level",
					AssetName: sli.Name,
					AssetID:   sli.GUID,
					Location:  "monitored entity (entityGuid tag)",
					IDType:    "entityGuid",
					IDValue:   entityGUID,
				})
			}
		}

		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})

	return findings, err
}
