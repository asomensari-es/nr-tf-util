package audit

import (
	"context"
	"testing"
)

func TestServiceLevelsAuditFetcher_EntityGUID(t *testing.T) {
	// Phase 1: entitySearch returns one SLI GUID.
	searchResp := `{"actor":{"entitySearch":{"results":{"entities":[{"guid":"SLI-1","name":"Checkout SLO"}],"nextCursor":""}}}}`
	// Phase 2: entity detail with entityGuid populated.
	detailResp := `{"actor":{"entities":[{"guid":"SLI-1","name":"Checkout SLO","entityGuid":"MONITORED-ENTITY-GUID-42","events":{}}]}}`

	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(searchResp, detailResp), 1)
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
	searchResp := `{"actor":{"entitySearch":{"results":{"entities":[{"guid":"SLI-2","name":"Payments SLO"}],"nextCursor":""}}}}`
	detailResp := `{"actor":{"entities":[{
		"guid":"SLI-2","name":"Payments SLO","entityGuid":"",
		"events":{
			"validEvents":{"from":"Transaction","where":"appId = 77777"},
			"goodEvents":{"from":"Transaction","where":"appId = 77777 AND error IS FALSE"}
		}
	}]}}`

	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(searchResp, detailResp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// appId = 77777 in validEvents AND goodEvents — dedup per ScanText means 2 separate findings (different locations)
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
	searchResp := `{"actor":{"entitySearch":{"results":{"entities":[],"nextCursor":""}}}}`
	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(searchResp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestServiceLevelsAuditFetcher_SearchAPIError(t *testing.T) {
	_, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), newMock(`not json`), 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestServiceLevelsAuditFetcher_Pagination(t *testing.T) {
	page1 := `{"actor":{"entitySearch":{"results":{"entities":[{"guid":"SLI-A","name":"A"}],"nextCursor":"cur2"}}}}`
	page2 := `{"actor":{"entitySearch":{"results":{"entities":[{"guid":"SLI-B","name":"B"}],"nextCursor":""}}}}`
	// Phase 2: batch of 2 GUIDs — both without hardcoded refs
	detailResp := `{"actor":{"entities":[{"guid":"SLI-A","name":"A","entityGuid":"","events":{}},{"guid":"SLI-B","name":"B","entityGuid":"","events":{}}]}}`

	mock := newMock(page1, page2, detailResp)
	findings, err := (&serviceLevelsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
	if mock.calls() != 3 {
		t.Errorf("expected 3 API calls (2 search pages + 1 detail batch), got %d", mock.calls())
	}
}
