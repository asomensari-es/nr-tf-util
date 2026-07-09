package audit

import (
	"context"
	"testing"
)

func TestConditionsAuditFetcher_HardcodedID(t *testing.T) {
	mock := newMock(`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[
				{"id":"1","name":"High Error","nrql":{"query":"SELECT count(*) FROM Transaction WHERE appId = 55555"}}
			],
			"nextCursor":""
		}}}}}`)

	fetcher := &conditionsAuditFetcher{}
	findings, err := fetcher.Fetch(context.Background(), mock, 9)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetType != "nrql_condition" {
		t.Errorf("AssetType = %q, want nrql_condition", f.AssetType)
	}
	if f.AssetID != "9:1" {
		t.Errorf("AssetID = %q, want 9:1", f.AssetID)
	}
	if f.IDType != "appId" {
		t.Errorf("IDType = %q, want appId", f.IDType)
	}
	if f.IDValue != "55555" {
		t.Errorf("IDValue = %q, want 55555", f.IDValue)
	}
	wantQuery := "SELECT count(*) FROM Transaction WHERE appId = 55555"
	if f.NRQLQuery != wantQuery {
		t.Errorf("NRQLQuery = %q, want %q", f.NRQLQuery, wantQuery)
	}
}

func TestConditionsAuditFetcher_NoHardcodedIDs(t *testing.T) {
	mock := newMock(`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[
				{"id":"1","name":"Clean Condition","nrql":{"query":"SELECT count(*) FROM Transaction"}}
			],
			"nextCursor":""
		}}}}}`)

	fetcher := &conditionsAuditFetcher{}
	findings, err := fetcher.Fetch(context.Background(), mock, 9)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestConditionsAuditFetcher_Pagination(t *testing.T) {
	mock := newMock(
		`{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[{"id":"1","name":"C1","nrql":{"query":"WHERE appId = 1"}}],
			"nextCursor":"page2"
		}}}}}`,
		`{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[{"id":"2","name":"C2","nrql":{"query":"WHERE appId = 2"}}],
			"nextCursor":""
		}}}}}`,
	)

	findings, err := (&conditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Errorf("got %d findings, want 2", len(findings))
	}
	if mock.calls() != 2 {
		t.Errorf("expected 2 API calls, made %d", mock.calls())
	}
}

func TestConditionsAuditFetcher_Empty(t *testing.T) {
	mock := newMock(`{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
		"nrqlConditions":[],"nextCursor":""}}}}}`)

	findings, err := (&conditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestConditionsAuditFetcher_APIError(t *testing.T) {
	mock := newMock(`not valid json`)

	_, err := (&conditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}
