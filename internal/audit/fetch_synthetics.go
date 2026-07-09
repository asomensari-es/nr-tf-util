package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// syntheticsAuditFetcher produces two categories of findings:
//  1. Disabled monitors — any monitor type with status "DISABLED" is flagged as a
//     config finding so it can be cleaned up or re-enabled.
//  2. Hardcoded IDs in scripts — SCRIPT_API and SCRIPT_BROWSER monitors whose script
//     text contains hardcoded entity references (appId, entityGuid, hostId, etc.).
//
// Script content is not available on the entitySearch outline type, so a separate
// per-monitor entity fetch is used for the two scripted monitor types.
// The inline fragment type names (SyntheticsScriptApiMonitor / SyntheticsScriptBrowserMonitor)
// should be verified against the live NerdGraph schema explorer if script text comes
// back empty for known scripted monitors.
type syntheticsAuditFetcher struct{}

func (f *syntheticsAuditFetcher) Name() string { return "synthetics_monitors" }

func (f *syntheticsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	// Stage 1: list every monitor, capturing type and runtime status.
	const listQuery = `
query($searchQuery: String!, $cursor: String) {
  actor {
    entitySearch(query: $searchQuery) {
      results(cursor: $cursor) {
        entities {
          guid
          name
          ... on SyntheticMonitorEntityOutline {
            monitorType
            monitorSummary {
              status
            }
          }
        }
        nextCursor
      }
    }
  }
}`

	type monitorEntry struct {
		guid        string
		name        string
		monitorType string
		status      string
	}

	type listPage struct {
		Actor struct {
			EntitySearch struct {
				Results struct {
					Entities []struct {
						GUID        string `json:"guid"`
						Name        string `json:"name"`
						MonitorType string `json:"monitorType"`
						MonitorSummary *struct {
							Status string `json:"status"`
						} `json:"monitorSummary"`
					} `json:"entities"`
					NextCursor string `json:"nextCursor"`
				} `json:"results"`
			} `json:"entitySearch"`
		} `json:"actor"`
	}

	searchFilter := fmt.Sprintf(
		"type = 'MONITOR' AND domain = 'SYNTH' AND accountId = %d",
		accountID,
	)

	var monitors []monitorEntry
	err := paginate(ctx, func(cursor string) (string, error) {
		var resp listPage
		vars := map[string]interface{}{
			"searchQuery": searchFilter,
			"cursor":      entitySearchCursor(cursor),
		}
		if err := ng.QueryWithResponseAndContext(ctx, listQuery, vars, &resp); err != nil {
			return "", err
		}
		for _, e := range resp.Actor.EntitySearch.Results.Entities {
			status := ""
			if e.MonitorSummary != nil {
				status = e.MonitorSummary.Status
			}
			monitors = append(monitors, monitorEntry{
				guid:        e.GUID,
				name:        e.Name,
				monitorType: e.MonitorType,
				status:      status,
			})
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}

	// Stage 2: fetch script text for each scripted monitor and scan for ID patterns.
	// SyntheticsScriptApiMonitor and SyntheticsScriptBrowserMonitor are accessible
	// via actor.account.synthetics, not via actor.entity. Use the dedicated script
	// endpoint which returns SyntheticsMonitorScriptQueryResponse.
	const scriptQuery = `
query($accountId: Int!, $monitorGuid: EntityGuid!) {
  actor {
    account(id: $accountId) {
      synthetics {
        script(monitorGuid: $monitorGuid) {
          text
        }
      }
    }
  }
}`

	type scriptResp struct {
		Actor struct {
			Account struct {
				Synthetics struct {
					Script *struct {
						Text string `json:"text"`
					} `json:"script"`
				} `json:"synthetics"`
			} `json:"account"`
		} `json:"actor"`
	}

	var findings []Finding

	for _, mon := range monitors {
		// Config finding: disabled regardless of monitor type.
		if mon.status == "DISABLED" {
			findings = append(findings, Finding{
				AssetType:  "synthetics_monitor",
				AssetName:  mon.name,
				AssetID:    mon.guid,
				Location:   "monitor configuration",
				Suggestion: "Monitor is disabled — enable it or delete it",
			})
		}

		// Hardcoded ID scan only applies to scripted monitor types.
		if mon.monitorType != "SCRIPT_API" && mon.monitorType != "SCRIPT_BROWSER" {
			continue
		}

		var sresp scriptResp
		vars := map[string]interface{}{"accountId": accountID, "monitorGuid": mon.guid}
		if err := ng.QueryWithResponseAndContext(ctx, scriptQuery, vars, &sresp); err != nil {
			// Skip individual script fetch errors; don't abort the full scan.
			continue
		}
		if sresp.Actor.Account.Synthetics.Script == nil || sresp.Actor.Account.Synthetics.Script.Text == "" {
			continue
		}

		for _, m := range ScanText(sresp.Actor.Account.Synthetics.Script.Text, "monitor script") {
			findings = append(findings, Finding{
				AssetType: "synthetics_monitor",
				AssetName: mon.name,
				AssetID:   mon.guid,
				Location:  m.Location,
				IDType:    m.IDType,
				IDValue:   m.IDValue,
			})
		}
	}

	return findings, nil
}
