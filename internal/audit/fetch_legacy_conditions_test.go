package audit

import (
	"context"
	"fmt"
	"testing"
)

// mockRESTClient implements LegacyConditionsClient for tests. It maps
// policyID → []LegacyCondition and returns an error for any unmapped ID.
type mockRESTClient struct {
	data map[int][]LegacyCondition
}

func newMockREST(entries map[int][]LegacyCondition) *mockRESTClient {
	return &mockRESTClient{data: entries}
}

func (m *mockRESTClient) ListLegacyConditions(_ context.Context, policyID int) ([]LegacyCondition, error) {
	if conds, ok := m.data[policyID]; ok {
		return conds, nil
	}
	return nil, fmt.Errorf("unexpected policyID %d in mock", policyID)
}

// legacyPoliciesResp builds a mock NerdGraph policiesSearch response with a cursor.
func legacyPoliciesResp(nextCursor string, policies ...map[string]string) string {
	items := "["
	for i, p := range policies {
		if i > 0 {
			items += ","
		}
		items += `{"id":"` + p["id"] + `","name":"` + p["name"] + `"}`
	}
	items += "]"
	return `{"actor":{"account":{"alerts":{"policiesSearch":{"policies":` + items + `,"nextCursor":"` + nextCursor + `"}}}}}`
}

func TestLegacyConditionsAuditFetcher_NilRest(t *testing.T) {
	f := &legacyConditionsAuditFetcher{rest: nil}
	findings, err := f.Fetch(context.Background(), newMock(), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1 (static notice)", len(findings))
	}
	if findings[0].AssetType != "legacy_condition" {
		t.Errorf("AssetType = %q, want legacy_condition", findings[0].AssetType)
	}
	if findings[0].IDType != "" {
		t.Errorf("IDType should be empty for notice finding, got %q", findings[0].IDType)
	}
}

func TestLegacyConditionsAuditFetcher_NoPolicies(t *testing.T) {
	ng := newMock(legacyPoliciesResp(""))
	f := &legacyConditionsAuditFetcher{rest: newMockREST(nil)}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestLegacyConditionsAuditFetcher_NoLegacyConditions(t *testing.T) {
	ng := newMock(legacyPoliciesResp("", map[string]string{"id": "10", "name": "P1"}))
	rest := newMockREST(map[int][]LegacyCondition{10: {}})
	f := &legacyConditionsAuditFetcher{rest: rest}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestLegacyConditionsAuditFetcher_EntityIDs(t *testing.T) {
	ng := newMock(legacyPoliciesResp("", map[string]string{"id": "10", "name": "APM Alerts"}))
	rest := newMockREST(map[int][]LegacyCondition{
		10: {{
			ID:       55,
			Name:     "Response Time",
			Type:     "apm_app_metric",
			Enabled:  true,
			Entities: []string{"111111", "222222"},
		}},
	})
	f := &legacyConditionsAuditFetcher{rest: rest}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (one per entity ID)", len(findings))
	}
	for _, fi := range findings {
		if fi.AssetType != "legacy_condition" {
			t.Errorf("AssetType = %q, want legacy_condition", fi.AssetType)
		}
		if fi.AssetID != "10:55" {
			t.Errorf("AssetID = %q, want 10:55", fi.AssetID)
		}
		if fi.IDType != "appId" {
			t.Errorf("IDType = %q, want appId", fi.IDType)
		}
		if fi.Location != "monitored entities list" {
			t.Errorf("Location = %q, want monitored entities list", fi.Location)
		}
	}
	if findings[0].IDValue != "111111" {
		t.Errorf("IDValue[0] = %q, want 111111", findings[0].IDValue)
	}
	if findings[1].IDValue != "222222" {
		t.Errorf("IDValue[1] = %q, want 222222", findings[1].IDValue)
	}
}

func TestLegacyConditionsAuditFetcher_DisabledCondition(t *testing.T) {
	ng := newMock(legacyPoliciesResp("", map[string]string{"id": "10", "name": "P1"}))
	rest := newMockREST(map[int][]LegacyCondition{
		10: {{ID: 55, Name: "Old Alert", Type: "apm_app_metric", Enabled: false, Entities: []string{"111"}}},
	})
	f := &legacyConditionsAuditFetcher{rest: rest}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 1 disabled finding + 1 entity ID finding
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (disabled + entity)", len(findings))
	}
	var disabled, entity []Finding
	for _, fi := range findings {
		if fi.IDType == "" {
			disabled = append(disabled, fi)
		} else {
			entity = append(entity, fi)
		}
	}
	if len(disabled) != 1 {
		t.Fatalf("got %d disabled findings, want 1", len(disabled))
	}
	if disabled[0].Location != "condition configuration" {
		t.Errorf("Location = %q, want condition configuration", disabled[0].Location)
	}
	if len(entity) != 1 {
		t.Fatalf("got %d entity findings, want 1", len(entity))
	}
}

func TestLegacyConditionsAuditFetcher_IDTypeMapping(t *testing.T) {
	cases := []struct {
		condType string
		wantID   string
	}{
		{"apm_app_metric", "appId"},
		{"apm_jvm_metric", "appId"},
		{"apm_kt_metric", "appId"},
		{"browser_metric", "browserId"},
		{"mobile_metric", "mobileId"},
		{"something_else", "entityId"},
	}
	for _, tc := range cases {
		got := legacyConditionIDType(tc.condType)
		if got != tc.wantID {
			t.Errorf("legacyConditionIDType(%q) = %q, want %q", tc.condType, got, tc.wantID)
		}
	}
}

func TestLegacyConditionsAuditFetcher_MultiplePolicies(t *testing.T) {
	ng := newMock(legacyPoliciesResp("",
		map[string]string{"id": "10", "name": "P1"},
		map[string]string{"id": "20", "name": "P2"},
	))
	rest := newMockREST(map[int][]LegacyCondition{
		10: {{ID: 1, Name: "C1", Type: "apm_app_metric", Enabled: true, Entities: []string{"100"}}},
		20: {{ID: 2, Name: "C2", Type: "browser_metric", Enabled: true, Entities: []string{"200"}}},
	})
	f := &legacyConditionsAuditFetcher{rest: rest}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2", len(findings))
	}
	if findings[0].IDType != "appId" {
		t.Errorf("findings[0].IDType = %q, want appId", findings[0].IDType)
	}
	if findings[1].IDType != "browserId" {
		t.Errorf("findings[1].IDType = %q, want browserId", findings[1].IDType)
	}
}
