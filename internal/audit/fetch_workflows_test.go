package audit

import (
	"context"
	"testing"
)

func TestWorkflowsAuditFetcher_EntityGUIDPredicate(t *testing.T) {
	// entity.guid predicate should produce an entityGuid finding.
	resp := `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{
		"id":"wf-1",
		"name":"Alert Routing",
		"issuesFilter":{"predicates":[
			{"attribute":"entity.guid","operator":"CONTAINS","values":["` + testGUID + `"]}
		]}
	}],"nextCursor":""}}}}}`

	findings, err := (&workflowsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetType != "workflow" {
		t.Errorf("AssetType = %q, want workflow", f.AssetType)
	}
	if f.AssetID != "wf-1" {
		t.Errorf("AssetID = %q, want wf-1", f.AssetID)
	}
	if f.IDType != "entityGuid" {
		t.Errorf("IDType = %q, want entityGuid", f.IDType)
	}
	if f.IDValue != testGUID {
		t.Errorf("IDValue = %q, want %q", f.IDValue, testGUID)
	}
}

func TestWorkflowsAuditFetcher_EmptyPredicateValues(t *testing.T) {
	resp := `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{
		"id":"wf-1","name":"NoFilter",
		"issuesFilter":{"predicates":[]}
	}],"nextCursor":""}}}}}`

	findings, err := (&workflowsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestWorkflowsAuditFetcher_NoHardcodedIDs(t *testing.T) {
	// Predicate values that do not match any pattern should yield no findings.
	resp := `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{
		"id":"wf-1","name":"NameFilter",
		"issuesFilter":{"predicates":[
			{"attribute":"labels.team","operator":"EQUALS","values":["payments"]}
		]}
	}],"nextCursor":""}}}}}`

	findings, err := (&workflowsAuditFetcher{}).Fetch(context.Background(), newMock(resp), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestWorkflowsAuditFetcher_Pagination(t *testing.T) {
	page1 := `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{
		"id":"wf-1","name":"W1",
		"issuesFilter":{"predicates":[{"attribute":"entity.guid","operator":"CONTAINS","values":["` + testGUID + `"]}]}
	}],"nextCursor":"cur2"}}}}}`
	page2 := `{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[{
		"id":"wf-2","name":"W2",
		"issuesFilter":{"predicates":[]}
	}],"nextCursor":""}}}}}`

	findings, err := (&workflowsAuditFetcher{}).Fetch(context.Background(), newMock(page1, page2), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Errorf("got %d findings, want 1", len(findings))
	}
}

func TestWorkflowsAuditFetcher_APIError(t *testing.T) {
	_, err := (&workflowsAuditFetcher{}).Fetch(context.Background(), newMock(`not json`), 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}
