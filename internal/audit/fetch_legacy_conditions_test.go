package audit

import (
	"context"
	"strings"
	"testing"
)

func legacyCondResp(conditions ...map[string]string) string {
	items := "["
	for i, c := range conditions {
		if i > 0 {
			items += ","
		}
		items += `{"id":"` + c["id"] + `","name":"` + c["name"] + `","type":"` + c["type"] + `","enabled":true}`
	}
	items += "]"
	return `{"actor":{"account":{"alerts":{"conditions":{"conditions":` + items + `}}}}}`
}

func TestLegacyConditionsFetcher_SinglePolicyWithLegacyConditions(t *testing.T) {
	mock := newMock(
		// fetchAllPolicies
		policiesResp(map[string]string{"id": "1", "name": "APM Policy"}),
		// fetchLegacyConditionsForPolicy(policy 1)
		legacyCondResp(
			map[string]string{"id": "10", "name": "Response Time", "type": "APM_APP_METRIC"},
			map[string]string{"id": "11", "name": "Error Rate", "type": "BROWSER_METRIC"},
		),
	)

	findings, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2", len(findings))
	}

	for _, f := range findings {
		if f.AssetType != "alert_condition" {
			t.Errorf("AssetType = %q, want alert_condition", f.AssetType)
		}
		if f.IDType != "" {
			t.Errorf("IDType should be empty for legacy condition finding, got %q", f.IDType)
		}
		if f.Suggestion == "" {
			t.Error("Suggestion should not be empty")
		}
		if f.Location == "" {
			t.Error("Location should not be empty")
		}
	}

	// Verify condition type is included in suggestion
	typeFound := false
	for _, f := range findings {
		if f.AssetName == "Response Time" {
			if !strings.Contains(f.Suggestion, "APM_APP_METRIC") {
				t.Errorf("suggestion should mention condition type APM_APP_METRIC, got: %q", f.Suggestion)
			}
			typeFound = true
		}
	}
	if !typeFound {
		t.Error("expected finding for 'Response Time' condition")
	}
}

func TestLegacyConditionsFetcher_NoPolicies(t *testing.T) {
	mock := newMock(
		policiesResp(), // empty list
	)

	findings, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestLegacyConditionsFetcher_PolicyWithNoLegacyConditions(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "1", "name": "Clean Policy"}),
		legacyCondResp(), // no conditions
	)

	findings, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestLegacyConditionsFetcher_AssetIDFormat(t *testing.T) {
	mock := newMock(
		policiesResp(map[string]string{"id": "7", "name": "P"}),
		legacyCondResp(map[string]string{"id": "99", "name": "Old Alert", "type": "APM_APP_METRIC"}),
	)

	findings, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 42)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	want := "42:99"
	if findings[0].AssetID != want {
		t.Errorf("AssetID = %q, want %q", findings[0].AssetID, want)
	}
}

func TestLegacyConditionsFetcher_PolicyFetchError(t *testing.T) {
	mock := newMock(`not valid json`)

	_, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestLegacyConditionsFetcher_TwoPoliciesBothEmpty(t *testing.T) {
	// Two policies, neither has legacy conditions. Concurrent goroutines both
	// dequeue an empty-conditions response — order does not matter.
	mock := newMock(
		policiesResp(
			map[string]string{"id": "1", "name": "P1"},
			map[string]string{"id": "2", "name": "P2"},
		),
		legacyCondResp(), // P1 or P2 — both empty, same response
		legacyCondResp(), // the other one
	)

	findings, err := (&legacyConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

