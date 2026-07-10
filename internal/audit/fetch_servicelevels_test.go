package audit

import (
	"context"
	"testing"
)

// sliResp builds a mock entitySearch response for service level entities.
// Each entry map may have "guid", "name", and "entityGuid" keys.
func sliResp(nextCursor string, entries ...map[string]interface{}) string {
	entities := "["
	for i, e := range entries {
		if i > 0 {
			entities += ","
		}
		guid, _ := e["guid"].(string)
		name, _ := e["name"].(string)
		entityGUID, _ := e["entityGuid"].(string)
		tagsJSON := `[]`
		if entityGUID != "" {
			tagsJSON = `[{"key":"entityGuid","values":["` + entityGUID + `"]}]`
		}
		entities += `{"guid":"` + guid + `","name":"` + name + `","tags":` + tagsJSON + `}`
	}
	entities += "]"
	return `{"actor":{"entitySearch":{"results":{"entities":` + entities + `,"nextCursor":"` + nextCursor + `"}}}}`
}

func TestServiceLevelsAuditFetcher_EntityGUID(t *testing.T) {
	resp := sliResp("",
		map[string]interface{}{"guid": "SLI-1", "name": "Checkout SLO", "entityGuid": "MONITORED-ENTITY-GUID-42"},
	)

	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetType != "service_level" {
		t.Errorf("AssetType = %q, want service_level", f.AssetType)
	}
	if f.AssetID != "SLI-1" {
		t.Errorf("AssetID = %q, want SLI-1", f.AssetID)
	}
	if f.AssetName != "Checkout SLO" {
		t.Errorf("AssetName = %q, want Checkout SLO", f.AssetName)
	}
	if f.IDType != "entityGuid" {
		t.Errorf("IDType = %q, want entityGuid", f.IDType)
	}
	if f.IDValue != "MONITORED-ENTITY-GUID-42" {
		t.Errorf("IDValue = %q, want MONITORED-ENTITY-GUID-42", f.IDValue)
	}
	if f.Location != "monitored entity (entityGuid tag)" {
		t.Errorf("Location = %q, unexpected", f.Location)
	}
}

func TestServiceLevelsAuditFetcher_NoEntityGUIDTag(t *testing.T) {
	// SLI without an entityGuid tag should produce zero findings (nothing to report).
	resp := sliResp("",
		map[string]interface{}{"guid": "SLI-2", "name": "Payments SLO"},
	)

	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestServiceLevelsAuditFetcher_NoSLIs(t *testing.T) {
	resp := sliResp("")
	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestServiceLevelsAuditFetcher_APIError(t *testing.T) {
	_, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(`not json`), 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestServiceLevelsAuditFetcher_Pagination(t *testing.T) {
	page1 := sliResp("cur2",
		map[string]interface{}{"guid": "SLI-A", "name": "A", "entityGuid": "GUID-A"},
	)
	page2 := sliResp("",
		map[string]interface{}{"guid": "SLI-B", "name": "B", "entityGuid": "GUID-B"},
	)

	mock := newMock(page1, page2)
	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Errorf("got %d findings, want 2", len(findings))
	}
	if mock.calls() != 2 {
		t.Errorf("expected 2 API calls (2 pages), got %d", mock.calls())
	}
}
