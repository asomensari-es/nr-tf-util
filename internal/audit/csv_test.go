package audit

import (
	"bytes"
	"encoding/csv"
	"io"
	"testing"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

func readCSV(t *testing.T, r io.Reader) [][]string {
	t.Helper()
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		t.Fatalf("csv parse error: %v", err)
	}
	return rows
}

func TestWriteCSV_Headers(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCSV(&buf, nil); err != nil {
		t.Fatalf("WriteCSV error: %v", err)
	}
	rows := readCSV(t, &buf)
	if len(rows) != 1 {
		t.Fatalf("expected header row only, got %d rows", len(rows))
	}
	want := []string{
		"account_id", "account_name",
		"asset_type", "asset_id", "asset_name",
		"nrql_query",
		"location", "id_type", "id_value",
		"resolved", "entity_name", "entity_type",
		"suggestion",
	}
	if len(rows[0]) != len(want) {
		t.Fatalf("header column count = %d, want %d", len(rows[0]), len(want))
	}
	for i, col := range want {
		if rows[0][i] != col {
			t.Errorf("header[%d] = %q, want %q", i, rows[0][i], col)
		}
	}
}

func TestWriteCSV_IDFinding(t *testing.T) {
	results := []*AuditResult{
		{
			Account: resources.Account{ID: 1234, Name: "Prod"},
			Findings: []Finding{
				{
					AssetType:  "nrql_condition",
					AssetID:    "1234:99",
					AssetName:  "High Error Rate",
					Location:   "condition query",
					IDType:     "appId",
					IDValue:    "555",
					Resolved:   true,
					EntityName: "Checkout Service",
					EntityType: "APPLICATION",
					Suggestion: "Replace with: appName = 'Checkout Service'",
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, results); err != nil {
		t.Fatalf("WriteCSV error: %v", err)
	}
	rows := readCSV(t, &buf)
	if len(rows) != 2 { // header + 1 finding
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	row := rows[1]
	checks := []struct{ col, want int }{
		{0, 0}, // account_id checked separately
	}
	_ = checks

	assertEqual(t, row, 0, "1234")
	assertEqual(t, row, 1, "Prod")
	assertEqual(t, row, 2, "nrql_condition")
	assertEqual(t, row, 3, "1234:99")
	assertEqual(t, row, 4, "High Error Rate")
	assertEqual(t, row, 5, "")              // nrql_query (not set on this finding)
	assertEqual(t, row, 6, "condition query")
	assertEqual(t, row, 7, "appId")
	assertEqual(t, row, 8, "555")
	assertEqual(t, row, 9, "true")
	assertEqual(t, row, 10, "Checkout Service")
	assertEqual(t, row, 11, "APPLICATION")
	assertEqual(t, row, 12, "Replace with: appName = 'Checkout Service'")
}

func TestWriteCSV_ConfigFinding(t *testing.T) {
	results := []*AuditResult{
		{
			Account: resources.Account{ID: 9, Name: "Staging"},
			Findings: []Finding{
				{
					AssetType:  "nrql_condition",
					AssetID:    "9:7",
					AssetName:  "CPU Alert",
					Location:   "condition configuration",
					Suggestion: "Condition is disabled — enable it or remove it to reduce policy noise",
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, results); err != nil {
		t.Fatalf("WriteCSV error: %v", err)
	}
	rows := readCSV(t, &buf)
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	row := rows[1]
	assertEqual(t, row, 5, "")      // nrql_query (not set)
	assertEqual(t, row, 7, "")      // id_type empty
	assertEqual(t, row, 8, "")      // id_value empty
	assertEqual(t, row, 9, "false") // resolved false
	assertEqual(t, row, 10, "")     // entity_name empty
	assertEqual(t, row, 11, "")     // entity_type empty
	assertEqual(t, row, 12, "Condition is disabled — enable it or remove it to reduce policy noise")
}

func TestWriteCSV_MultipleAccounts(t *testing.T) {
	results := []*AuditResult{
		{
			Account:  resources.Account{ID: 1, Name: "A"},
			Findings: []Finding{{AssetType: "dashboard", AssetID: "g1", AssetName: "D1", Location: "l1", IDType: "appId", IDValue: "1"}},
		},
		{
			Account:  resources.Account{ID: 2, Name: "B"},
			Findings: []Finding{},
		},
		{
			Account: resources.Account{ID: 3, Name: "C"},
			Findings: []Finding{
				{AssetType: "workflow", AssetID: "w1", AssetName: "W1", Location: "l1", IDType: "appId", IDValue: "2"},
				{AssetType: "workflow", AssetID: "w1", AssetName: "W1", Location: "l2", IDType: "hostId", IDValue: "3"},
			},
		},
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, results); err != nil {
		t.Fatalf("WriteCSV error: %v", err)
	}
	rows := readCSV(t, &buf)
	// header + 1 (account 1) + 0 (account 2) + 2 (account 3)
	if len(rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(rows))
	}
	assertEqual(t, rows[1], 0, "1")
	assertEqual(t, rows[2], 0, "3")
	assertEqual(t, rows[3], 0, "3")
}

func assertEqual(t *testing.T, row []string, col int, want string) {
	t.Helper()
	if col >= len(row) {
		t.Errorf("column %d out of range (row has %d columns)", col, len(row))
		return
	}
	if row[col] != want {
		t.Errorf("col[%d] = %q, want %q", col, row[col], want)
	}
}
