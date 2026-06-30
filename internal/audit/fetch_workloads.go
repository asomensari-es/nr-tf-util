package audit

import (
	"context"
	"fmt"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// workloadsAuditFetcher scans workloads for two types of hardcoded references:
//  1. Static entity GUIDs — entities explicitly added to the workload by GUID.
//  2. Dynamic entity filter expressions — NerdGraph query strings that may
//     contain hardcoded IDs (e.g. "id = '12345'").
//
// Note: the dynamic filter field name (entitySearchQueries) should be verified
// against the live NerdGraph schema explorer if queries return an error.
type workloadsAuditFetcher struct{}

func (f *workloadsAuditFetcher) Name() string { return "workloads" }

func (f *workloadsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	const query = `
query($accountId: Int!) {
  actor {
    account(id: $accountId) {
      workload {
        collections {
          id
          name
          guid
          entities { guid }
          entitySearchQueries { query }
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
						Entities []struct {
							GUID string `json:"guid"`
						} `json:"entities"`
						EntitySearchQueries []struct {
							Query string `json:"query"`
						} `json:"entitySearchQueries"`
					} `json:"collections"`
				} `json:"workload"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(ctx, query, map[string]interface{}{"accountId": accountID}, &resp); err != nil {
		return nil, err
	}

	var findings []Finding
	for _, wl := range resp.Actor.Account.Workload.Collections {
		assetID := fmt.Sprintf("%d", wl.ID)

		// Static entity GUIDs — each is a direct hardcoded reference.
		for _, entity := range wl.Entities {
			if entity.GUID == "" {
				continue
			}
			findings = append(findings, Finding{
				AssetType: "workload",
				AssetName: wl.Name,
				AssetID:   assetID,
				Location:  "static entity list",
				IDType:    "entityGuid",
				IDValue:   entity.GUID,
			})
		}

		// Dynamic filter expressions — scan for embedded ID patterns.
		for i, esq := range wl.EntitySearchQueries {
			if esq.Query == "" {
				continue
			}
			location := fmt.Sprintf("dynamic filter [%d]", i+1)
			for _, m := range ScanText(esq.Query, location) {
				findings = append(findings, Finding{
					AssetType: "workload",
					AssetName: wl.Name,
					AssetID:   assetID,
					Location:  m.Location,
					IDType:    m.IDType,
					IDValue:   m.IDValue,
				})
			}
		}
	}

	return findings, nil
}
