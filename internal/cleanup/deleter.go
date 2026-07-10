package cleanup

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// LegacyConditionDeleter deletes a single non-NRQL alert condition via the
// New Relic REST API v2. Implemented by nrRESTClient in cmd/.
type LegacyConditionDeleter interface {
	DeleteLegacyCondition(ctx context.Context, conditionID int) error
}

// deleteAsset dispatches to the correct operation based on virtual asset type.
func deleteAsset(ctx context.Context, ng resources.NerdGrapher, rest LegacyConditionDeleter, t Target) error {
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

	case "workload_entity":
		return removeWorkloadEntity(ctx, ng, t.AccountID, t.AssetID, t.IDValue)

	case "workflow_entity":
		return removeWorkflowEntity(ctx, ng, t.AccountID, t.AssetID, t.IDValue)

	case "synthetics_monitor":
		// asset_id is the monitor entity GUID
		return deleteSyntheticsMonitor(ctx, ng, t.AssetID)

	case "legacy_condition":
		// asset_id format: "policyId:conditionId"
		return deleteLegacyCondition(ctx, rest, t.AssetID)

	default:
		return fmt.Errorf("unsupported asset type: %q", t.AssetType)
	}
}

func deleteLegacyCondition(ctx context.Context, rest LegacyConditionDeleter, assetID string) error {
	if rest == nil {
		return fmt.Errorf("REST client not configured — cannot delete legacy conditions")
	}
	parts := strings.SplitN(assetID, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("unexpected asset_id format for legacy_condition: %q", assetID)
	}
	conditionID, err := strconv.Atoi(parts[1])
	if err != nil {
		return fmt.Errorf("invalid condition ID in asset_id %q: %w", assetID, err)
	}
	return rest.DeleteLegacyCondition(ctx, conditionID)
}

// ── Full deletions ────────────────────────────────────────────────────────────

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

