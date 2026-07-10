package audit

import (
	"context"
	"fmt"
	"strconv"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// LegacyConditionsClient lists non-NRQL (legacy) alert conditions via the
// New Relic REST API v2. These conditions cannot be queried via NerdGraph
// because the relevant query field has been removed from the API.
type LegacyConditionsClient interface {
	// ListLegacyConditions returns all non-NRQL conditions for the given policy.
	// Implementations must handle REST API pagination internally.
	ListLegacyConditions(ctx context.Context, policyID int) ([]LegacyCondition, error)
}

// LegacyCondition is a non-NRQL alert condition as returned by the REST API v2.
type LegacyCondition struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`     // apm_app_metric, browser_metric, mobile_metric, etc.
	Enabled  bool     `json:"enabled"`
	Entities []string `json:"entities"` // entity IDs monitored by the condition
}

// legacyConditionsAuditFetcher scans legacy (non-NRQL) alert conditions for
// hardcoded entity ID references and disabled conditions. It uses NerdGraph to
// list all policies and the REST API v2 to retrieve each policy's conditions,
// since NerdGraph no longer exposes legacy condition data.
//
// When rest is nil, a static notice finding is returned informing the user that
// these conditions could not be scanned.
type legacyConditionsAuditFetcher struct {
	rest LegacyConditionsClient
}

func (f *legacyConditionsAuditFetcher) Name() string { return "legacy_conditions" }

func (f *legacyConditionsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	if f.rest == nil {
		return []Finding{{
			AssetType:  "legacy_condition",
			AssetName:  "legacy conditions",
			AssetID:    "n/a",
			Location:   "audit limitation",
			Suggestion: "Legacy conditions could not be scanned — REST API client not configured.",
		}}, nil
	}

	policies, err := fetchAllPolicies(ctx, ng, accountID)
	if err != nil {
		return nil, err
	}

	var findings []Finding
	for _, policy := range policies {
		policyID, err := strconv.Atoi(policy.ID)
		if err != nil {
			continue
		}

		conditions, err := f.rest.ListLegacyConditions(ctx, policyID)
		if err != nil {
			return nil, fmt.Errorf("policy %s: listing legacy conditions: %w", policy.ID, err)
		}

		for _, cond := range conditions {
			assetID := fmt.Sprintf("%d:%d", policyID, cond.ID)

			// Always surface every legacy condition as a migration target.
			suggestion := fmt.Sprintf("Legacy %s condition — migrate to a NRQL alert condition", cond.Type)
			if !cond.Enabled {
				suggestion = fmt.Sprintf("Disabled legacy %s condition — remove it or migrate to a NRQL alert condition", cond.Type)
			}
			findings = append(findings, Finding{
				AssetType:  "legacy_condition",
				AssetName:  cond.Name,
				AssetID:    assetID,
				Location:   "condition type",
				Suggestion: suggestion,
			})

			// Additionally emit per-entity findings so hardcoded IDs can be resolved.
			idType := legacyConditionIDType(cond.Type)
			for _, entityID := range cond.Entities {
				findings = append(findings, Finding{
					AssetType: "legacy_condition",
					AssetName: cond.Name,
					AssetID:   assetID,
					Location:  "monitored entities list",
					IDType:    idType,
					IDValue:   entityID,
				})
			}
		}
	}
	return findings, nil
}

// legacyConditionIDType maps a legacy condition type to the IDType label used
// in findings so the resolver can match entity IDs to live entities.
func legacyConditionIDType(condType string) string {
	switch condType {
	case "apm_app_metric", "apm_jvm_metric", "apm_kt_metric":
		return "appId"
	case "browser_metric":
		return "browserId"
	case "mobile_metric":
		return "mobileId"
	default:
		return "entityId"
	}
}
