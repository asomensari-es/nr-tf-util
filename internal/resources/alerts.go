package resources

import (
	"context"
	"fmt"
)

// ── Alert policies ────────────────────────────────────────────────────────────

type alertPoliciesFetcher struct{}

func (f *alertPoliciesFetcher) Name() string       { return "alert_policies" }
func (f *alertPoliciesFetcher) OutputFile() string { return "alert_policies" }

func (f *alertPoliciesFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        policiesSearch(cursor: $cursor) {
          policies { id name }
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

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp policyPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, p := range resp.Actor.Account.Alerts.PoliciesSearch.Policies {
			results = append(results, Resource{
				TFType:   "newrelic_alert_policy",
				TFName:   slugify(p.Name, seen),
				ImportID: p.ID,
				Comment:  p.Name,
			})
		}
		return resp.Actor.Account.Alerts.PoliciesSearch.NextCursor, nil
	})

	return results, err
}

// ── NRQL alert conditions ─────────────────────────────────────────────────────

type nrqlConditionsFetcher struct{}

func (f *nrqlConditionsFetcher) Name() string       { return "nrql_conditions" }
func (f *nrqlConditionsFetcher) OutputFile() string { return "nrql_conditions" }

func (f *nrqlConditionsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      alerts {
        nrqlConditionsSearch(cursor: $cursor) {
          nrqlConditions { id name }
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
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"nrqlConditions"`
						NextCursor string `json:"nextCursor"`
					} `json:"nrqlConditionsSearch"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp condPage
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, c := range resp.Actor.Account.Alerts.NrqlConditionsSearch.NrqlConditions {
			results = append(results, Resource{
				TFType:   "newrelic_nrql_alert_condition",
				TFName:   slugify(c.Name, seen),
				ImportID: fmt.Sprintf("%d:%s", accountID, c.ID),
				Comment:  c.Name,
			})
		}
		return resp.Actor.Account.Alerts.NrqlConditionsSearch.NextCursor, nil
	})

	return results, err
}

// ── Muting rules ──────────────────────────────────────────────────────────────

type mutingRulesFetcher struct{}

func (f *mutingRulesFetcher) Name() string       { return "muting_rules" }
func (f *mutingRulesFetcher) OutputFile() string { return "muting_rules" }

func (f *mutingRulesFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!) {
  actor {
    account(id: $accountId) {
      alerts {
        mutingRules {
          id
          name
        }
      }
    }
  }
}`

	var resp struct {
		Actor struct {
			Account struct {
				Alerts struct {
					MutingRules []struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"mutingRules"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(ctx, query, map[string]interface{}{"accountId": accountID}, &resp); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	results := make([]Resource, 0, len(resp.Actor.Account.Alerts.MutingRules))
	for _, r := range resp.Actor.Account.Alerts.MutingRules {
		results = append(results, Resource{
			TFType:   "newrelic_alert_muting_rule",
			TFName:   slugify(r.Name, seen),
			ImportID: fmt.Sprintf("%d:%s", accountID, r.ID),
			Comment:  r.Name,
		})
	}
	return results, nil
}