func deleteSyntheticsMonitor(ctx context.Context, ng resources.NerdGrapher, guid string) error {
	const mutation = `
mutation($guid: EntityGuid!) {
  syntheticsDeleteMonitor(guid: $guid) {
    deletedGuid
  }
}`
	var resp struct {
		SyntheticsDeleteMonitor struct {
			DeletedGUID string `json:"deletedGuid"`
		} `json:"syntheticsDeleteMonitor"`
	}
	return ng.QueryWithResponseAndContext(ctx, mutation, map[string]interface{}{"guid": guid}, &resp)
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

// ── Entity removal (read-modify-write) ───────────────────────────────────────

// removeWorkloadEntity removes a single entity GUID from the static entity list
// of a workload. It fetches the current list by workload entity GUID, drops the
// target GUID, then calls workloadUpdate with the new list.
func removeWorkloadEntity(ctx context.Context, ng resources.NerdGrapher, accountID int, workloadGUID string, entityGUID string) error {
	const fetchQuery = `
query($accountId: Int!, $workloadGuid: EntityGuid!) {
  actor {
    account(id: $accountId) {
      workload {
        collection(guid: $workloadGuid) {
          entities { guid }
        }
      }
    }
  }
}`
	var fetchResp struct {
		Actor struct {
			Account struct {
				Workload struct {
					Collection *struct {
						Entities []struct {
							GUID string `json:"guid"`
						} `json:"entities"`
					} `json:"collection"`
				} `json:"workload"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(ctx, fetchQuery, map[string]interface{}{
		"accountId":    accountID,
		"workloadGuid": workloadGUID,
	}, &fetchResp); err != nil {
		return fmt.Errorf("fetch workload: %w", err)
	}

	coll := fetchResp.Actor.Account.Workload.Collection
	if coll == nil {
		return fmt.Errorf("workload %s not found", workloadGUID)
	}

	// Build updated entity list with the target GUID removed.
	var newGUIDs []string
	removed := false
	for _, e := range coll.Entities {
		if e.GUID == entityGUID {
			removed = true
			continue
		}
		newGUIDs = append(newGUIDs, e.GUID)
	}
	if !removed {
		return fmt.Errorf("entity GUID %s not found in workload %s static entity list", entityGUID, workloadGUID)
	}
	if newGUIDs == nil {
		newGUIDs = []string{} // ensure JSON encodes as [] not null
	}

	const updateMutation = `
mutation($accountId: Int!, $guid: EntityGuid!, $entityGuids: [EntityGuid]!) {
  workloadUpdate(accountId: $accountId, guid: $guid, workload: { entityGuids: $entityGuids }) {
    guid
    entityGuids
  }
}`
	var updateResp struct {
		WorkloadUpdate struct {
			GUID        string   `json:"guid"`
			EntityGUIDs []string `json:"entityGuids"`
		} `json:"workloadUpdate"`
	}

	return ng.QueryWithResponseAndContext(ctx, updateMutation, map[string]interface{}{
		"accountId":   accountID,
		"guid":        workloadGUID,
		"entityGuids": newGUIDs,
	}, &updateResp)
}

// removeWorkflowEntity removes a single entity GUID from all predicates in a
// workflow's issue filter. Predicates that become empty after removal are
// dropped. Returns an error if removing the GUID would leave the filter with
// no predicates — that case must be handled manually.
func removeWorkflowEntity(ctx context.Context, ng resources.NerdGrapher, accountID int, workflowID string, entityGUID string) error {
	// Fetch the workflow's current filter state.
	const fetchQuery = `
query($accountId: Int!, $workflowId: ID!) {
  actor {
    account(id: $accountId) {
      aiWorkflows {
        workflows(filters: { id: $workflowId }) {
          entities {
            id
            issuesFilter {
              type
              predicates {
                attribute
                operator
                values
              }
            }
          }
        }
      }
    }
  }
}`
	var fetchResp struct {
		Actor struct {
			Account struct {
				AIWorkflows struct {
					Workflows struct {
						Entities []struct {
							ID           string `json:"id"`
							IssuesFilter struct {
								Type       string `json:"type"`
								Predicates []struct {
									Attribute string   `json:"attribute"`
									Operator  string   `json:"operator"`
									Values    []string `json:"values"`
								} `json:"predicates"`
							} `json:"issuesFilter"`
						} `json:"entities"`
					} `json:"workflows"`
				} `json:"aiWorkflows"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(ctx, fetchQuery, map[string]interface{}{
		"accountId":  accountID,
		"workflowId": workflowID,
	}, &fetchResp); err != nil {
		return fmt.Errorf("fetch workflow: %w", err)
	}

	entities := fetchResp.Actor.Account.AIWorkflows.Workflows.Entities
	if len(entities) == 0 {
		return fmt.Errorf("workflow %s not found", workflowID)
	}
	wf := entities[0]

	// Rebuild predicates with the target GUID removed.
	removed := false
	var newPredicates []map[string]interface{}
	for _, pred := range wf.IssuesFilter.Predicates {
		var newValues []string
		for _, v := range pred.Values {
			if v == entityGUID {
				removed = true
				continue
			}
			newValues = append(newValues, v)
		}
		if len(newValues) == 0 {
			continue // predicate is now empty — drop it
		}
		newPredicates = append(newPredicates, map[string]interface{}{
			"attribute": pred.Attribute,
			"operator":  pred.Operator,
			"values":    newValues,
		})
	}

	if !removed {
		return fmt.Errorf("entity GUID %s not found in workflow %s filter predicates", entityGUID, workflowID)
	}
	if len(newPredicates) == 0 {
		return fmt.Errorf("removing GUID %s would leave workflow %s with no filter predicates — update manually", entityGUID, workflowID)
	}

	const updateMutation = `
mutation($accountId: Int!, $updateWorkflowData: AiWorkflowsUpdateWorkflowInput!) {
  aiWorkflowsUpdateWorkflow(accountId: $accountId, updateWorkflowData: $updateWorkflowData) {
    workflow { id }
    errors { description type }
  }
}`
	var updateResp struct {
		AiWorkflowsUpdateWorkflow struct {
			Workflow struct {
				ID string `json:"id"`
			} `json:"workflow"`
			Errors []struct {
				Description string `json:"description"`
				Type        string `json:"type"`
			} `json:"errors"`
		} `json:"aiWorkflowsUpdateWorkflow"`
	}

	vars := map[string]interface{}{
		"accountId": accountID,
		"updateWorkflowData": map[string]interface{}{
			"id": workflowID,
			"issuesFilter": map[string]interface{}{
				"type":       wf.IssuesFilter.Type,
				"predicates": newPredicates,
			},
		},
	}

	if err := ng.QueryWithResponseAndContext(ctx, updateMutation, vars, &updateResp); err != nil {
		return fmt.Errorf("update workflow: %w", err)
	}

	if errs := updateResp.AiWorkflowsUpdateWorkflow.Errors; len(errs) > 0 {
		msgs := make([]string, 0, len(errs))
		for _, e := range errs {
			msgs = append(msgs, fmt.Sprintf("%s (%s)", e.Description, e.Type))
		}
		return fmt.Errorf("workflow update failed: %s", strings.Join(msgs, "; "))
	}

	return nil
}
