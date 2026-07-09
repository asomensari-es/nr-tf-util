package audit

import (
	"context"
	"fmt"
	"sync"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// legacyConditionsAuditFetcher flags APM / Browser / Mobile metric alert conditions
// (non-NRQL types) that should be migrated to NRQL conditions.
//
// NerdGraph has no account-wide search for these — they are only accessible per
// policy via alerts.conditions(policyId). This fetcher fetches all policies first,
// then fires one concurrent NerdGraph request per policy (all going through the
// shared rate limiter). Verify the field name against the NerdGraph schema explorer
// if queries return an error.
type legacyConditionsAuditFetcher struct{}

func (f *legacyConditionsAuditFetcher) Name() string { return "legacy_conditions" }

func (f *legacyConditionsAuditFetcher) Fetch(ctx context.Context, ng resources.NerdGrapher, accountID int) ([]Finding, error) {
	policies, err := fetchAllPolicies(ctx, ng, accountID)
	if err != nil {
		return nil, err
	}

	type policyResult struct {
		findings []Finding
		err      error
	}

	ch := make(chan policyResult, len(policies))
	var wg sync.WaitGroup

	for _, p := range policies {
		p := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			findings, err := fetchLegacyConditionsForPolicy(ctx, ng, accountID, p)
			ch <- policyResult{findings: findings, err: err}
		}()
	}
	go func() { wg.Wait(); close(ch) }()

	var findings []Finding
	var firstErr error
	for r := range ch {
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		findings = append(findings, r.findings...)
	}
	return findings, firstErr
}

func fetchLegacyConditionsForPolicy(ctx context.Context, ng resources.NerdGrapher, accountID int, policy policyRef) ([]Finding, error) {
	const query = `
query($accountId: Int!, $policyId: ID!) {
  actor {
    account(id: $accountId) {
      alerts {
        conditions(policyId: $policyId) {
          conditions {
            id
            name
            type
            enabled
          }
        }
      }
    }
  }
}`

	type condResp struct {
		Actor struct {
			Account struct {
				Alerts struct {
					Conditions struct {
						Conditions []struct {
							ID      string `json:"id"`
							Name    string `json:"name"`
							Type    string `json:"type"`
							Enabled bool   `json:"enabled"`
						} `json:"conditions"`
					} `json:"conditions"`
				} `json:"alerts"`
			} `json:"account"`
		} `json:"actor"`
	}

	var resp condResp
	vars := map[string]interface{}{"accountId": accountID, "policyId": policy.ID}
	if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
		return nil, fmt.Errorf("policy %s (%s): %w", policy.ID, policy.Name, err)
	}

	var findings []Finding
	for _, c := range resp.Actor.Account.Alerts.Conditions.Conditions {
		findings = append(findings, Finding{
			AssetType:  "alert_condition",
			AssetName:  c.Name,
			AssetID:    fmt.Sprintf("%d:%s", accountID, c.ID),
			Location:   fmt.Sprintf("policy: %s", policy.Name),
			Suggestion: fmt.Sprintf("Legacy %s condition — recreate as a NRQL alert condition for long-term support", c.Type),
		})
	}
	return findings, nil
}
