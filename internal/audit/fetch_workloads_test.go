package audit

import (
	"context"
	"testing"
)

func TestWorkloadsAuditFetcher_StaticEntities(t *testing.T) {
	resp := `{"actor":{"account":{"workload":{"collections":[{
		"id":42,
		"name":"Checkout Service",
		"guid":"WL-GUID-1",
		"entities":[{"guid":"ENT-A"},{"guid":"ENT-B"}],
		"entitySearchQueries":[]
	}]}}}}`

	findings, err := (&workloadsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2", len(findings))
	}
	for _, f := range findings {
		if f.AssetType != "workload" {
			t.Errorf("AssetType = %q, want workload", f.AssetType)
		}
		if f.AssetID != "WL-GUID-1" {
			t.Errorf("AssetID = %q, want WL-GUID-1", f.AssetID)
		}
		if f.AssetName != "Checkout Service" {
			t.Errorf("AssetName = %q, want Checkout Service", f.AssetName)
		}
		if f.IDType != "entityGuid" {
			t.Errorf("IDType = %q, want entityGuid", f.IDType)
		}
		if f.Location != "static entity list" {
			t.Errorf("Location = %q, want static entity list", f.Location)
		}
	}
	vals := map[string]bool{findings[0].IDValue: true, findings[1].IDValue: true}
	if !vals["ENT-A"] || !vals["ENT-B"] {
		t.Errorf("IDValues = %v, want ENT-A and ENT-B", vals)
	}
}

func TestWorkloadsAuditFetcher_DynamicFilter(t *testing.T) {
	resp := `{"actor":{"account":{"workload":{"collections":[{
		"id":7,
		"name":"Infra Workload",
		"guid":"WL-GUID-2",
		"entities":[],
		"entitySearchQueries":[{"query":"entityId IN (111, 222)"}]
	}]}}}}`

	findings, err := (&workloadsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (one per IN-list value)", len(findings))
	}
	for _, f := range findings {
		if f.AssetType != "workload" {
			t.Errorf("AssetType = %q, want workload", f.AssetType)
		}
		if f.IDType != "entityId" {
			t.Errorf("IDType = %q, want entityId", f.IDType)
		}
		if f.Location != "dynamic filter [1]" {
			t.Errorf("Location = %q, want dynamic filter [1]", f.Location)
		}
	}
}

func TestWorkloadsAuditFetcher_SkipsEmptyEntityGUID(t *testing.T) {
	resp := `{"actor":{"account":{"workload":{"collections":[{
		"id":1,"name":"W","guid":"G",
		"entities":[{"guid":""},{"guid":"REAL-GUID"}],
		"entitySearchQueries":[]
	}]}}}}`

	findings, err := (&workloadsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Errorf("got %d findings, want 1 (empty GUID skipped)", len(findings))
	}
}

func TestWorkloadsAuditFetcher_Empty(t *testing.T) {
	resp := `{"actor":{"account":{"workload":{"collections":[]}}}}`
	findings, err := (&workloadsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestWorkloadsAuditFetcher_APIError(t *testing.T) {
	_, err := (&workloadsAuditFetcher{}).Fetch(context.Background(), newMock(`not json`), 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}
