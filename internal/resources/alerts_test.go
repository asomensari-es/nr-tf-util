package resources_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// mockNerdGraph satisfies the NerdGrapher interface and returns pre-canned
// JSON responses in FIFO order. Each call to QueryWithResponseAndContext
// pops and unmarshals the next response from the queue.
type mockNerdGraph struct {
	responses []string // raw JSON strings, one per expected call
	call      int
}

func (m *mockNerdGraph) QueryWithResponseAndContext(
	_ context.Context,
	_ string,
	_ map[string]interface{},
	response interface{},
) error {
	if m.call >= len(m.responses) {
		return fmt.Errorf("unexpected call %d (only %d response(s) queued)", m.call+1, len(m.responses))
	}
	data := m.responses[m.call]
	m.call++
	return json.Unmarshal([]byte(data), response)
}

// ── Alert policies ────────────────────────────────────────────────────────────

func TestAlertPoliciesFetcher_SinglePage(t *testing.T) {
	mock := &mockNerdGraph{responses: []string{`{
		"actor": { "account": { "alerts": { "policiesSearch": {
			"policies": [
				{"id": "111", "name": "SAP Alerts"},
				{"id": "222", "name": "Yolo Group"}
			],
			"nextCursor": ""
		}}}}}`},
	}

	fetcher := resources.AllFetchers()[0] // alertPoliciesFetcher
	got, err := fetcher.Fetch(context.Background(), mock, 12345)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d resources, want 2", len(got))
	}
	if got[0].TFType != "newrelic_alert_policy" {
		t.Errorf("TFType = %q, want newrelic_alert_policy", got[0].TFType)
	}
	if got[0].ImportID != "111" {
		t.Errorf("ImportID = %q, want \"111\"", got[0].ImportID)
	}
	if got[0].TFName != "sap_alerts" {
		t.Errorf("TFName = %q, want \"sap_alerts\"", got[0].TFName)
	}
}

func TestAlertPoliciesFetcher_Pagination(t *testing.T) {
	// First page returns a cursor; second page completes the list.
	mock := &mockNerdGraph{responses: []string{
		`{"actor":{"account":{"alerts":{"policiesSearch":{
			"policies":[{"id":"1","name":"Policy A"}],
			"nextCursor":"cur1"
		}}}}}`,
		`{"actor":{"account":{"alerts":{"policiesSearch":{
			"policies":[{"id":"2","name":"Policy B"}],
			"nextCursor":""
		}}}}}`,
	}}

	fetcher := resources.AllFetchers()[0]
	got, err := fetcher.Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d resources, want 2", len(got))
	}
	if mock.call != 2 {
		t.Errorf("expected 2 API calls, made %d", mock.call)
	}
}

func TestAlertPoliciesFetcher_APIError(t *testing.T) {
	mock := &mockNerdGraph{responses: []string{`invalid json`}}

	fetcher := resources.AllFetchers()[0]
	_, err := fetcher.Fetch(context.Background(), mock, 99)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestAlertPoliciesFetcher_EmptyResult(t *testing.T) {
	mock := &mockNerdGraph{responses: []string{`{
		"actor":{"account":{"alerts":{"policiesSearch":{
			"policies":[], "nextCursor":""
		}}}}}`},
	}

	fetcher := resources.AllFetchers()[0]
	got, err := fetcher.Fetch(context.Background(), mock, 99)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d resources, want 0", len(got))
	}
}

// ── NRQL conditions ───────────────────────────────────────────────────────────

func TestNRQLConditionsFetcher_ImportIDFormat(t *testing.T) {
	mock := &mockNerdGraph{responses: []string{`{
		"actor":{"account":{"alerts":{"nrqlConditionsSearch":{
			"nrqlConditions":[{"id":"456","name":"CPU High"}],
			"nextCursor":""
		}}}}}`},
	}

	fetcher := resources.AllFetchers()[1] // nrqlConditionsFetcher
	got, err := fetcher.Fetch(context.Background(), mock, 9999)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d resources, want 1", len(got))
	}
	want := "9999:456"
	if got[0].ImportID != want {
		t.Errorf("ImportID = %q, want %q", got[0].ImportID, want)
	}
}

// ── Muting rules ──────────────────────────────────────────────────────────────

func TestMutingRulesFetcher(t *testing.T) {
	mock := &mockNerdGraph{responses: []string{`{
		"actor":{"account":{"alerts":{"mutingRules":[
			{"id":"77","name":"Maintenance Window"}
		]}}}}`},
	}

	fetcher := resources.AllFetchers()[2] // mutingRulesFetcher
	got, err := fetcher.Fetch(context.Background(), mock, 1111)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d resources, want 1", len(got))
	}
	if got[0].TFType != "newrelic_alert_muting_rule" {
		t.Errorf("TFType = %q, want newrelic_alert_muting_rule", got[0].TFType)
	}
	wantID := "1111:77"
	if got[0].ImportID != wantID {
		t.Errorf("ImportID = %q, want %q", got[0].ImportID, wantID)
	}
}

// ── Context cancellation ──────────────────────────────────────────────────────

func TestFetcher_ContextCancellation(t *testing.T) {
	// Return a cursor on the first call to trigger a second page fetch,
	// but cancel the context before the second call.
	mock := &mockNerdGraph{responses: []string{
		`{"actor":{"account":{"alerts":{"policiesSearch":{
			"policies":[{"id":"1","name":"P"}],
			"nextCursor":"has-more"
		}}}}}`,
	}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	fetcher := resources.AllFetchers()[0]
	_, err := fetcher.Fetch(ctx, mock, 1)
	if err == nil {
		t.Error("expected context cancellation error, got nil")
	}
}
