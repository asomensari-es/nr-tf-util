package cleanup

import (
	"context"
	"fmt"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// deleteAsset dispatches to the correct NerdGraph mutation based on asset type.
func deleteAsset(ctx context.Context, ng resources.NerdGrapher, t Target) error {
	switch t.AssetType {
	case "nrql_condition":
		// asset_id format: "accountId:conditionId"
		parts := strings.SplitN(t.AssetID, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("unexpected asset_id format for nrql_condition: %q", t.AssetID)
		}
		return deleteNRQLCondition(ctx, ng, t.AccountID, parts[1])
	case "alert_policy":
		// asset_id is the bare policy ID (no account prefix)
		return deleteAlertPolicy(ctx, ng, t.AccountID, t.AssetID)
	default:
		return fmt.Errorf("unsupported asset type: %q", t.AssetType)
	}
}

func deleteNRQLCondition(ctx context.Context, ng resources.NerdGrapher, accountID int, conditionID string) error {
	const mutation = `
mutation($accountId: Int!, $id: ID!) {
  alertsNrqlConditionDelete(accountId: $accountId, id: $id) {
    id
  }
}`
	var resp struct {
		AlertsNrqlConditionDelete struct {
			ID string `json:"id"`
		} `json:"alertsNrqlConditionDelete"`
	}
	vars := map[string]interface{}{"accountId": accountID, "id": conditionID}
	return ng.QueryWithResponseAndContext(ctx, mutation, vars, &resp)
}

func deleteAlertPolicy(ctx context.Context, ng resources.NerdGrapher, accountID int, policyID string) error {
	const mutation = `
mutation($accountId: Int!, $id: ID!) {
  alertsPolicyDelete(accountId: $accountId, id: $id) {
    id
  }
}`
	var resp struct {
		AlertsPolicyDelete struct {
			ID string `json:"id"`
		} `json:"alertsPolicyDelete"`
	}
	vars := map[string]interface{}{"accountId": accountID, "id": policyID}
	return ng.QueryWithResponseAndContext(ctx, mutation, vars, &resp)
}
