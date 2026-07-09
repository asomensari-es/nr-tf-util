package audit

import (
	"context"
	"encoding/json"
	"testing"
)

func TestExtractWidgetNRQL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "single query",
			raw:  `{"nrqlQueries":[{"query":"SELECT count(*) FROM Transaction"}]}`,
			want: "SELECT count(*) FROM Transaction",
		},
		{
			name: "multiple queries joined",
			raw:  `{"nrqlQueries":[{"query":"SELECT 1"},{"query":"SELECT 2"}]}`,
			want: "SELECT 1 | SELECT 2",
		},
		{
			name: "empty nrqlQueries list",
			raw:  `{"nrqlQueries":[]}`,
			want: "",
		},
		{
			name: "blank query strings skipped",
			raw:  `{"nrqlQueries":[{"query":""},{"query":"SELECT 1"}]}`,
			want: "SELECT 1",
		},
		{
			name: "no nrqlQueries key",
			raw:  `{"title":"widget"}`,
			want: "",
		},
		{
			name: "invalid json",
			raw:  `not json`,
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractWidgetNRQL(json.RawMessage(tc.raw))
			if got != tc.want {
				t.Errorf("extractWidgetNRQL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestDashboardsAuditFetcher_FindsHardcodedID(t *testing.T) {
	mock := newMock(
		`{"actor":{"entitySearch":{"results":{"entities":[{"guid":"DASH-1","name":"Ops Dashboard"}],"nextCursor":""}}}}`,
		`{"actor":{"entity":{"pages":[{"name":"Overview","widgets":[{"title":"Error Rate","rawConfiguration":{"nrqlQueries":[{"query":"SELECT count(*) FROM Transaction WHERE appId = 99999"}]}}]}]}}}`,
	)
	findings, err := (&dashboardsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetType != "dashboard" {
		t.Errorf("AssetType = %q, want dashboard", f.AssetType)
	}
	if f.AssetID != "DASH-1" {
		t.Errorf("AssetID = %q, want DASH-1", f.AssetID)
	}
	if f.AssetName != "Ops Dashboard" {
		t.Errorf("AssetName = %q, want Ops Dashboard", f.AssetName)
	}
	if f.IDType != "appId" {
		t.Errorf("IDType = %q, want appId", f.IDType)
	}
	if f.IDValue != "99999" {
		t.Errorf("IDValue = %q, want 99999", f.IDValue)
	}
	wantNRQL := "SELECT count(*) FROM Transaction WHERE appId = 99999"
	if f.NRQLQuery != wantNRQL {
		t.Errorf("NRQLQuery = %q, want %q", f.NRQLQuery, wantNRQL)
	}
}

func TestDashboardsAuditFetcher_NoDashboards(t *testing.T) {
	mock := newMock(`{"actor":{"entitySearch":{"results":{"entities":[],"nextCursor":""}}}}`)
	findings, err := (&dashboardsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestDashboardsAuditFetcher_ListAPIError(t *testing.T) {
	mock := newMock(`not valid json`)
	_, err := (&dashboardsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestDashboardsAuditFetcher_PaginatedList(t *testing.T) {
	mock := newMock(
		`{"actor":{"entitySearch":{"results":{"entities":[{"guid":"D1","name":"D1"}],"nextCursor":"cur2"}}}}`,
		`{"actor":{"entitySearch":{"results":{"entities":[{"guid":"D2","name":"D2"}],"nextCursor":""}}}}`,
		`{"actor":{"entity":{"pages":[]}}}`,
		`{"actor":{"entity":{"pages":[]}}}`,
	)
	findings, err := (&dashboardsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
	if mock.calls() != 4 {
		t.Errorf("expected 4 API calls, got %d", mock.calls())
	}
}

func TestDashboardsAuditFetcher_SkipsDashboardContentError(t *testing.T) {
	mock := newMock(
		`{"actor":{"entitySearch":{"results":{"entities":[{"guid":"DASH-1","name":"D1"},{"guid":"DASH-2","name":"D2"}],"nextCursor":""}}}}`,
		`not valid json`,
		`{"actor":{"entity":{"pages":[{"name":"P","widgets":[{"title":"W","rawConfiguration":{"nrqlQueries":[{"query":"SELECT * FROM T WHERE appId = 11111"}]}}]}]}}}`,
	)
	findings, err := (&dashboardsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// DASH-1 fetch errored (skipped); DASH-2 yielded one finding
	if len(findings) != 1 {
		t.Errorf("got %d findings, want 1 (skipped dashboard error)", len(findings))
	}
	if findings[0].AssetID != "DASH-2" {
		t.Errorf("AssetID = %q, want DASH-2", findings[0].AssetID)
	}
}
