package resources

import (
	"context"
	"fmt"
)

// monitorTypeToTF maps the NerdGraph SyntheticMonitorEntityOutline.monitorType
// to the correct Terraform resource type. New Relic uses distinct resources
// for each monitor category.
var monitorTypeToTF = map[string]string{
	"SIMPLE":         "newrelic_synthetics_monitor",
	"BROWSER":        "newrelic_synthetics_monitor",
	"SCRIPT_API":     "newrelic_synthetics_script_monitor",
	"SCRIPT_BROWSER": "newrelic_synthetics_script_monitor",
	"STEP_MONITOR":   "newrelic_synthetics_step_monitor",
	"BROKEN_LINKS":   "newrelic_synthetics_broken_links_monitor",
	"CERT_CHECK":     "newrelic_synthetics_cert_check_monitor",
}

// ── Synthetics monitors ───────────────────────────────────────────────────────

type syntheticsMonitorsFetcher struct{}

func (f *syntheticsMonitorsFetcher) Name() string       { return "synthetics_monitors" }
func (f *syntheticsMonitorsFetcher) OutputFile() string { return "synthetics_monitors" }

func (f *syntheticsMonitorsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	// The inline fragment on SyntheticMonitorEntityOutline gives us monitorType,
	// which we need to map to the correct Terraform resource type.
	const query = `
query($searchQuery: String!, $cursor: String) {
  actor {
    entitySearch(query: $searchQuery) {
      results(cursor: $cursor) {
        entities {
          guid
          name
          ... on SyntheticMonitorEntityOutline {
            monitorType
          }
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
						GUID        string `json:"guid"`
						Name        string `json:"name"`
						MonitorType string `json:"monitorType"`
					} `json:"entities"`
					NextCursor string `json:"nextCursor"`
				} `json:"results"`
			} `json:"entitySearch"`
		} `json:"actor"`
	}

	searchQuery := fmt.Sprintf(
		"type = 'MONITOR' AND domain = 'SYNTH' AND accountId = %d",
		accountID,
	)

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp entityPage
		// entitySearch requires null (not "") for the initial cursor; passing an
		// empty string causes an "Invalid cursor value" API error.
		var cursorVal interface{}
		if cursor != "" {
			cursorVal = cursor
		}
		vars := map[string]interface{}{"searchQuery": searchQuery, "cursor": cursorVal}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, e := range resp.Actor.EntitySearch.Results.Entities {
			tfType, ok := monitorTypeToTF[e.MonitorType]
			if !ok {
				// Unknown type — fall back to the base resource.
				tfType = "newrelic_synthetics_monitor"
			}
			results = append(results, Resource{
				TFType:   tfType,
				TFName:   slugify(e.Name, seen),
				ImportID: e.GUID,
				Comment:  e.Name,
			})
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})

	return results, err
}

// ── Dashboards ────────────────────────────────────────────────────────────────

type dashboardsFetcher struct{}

func (f *dashboardsFetcher) Name() string       { return "dashboards" }
func (f *dashboardsFetcher) OutputFile() string { return "dashboards" }

func (f *dashboardsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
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
		"type = 'DASHBOARD' AND domain = 'VIZ' AND accountId = %d",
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
				TFType:   "newrelic_one_dashboard",
				TFName:   slugify(e.Name, seen),
				ImportID: e.GUID,
				Comment:  e.Name,
			})
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})

	return results, err
}
