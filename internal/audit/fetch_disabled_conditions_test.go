package audit

import (
	"context"
	"testing"
)

func TestDisabledConditionsFetcher_FlagsDisabled(t *testing.T) {
	mock := newMock(`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[
				{"id":"1","name":"Active Alert","enabled":true,"nrql":{"query":"SELECT count(*) FROM Transaction"}},
				{"id":"2","name":"Dormant Alert","enabled":false,"nrql":{"query":"SELECT rate(count(*), 1 minute) FROM Errors"}},
				{"id":"3","name":"Another Active","enabled":true,"nrql":{"query":"SELECT average(duration) FROM Transaction"}}
			],
			"nextCursor":""
		}}}}}`)

	fetcher := &disabledConditionsAuditFetcher{}
	findings, err := fetcher.Fetch(context.Background(), mock, 42)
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
	if f.AssetName != "Dormant Alert" {
		t.Errorf("AssetName = %q, want Dormant Alert", f.AssetName)
	}
	if f.AssetID != "42:2" {
		t.Errorf("AssetID = %q, want 42:2", f.AssetID)
	}
	if f.Location != "condition configuration" {
		t.Errorf("Location = %q, want condition configuration", f.Location)
	}
	if f.IDType != "" {
		t.Errorf("IDType should be empty for config finding, got %q", f.IDType)
	}
	if f.Suggestion == "" {
		t.Error("Suggestion should not be empty")
	}
	wantQuery := "SELECT rate(count(*), 1 minute) FROM Errors"
	if f.NRQLQuery != wantQuery {
		t.Errorf("NRQLQuery = %q, want %q", f.NRQLQuery, wantQuery)
	}
}

func TestDisabledConditionsFetcher_AllEnabled(t *testing.T) {
	mock := newMock(`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[
				{"id":"1","name":"Alert A","enabled":true},
				{"id":"2","name":"Alert B","enabled":true}
			],
			"nextCursor":""
		}}}}}`)

	findings, err := (&disabledConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestDisabledConditionsFetcher_AllDisabled(t *testing.T) {
	mock := newMock(`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[
				{"id":"1","name":"Off A","enabled":false},
				{"id":"2","name":"Off B","enabled":false}
			],
			"nextCursor":""
		}}}}}`)

	findings, err := (&disabledConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Errorf("got %d findings, want 2", len(findings))
	}
}

func TestDisabledConditionsFetcher_Pagination(t *testing.T) {
	mock := newMock(
		`{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[{"id":"1","name":"C1","enabled":false}],
			"nextCursor":"next"
		}}}}}`,
		`{"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[{"id":"2","name":"C2","enabled":false}],
			"nextCursor":""
		}}}}}`,
	)

	findings, err := (&disabledConditionsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Errorf("got %d findings, want 2", len(findings))
	}
}
