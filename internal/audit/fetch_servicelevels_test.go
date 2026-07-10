package audit

import (
	"context"
	"testing"
)

// sliResp builds a mock actor.account.serviceLevels.serviceLevelIndicators response.
func sliResp(nextCursor string, entries ...map[string]interface{}) string {
	entities := "["
	for i, e := range entries {
		if i > 0 {
			entities += ","
		}
		guid, _ := e["guid"].(string)
		name, _ := e["name"].(string)
		entityGUID, _ := e["entityGuid"].(string)
		eventsJSON, _ := e["events"].(string)
		if eventsJSON == "" {
			eventsJSON = "{}"
		}
		entities += `{"guid":"` + guid + `","name":"` + name + `","entityGuid":"` + entityGUID + `","events":` + eventsJSON + `}`
	}
	entities += "]"
	return `{"actor":{"account":{"serviceLevels":{"serviceLevelIndicators":{"nextCursor":"` + nextCursor + `","entities":` + entities + `}}}}}`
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
}

func TestServiceLevelsAuditFetcher_HardcodedIDInWhereClause(t *testing.T) {
	events := `{"validEvents":{"from":"Transaction","where":"appId = 77777"},"goodEvents":{"from":"Transaction","where":"appId = 77777 AND error IS FALSE"}}`
	resp := sliResp("",
		map[string]interface{}{"guid": "SLI-2", "name": "Payments SLO", "entityGuid": "", "events": events},
	)

	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// appId = 77777 in validEvents AND goodEvents — 2 separate findings (different locations)
	if len(findings) == 0 {
		t.Fatal("expected findings from WHERE clause scan, got 0")
	}
	for _, f := range findings {
		if f.AssetType != "service_level" {
			t.Errorf("AssetType = %q, want service_level", f.AssetType)
		}
		if f.IDType != "appId" {
			t.Errorf("IDType = %q, want appId", f.IDType)
		}
		if f.IDValue != "77777" {
			t.Errorf("IDValue = %q, want 77777", f.IDValue)
		}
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
		map[string]interface{}{"guid": "SLI-A", "name": "A", "entityGuid": ""},
	)
	page2 := sliResp("",
		map[string]interface{}{"guid": "SLI-B", "name": "B", "entityGuid": ""},
	)

	mock := newMock(page1, page2)
	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
	if mock.calls() != 2 {
		t.Errorf("expected 2 API calls (2 pages), got %d", mock.calls())
	}
}
