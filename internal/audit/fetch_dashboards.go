package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// dashboardsAuditFetcher scans all dashboards in an account for hardcoded IDs
// in widget NRQL queries (rawConfiguration). It performs two-stage fetching:
// first collecting dashboard GUIDs via entitySearch, then fetching each
// dashboard's full content to inspect widget queries.
type dashboardsAuditFetcher struct{}

func (f *dashboardsAuditFetcher) Name() string { return "dashboards" }

func (f *dashboardsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	// Stage 1: collect all dashboard GUIDs and names.
	const searchQuery_tpl = "type = 'DASHBOARD' AND domain = 'VIZ' AND accountId = %d"
	const listQuery = `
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

	type listPage struct {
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

	type dashRef struct {
		guid string
		name string
	}

	var dashboards []dashRef
	sq := fmt.Sprintf(searchQuery_tpl, accountID)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp listPage
		vars := map[string]interface{}{"searchQuery": sq, "cursor": entitySearchCursor(cursor)}
		if err := ng.QueryWithResponseAndContext(ctx, listQuery, vars, &resp); err != nil {
			return "", err
		}
		for _, e := range resp.Actor.EntitySearch.Results.Entities {
			dashboards = append(dashboards, dashRef{guid: e.GUID, name: e.Name})
		}
		return resp.Actor.EntitySearch.Results.NextCursor, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list dashboards: %w", err)
	}

	// Stage 2: fetch each dashboard's widget content and scan for IDs.
	const contentQuery = `
query($guid: EntityGuid!) {
  actor {
    entity(guid: $guid) {
      ... on DashboardEntity {
        pages {
          name
          widgets {
            title
            rawConfiguration
          }
        }
      }
    }
  }
}`

	type contentResp struct {
		Actor struct {
			Entity struct {
				Pages []struct {
					Name    string `json:"name"`
					Widgets []struct {
						Title            string          `json:"title"`
						RawConfiguration json.RawMessage `json:"rawConfiguration"`
					} `json:"widgets"`
				} `json:"pages"`
			} `json:"entity"`
		} `json:"actor"`
	}

	var findings []Finding
	for _, dash := range dashboards {
		var resp contentResp
		vars := map[string]interface{}{"guid": dash.guid}
		if err := ng.QueryWithResponseAndContext(ctx, contentQuery, vars, &resp); err != nil {
			// Skip individual dashboard fetch errors; they don't abort the entire scan.
			continue
		}

		for _, page := range resp.Actor.Entity.Pages {
			for _, widget := range page.Widgets {
				if len(widget.RawConfiguration) == 0 {
					continue
				}
				location := fmt.Sprintf("widget: %s", widget.Title)
				if page.Name != "" {
					location = fmt.Sprintf("page %q · widget: %s", page.Name, widget.Title)
				}
				nrqlQuery := extractWidgetNRQL(widget.RawConfiguration)
				for _, m := range ScanText(string(widget.RawConfiguration), location) {
					findings = append(findings, Finding{
						AssetType: "dashboard",
						AssetName: dash.name,
						AssetID:   dash.guid,
						NRQLQuery: nrqlQuery,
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

// extractWidgetNRQL parses a widget's rawConfiguration JSON and returns all
// nrqlQueries[].query values joined with " | ". Returns "" if none are found.
func extractWidgetNRQL(raw json.RawMessage) string {
	var cfg struct {
		NRQLQueries []struct {
			Query string `json:"query"`
		} `json:"nrqlQueries"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil || len(cfg.NRQLQueries) == 0 {
		return ""
	}
	queries := make([]string, 0, len(cfg.NRQLQueries))
	for _, q := range cfg.NRQLQueries {
		if q.Query != "" {
			queries = append(queries, q.Query)
		}
	}
	return strings.Join(queries, " | ")
}
