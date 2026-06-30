package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// serviceLevelsAuditFetcher scans service level indicators (SLIs) for two types
// of hardcoded references:
//  1. entityGuid — the entity the SLI is monitoring (direct field, always present).
//  2. Hardcoded IDs in the events WHERE clauses (validEvents, goodEvents, badEvents).
//
// NerdGraph does not expose SLIs under account.serviceLevel; they are entities with
// domain="EXT" and type="SERVICE_LEVEL". A two-phase approach is used:
//   Phase 1 — entitySearch to collect SLI entity GUIDs.
//   Phase 2 — entities(guids: [...]) with an inline fragment to get SLI-specific fields.
type serviceLevelsAuditFetcher struct{}

func (f *serviceLevelsAuditFetcher) Name() string { return "service_levels" }

func (f *serviceLevelsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	// Phase 1: collect all SLI entity GUIDs via entitySearch.
	const searchQuery = `
query($searchQuery: String!, $cursor: String) {
  actor {
    entitySearch(query: $searchQuery) {
      results(cursor: $cursor) {
        entities { guid name }
        nextCursor
      }
    }
  }
}`

	// Phase 2: fetch SLI-specific fields for a batch of GUIDs.
	const detailQuery = `
query($guids: [EntityGuid]!) {
  actor {
    entities(guids: $guids) {
      guid
      name
      ... on ServiceLevelIndicatorEntity {
        entityGuid
        events {
          validEvents { from where }
          goodEvents  { from where }
          badEvents   { from where }
        }
      }
    }
  }
}`

	type searchPage struct {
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

	type sliDetail struct {
		GUID       string `json:"guid"`
		Name       string `json:"name"`
		EntityGUID string `json:"entityGuid"`
		Events     struct {
			ValidEvents *struct {
				From  string `json:"from"`
				Where string `json:"where"`
			} `json:"validEvents"`
			GoodEvents *struct {
				From  string `json:"from"`
				Where string `json:"where"`
			} `json:"goodEvents"`
			BadEvents *struct {
				From  string `json:"from"`
				Where string `json:"where"`
			} `json:"badEvents"`
		} `json:"events"`
	}

	type detailResp struct {
		Actor struct {
			Entities []sliDetail `json:"entities"`
		} `json:"actor"`
	}

	// Phase 1: collect SLI GUIDs.
	searchFilter := fmt.Sprintf(
		"domain = 'EXT' AND type = 'SERVICE_LEVEL' AND accountId = %d",
		accountID,
	)

	var guids []string
	err := paginate(ctx, func(cursor string) (string, error) {
		var resp searchPage
		vars := map[string]interface{}{
			"searchQuery": searchFilter,
			"cursor":      entitySearchCursor(cursor),
		}
		if err := ng.QueryWithResponseAndContext(ctx, searchQuery, vars, &resp); err != nil {
			return "", err
		}
		for _, e := range resp.Actor.EntitySearch.Results.Entities {
			guids = append(guids, e.GUID)
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}
	if len(guids) == 0 {
		return nil, nil
	}

	// Phase 2: fetch SLI details in batches of 25.
	const batchSize = 25
	var findings []Finding

	for i := 0; i < len(guids); i += batchSize {
		end := i + batchSize
		if end > len(guids) {
			end = len(guids)
		}

		var resp detailResp
		vars := map[string]interface{}{"guids": guids[i:end]}
		if err := ng.QueryWithResponseAndContext(ctx, detailQuery, vars, &resp); err != nil {
			return findings, err
		}

		for _, sli := range resp.Actor.Entities {
			if sli.EntityGUID != "" {
				findings = append(findings, Finding{
					AssetType: "service_level",
					AssetName: sli.Name,
					AssetID:   sli.GUID,
					Location:  "monitored entity (entityGuid field)",
					IDType:    "entityGuid",
					IDValue:   sli.EntityGUID,
				})
			}

			type eventClause struct {
				label string
				where string
			}
			var clauses []eventClause
			if sli.Events.ValidEvents != nil && sli.Events.ValidEvents.Where != "" {
				clauses = append(clauses, eventClause{"validEvents.where", sli.Events.ValidEvents.Where})
			}
			if sli.Events.GoodEvents != nil && sli.Events.GoodEvents.Where != "" {
				clauses = append(clauses, eventClause{"goodEvents.where", sli.Events.GoodEvents.Where})
			}
			if sli.Events.BadEvents != nil && sli.Events.BadEvents.Where != "" {
				clauses = append(clauses, eventClause{"badEvents.where", sli.Events.BadEvents.Where})
			}

			for _, clause := range clauses {
				for _, m := range ScanText(clause.where, "events: "+clause.label) {
					findings = append(findings, Finding{
						AssetType: "service_level",
						AssetName: sli.Name,
						AssetID:   sli.GUID,
						Location:  m.Location,
						IDType:    m.IDType,
						IDValue:   m.IDValue,
					})
				}
			}
		}
	}

	return findings, nil
}
