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
	// 1 migration notice + 2 entity ID findings
	if len(findings) != 3 {
		t.Fatalf("got %d findings, want 3 (1 migration notice + 2 entity IDs)", len(findings))
	}
	// First finding is the migration notice.
	notice := findings[0]
	if notice.Location != "condition type" {
		t.Errorf("notice Location = %q, want condition type", notice.Location)
	}
	if notice.IDType != "" {
		t.Errorf("notice IDType should be empty, got %q", notice.IDType)
	}
	// Remaining findings are entity ID findings.
	for _, fi := range findings[1:] {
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
	if findings[1].IDValue != "111111" {
		t.Errorf("IDValue[1] = %q, want 111111", findings[1].IDValue)
	}
	if findings[2].IDValue != "222222" {
		t.Errorf("IDValue[2] = %q, want 222222", findings[2].IDValue)
	}
}

func TestLegacyConditionsAuditFetcher_EnabledNoEntities(t *testing.T) {
	ng := newMock(legacyPoliciesResp("", map[string]string{"id": "10", "name": "P1"}))
	rest := newMockREST(map[int][]LegacyCondition{
		10: {{ID: 55, Name: "Apdex", Type: "apm_app_metric", Enabled: true, Entities: []string{}}},
	})
	f := &legacyConditionsAuditFetcher{rest: rest}

	findings, err := f.Fetch(context.Background(), ng, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1 (migration notice)", len(findings))
	}
	if findings[0].Location != "condition type" {
		t.Errorf("Location = %q, want condition type", findings[0].Location)
	}
	if findings[0].IDType != "" {
		t.Errorf("IDType should be empty for migration notice, got %q", findings[0].IDType)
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
	// 1 migration notice (with disabled suggestion) + 1 entity ID finding
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (migration notice + entity)", len(findings))
	}
	var notices, entity []Finding
	for _, fi := range findings {
		if fi.IDType == "" {
			notices = append(notices, fi)
		} else {
			entity = append(entity, fi)
		}
	}
	if len(notices) != 1 {
		t.Fatalf("got %d notice findings, want 1", len(notices))
	}
	if notices[0].Location != "condition type" {
		t.Errorf("Location = %q, want condition type", notices[0].Location)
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
	// 2 migration notices + 2 entity ID findings (one per condition)
	if len(findings) != 4 {
		t.Fatalf("got %d findings, want 4 (2 migration notices + 2 entity IDs)", len(findings))
	}
	// Notices come before their entity findings; check entity IDTypes.
	if findings[1].IDType != "appId" {
		t.Errorf("findings[1].IDType = %q, want appId", findings[1].IDType)
	}
	if findings[3].IDType != "browserId" {
		t.Errorf("findings[3].IDType = %q, want browserId", findings[3].IDType)
	}
}
