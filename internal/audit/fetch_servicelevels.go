package audit

import (
	"context"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// serviceLevelsAuditFetcher scans service level indicators (SLIs) for two types
// of hardcoded references:
//  1. entityGuid — the entity the SLI is monitoring (direct field, always present).
//  2. Hardcoded IDs in the events WHERE clauses (validEvents, goodEvents, badEvents).
//
// Uses actor.account.serviceLevels.serviceLevelIndicators directly; the two-phase
// entitySearch + actor.entities approach fails because service level entities are
// returned as ExternalEntity by entities(guids:) which has no SLI-specific fields,
// and ServiceLevelIndicatorEntity is not a valid NerdGraph type.
type serviceLevelsAuditFetcher struct{}

func (f *serviceLevelsAuditFetcher) Name() string { return "service_levels" }

func (f *serviceLevelsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      serviceLevels {
        serviceLevelIndicators(cursor: $cursor) {
          nextCursor
          entities {
            guid
            name
            entityGuid
            events {
              validEvents { from where }
              goodEvents  { from where }
              badEvents   { from where }
            }
          }
        }
      }
    }
  }
}`

	type sliEntry struct {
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

	type page struct {
		Actor struct {
			Account struct {
				ServiceLevels struct {
					ServiceLevelIndicators struct {
						NextCursor string     `json:"nextCursor"`
						Entities   []sliEntry `json:"entities"`
					} `json:"serviceLevelIndicators"`
				} `json:"serviceLevels"`
			} `json:"account"`
		} `json:"actor"`
	}

	var findings []Finding

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp page
		vars := map[string]interface{}{
			"accountId": accountID,
			"cursor":    entitySearchCursor(cursor),
		}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}

		for _, sli := range resp.Actor.Account.ServiceLevels.ServiceLevelIndicators.Entities {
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

		return resp.Actor.Account.ServiceLevels.ServiceLevelIndicators.NextCursor, nil
	})

	return findings, err
}
