package audit

import (
	"context"
	"testing"
)

// policiesResp builds a single-page policiesSearch response.
func policiesResp(policies ...map[string]string) string {
	items := "["
	for i, p := range policies {
		if i > 0 {
			items += ","
		}
		items += `{"id":"` + p["id"] + `","name":"` + p["name"] + `"}`
	}
	items += "]"
	return `{"actor":{"account":{"alerts":{"policiesSearch":{"policies":` + items + `,"nextCursor":""}}}}}`
}

// conditionsResp builds a single-page nrqlConditionsSearch response.
func conditionsResp(conditions ...map[string]string) string {
	items := "["
	for i, c := range conditions {
		if i > 0 {
			items += ","
		}
		enabled := c["enabled"]
		if enabled == "" {
			enabled = "false"
		}
		items += `{"policyId":"` + c["policyId"] + `","enabled":` + enabled + `}`
	}
	items += "]"
	return `{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{"nrqlConditions":` + items + `,"nextCursor":""}}}}}`
}

// workflowsFilterResp builds a single-page aiWorkflows response.
func workflowsFilterResp(filterType string, policyIDs ...string) string {
	preds := "[]"
	if len(policyIDs) > 0 {
		vals := `"`
		for i, id := range policyIDs {
			if i > 0 {
				vals += `","`
			}
			vals += id
		}
		vals += `"`
		preds = `[{"attribute":"labels.policyIds","values":[` + vals + `]}]`
	}
	return `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{"issuesFilter":{"type":"` + filterType + `","predicates":` + preds + `}}],"nextCursor":""}}}}}`
}

func TestUncoveredPoliciesFetcher_ZeroConditions(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "1", "name": "Empty Policy"}),
		conditionsResp(), // no conditions at all
		workflowsFilterResp("FILTER"),
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetName != "Empty Policy" {
		t.Errorf("AssetName = %q, want Empty Policy", f.AssetName)
	}
	if f.Location != "policy conditions" {
		t.Errorf("Location = %q, want policy conditions", f.Location)
	}
}

func TestUncoveredPoliciesFetcher_EnabledConditionNoWorkflow(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "1", "name": "Silent Policy"}),
		conditionsResp(map[string]string{"policyId": "1", "enabled": "true"}),
		workflowsFilterResp("FILTER"), // filter type, no policyIds
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	if findings[0].Location != "policy notification" {
		t.Errorf("Location = %q, want policy notification", findings[0].Location)
	}
}

func TestUncoveredPoliciesFetcher_EnabledConditionCoveredByWorkflow(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "1", "name": "Covered Policy"}),
		conditionsResp(map[string]string{"policyId": "1", "enabled": "true"}),
		workflowsFilterResp("FILTER", "1"), // explicitly targets policy "1"
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0 (policy is covered)", len(findings))
	}
}

func TestUncoveredPoliciesFetcher_AllConditionsDisabled_NoNotificationFinding(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "1", "name": "All Disabled"}),
		conditionsResp(map[string]string{"policyId": "1", "enabled": "false"}),
		workflowsFilterResp("FILTER"), // no coverage, but should not be flagged
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should have no "notification" finding because all conditions are disabled.
	// The policy HAS conditions (not 0), so no "zero conditions" finding either.
	for _, f := range findings {
		if f.Location == "policy notification" {
			t.Errorf("policy with all-disabled conditions should not be flagged for notification")
		}
	}
}

func TestUncoveredPoliciesFetcher_ViewAllWorkflow_NoNotificationFindings(t *testing.T) {
	mock := newMock(
		policiesResp(
			map[string]string{"id": "1", "name": "Policy A"},
			map[string]string{"id": "2", "name": "Policy B"},
		),
		conditionsResp(
			map[string]string{"policyId": "1", "enabled": "true"},
			map[string]string{"policyId": "2", "enabled": "true"},
		),
		workflowsFilterResp("VIEW_ALL"), // catch-all — covers everything
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, f := range findings {
		if f.Location == "policy notification" {
			t.Errorf("VIEW_ALL workflow should prevent any notification findings, got: %+v", f)
		}
	}
}

func TestUncoveredPoliciesFetcher_MixedPolicies(t *testing.T) {
	// P1: zero conditions → zero-conditions finding
	// P2: enabled condition, no workflow coverage → notification finding
	// P3: enabled condition, covered → no finding
	mock := newMock(
		policiesResp(
			map[string]string{"id": "1", "name": "P1"},
			map[string]string{"id": "2", "name": "P2"},
			map[string]string{"id": "3", "name": "P3"},
		),
		conditionsResp(
			map[string]string{"policyId": "2", "enabled": "true"},
			map[string]string{"policyId": "3", "enabled": "true"},
		),
		workflowsFilterResp("FILTER", "3"), // only P3 is covered
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (P1 empty, P2 no notification)", len(findings))
	}

	byPolicy := map[string]string{}
	for _, f := range findings {
		byPolicy[f.AssetName] = f.Location
	}
	if byPolicy["P1"] != "policy conditions" {
		t.Errorf("P1 finding location = %q, want policy conditions", byPolicy["P1"])
	}
	if byPolicy["P2"] != "policy notification" {
		t.Errorf("P2 finding location = %q, want policy notification", byPolicy["P2"])
	}
}

func TestUncoveredPoliciesFetcher_NoPolicies(t *testing.T) {
	mock := newMock(
		policiesResp(),
		conditionsResp(),
		workflowsFilterResp("FILTER"),
	)

	findings, err := (&uncoveredPoliciesAuditFetcher{}).Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}
