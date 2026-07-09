package audit

import (
	"context"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// uncoveredPoliciesAuditFetcher flags two classes of alert policy problems:
//  1. Policies with no NRQL conditions at all.
//  2. Policies with at least one enabled condition but no aiWorkflow routing their alerts.
//     Policies whose conditions are all disabled are skipped for check 2.
type uncoveredPoliciesAuditFetcher struct{}

func (f *uncoveredPoliciesAuditFetcher) Name() string { return "uncovered_alert_policies" }

func (f *uncoveredPoliciesAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	policies, err := fetchAllPolicies(ctx, ng, accountID)
	if err != nil {
		return nil, err
	}

	enabledPolicyIDs, policiesWithConditions, err := fetchPolicyConditionSets(ctx, ng, accountID)
	if err != nil {
		return nil, err
	}

	allCovered, coveredPolicyIDs, err := fetchCoveredPolicyIDs(ctx, ng, accountID)
	if err != nil {
		return nil, err
	}

	var findings []Finding
	for _, p := range policies {
		if !policiesWithConditions[p.ID] {
			findings = append(findings, Finding{
				AssetType:  "alert_policy",
				AssetName:  p.Name,
				AssetID:    p.ID,
				Location:   "policy conditions",
				Suggestion: "Policy has no conditions — it will never generate alerts",
			})
			continue
		}
		if !allCovered && enabledPolicyIDs[p.ID] && !coveredPolicyIDs[p.ID] {
			findings = append(findings, Finding{
				AssetType:  "alert_policy",
				AssetName:  p.Name,
				AssetID:    p.ID,
				Location:   "policy notification",
				Suggestion: "Policy has active conditions but no workflow is routing its alerts — they will fire silently",
			})
		}
	}
	return findings, nil
}

type policyRef struct {
	ID   string
	Name string
}

func fetchAllPolicies(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]policyRef, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        policiesSearch(cursor: $cursor) {
          policies {
            id
            name
          }
          nextCursor
        }
      }
    }
  }
}`

	type policyPage struct {
		Actor struct {
			Account struct {
				Alerts struct {
					PoliciesSearch struct {
						Policies []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"policies"`
						NextCursor string `json:"nextCursor"`
					} `json:"policiesSearch"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	var policies []policyRef
	err := paginate(ctx, func(cursor string) (string, error) {
		var resp policyPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, p := range resp.Actor.Account.Alerts.PoliciesSearch.Policies {
			policies = append(policies, policyRef{ID: p.ID, Name: p.Name})
		}
		return resp.Actor.Account.Alerts.PoliciesSearch.NextCursor, nil
	})
	return policies, err
}

// fetchPolicyConditionSets returns two sets built from a single conditions scan:
//   - enabledPolicyIDs: policies with at least one enabled condition
//   - policiesWithConditions: policies with at least one condition (enabled or not)
func fetchPolicyConditionSets(ctx context.Context, ng resources.NerdGrapher, accountID int) (enabledPolicyIDs, policiesWithConditions map[string]bool, err error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        nrqlConditionsSearch(cursor: $cursor) {
          nrqlConditions {
            policyId
            enabled
          }
          nextCursor
        }
      }
    }
  }
}`

	type condPage struct {
		Actor struct {
			Account struct {
				Alerts struct {
					NrqlConditionsSearch struct {
						NrqlConditions []struct {
							PolicyID string `json:"policyId"`
							Enabled  bool   `json:"enabled"`
						} `json:"nrqlConditions"`
						NextCursor string `json:"nextCursor"`
					} `json:"nrqlConditionsSearch"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	enabledPolicyIDs = make(map[string]bool)
	policiesWithConditions = make(map[string]bool)
	err = paginate(ctx, func(cursor string) (string, error) {
		var resp condPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, c := range resp.Actor.Account.Alerts.NrqlConditionsSearch.NrqlConditions {
			policiesWithConditions[c.PolicyID] = true
			if c.Enabled {
				enabledPolicyIDs[c.PolicyID] = true
			}
		}
		return resp.Actor.Account.Alerts.NrqlConditionsSearch.NextCursor, nil
	})
	return enabledPolicyIDs, policiesWithConditions, err
}

// fetchCoveredPolicyIDs returns allCovered=true if any workflow has type=VIEW_ALL
// (meaning it routes all issues regardless of policy). Otherwise it returns the
// set of policy IDs explicitly targeted via labels.policyIds predicates.
func fetchCoveredPolicyIDs(ctx context.Context, ng resources.NerdGrapher, accountID int) (allCovered bool, covered map[string]bool, err error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      aiWorkflows {
        workflows(cursor: $cursor) {
          entities {
            issuesFilter {
              type
              predicates {
                attribute
                values
              }
            }
          }
          nextCursor
        }
      }
    }
  }
}`

	type workflowPage struct {
		Actor struct {
			Account struct {
				AIWorkflows struct {
					Workflows struct {
						Entities []struct {
							IssuesFilter struct {
								Type       string `json:"type"`
								Predicates []struct {
									Attribute string   `json:"attribute"`
									Values    []string `json:"values"`
								} `json:"predicates"`
							} `json:"issuesFilter"`
						} `json:"entities"`
						NextCursor string `json:"nextCursor"`
					} `json:"workflows"`
				} `json:"aiWorkflows"`
			} `json:"account"`
		} `json:"actor"`
	}

	covered = make(map[string]bool)
	err = paginate(ctx, func(cursor string) (string, error) {
		if allCovered {
			return "", nil // early exit once a VIEW_ALL workflow is found
		}
		var resp workflowPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, wf := range resp.Actor.Account.AIWorkflows.Workflows.Entities {
			if wf.IssuesFilter.Type == "VIEW_ALL" {
				allCovered = true
				return "", nil
			}
			for _, pred := range wf.IssuesFilter.Predicates {
				if pred.Attribute == "labels.policyIds" {
					for _, v := range pred.Values {
						covered[v] = true
					}
				}
			}
		}
		return resp.Actor.Account.AIWorkflows.Workflows.NextCursor, nil
	})
	return allCovered, covered, err
}
