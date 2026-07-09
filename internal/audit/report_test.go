package audit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

func TestPrint_NoFindings(t *testing.T) {
	results := []*AuditResult{
		{Account: resources.Account{ID: 1, Name: "Prod"}, Findings: nil},
	}
	var buf bytes.Buffer
	Print(&buf, results)
	out := buf.String()
	if !strings.Contains(out, "no issues found") {
		t.Errorf("expected 'no issues found' message, got:\n%s", out)
	}
	if strings.Contains(out, "Hardcoded ID refs") {
		t.Errorf("unexpected 'Hardcoded ID refs' line in output with no findings")
	}
}

func TestPrint_IDFinding(t *testing.T) {
	results := []*AuditResult{
		{
			Account: resources.Account{ID: 1, Name: "Prod"},
			Findings: []Finding{
				{
					AssetType:  "nrql_condition",
					AssetID:    "1:99",
					AssetName:  "Error Rate",
					Location:   "condition query",
					IDType:     "appId",
					IDValue:    "555",
					Resolved:   true,
					EntityName: "Checkout",
					EntityType: "APPLICATION",
					Suggestion: "Replace with: appName = 'Checkout'",
				},
			},
		},
	}
	var buf bytes.Buffer
	Print(&buf, results)
	out := buf.String()

	for _, want := range []string{
		"NRQL_CONDITION",
		"Error Rate",
		"appId",
		"555",
		"Checkout",
		"APPLICATION",
		"Replace with: appName = 'Checkout'",
		"Hardcoded ID refs",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, not found\n%s", want, out)
		}
	}
}

func TestPrint_ConfigFinding(t *testing.T) {
	results := []*AuditResult{
		{
			Account: resources.Account{ID: 1, Name: "Prod"},
			Findings: []Finding{
				{
					AssetType:  "nrql_condition",
					AssetID:    "1:7",
					AssetName:  "CPU Alert",
					Location:   "condition configuration",
					Suggestion: "Condition is disabled — enable it or remove it to reduce policy noise",
				},
			},
		},
	}
	var buf bytes.Buffer
	Print(&buf, results)
	out := buf.String()

	if !strings.Contains(out, "Condition is disabled") {
		t.Errorf("expected suggestion text in output\n%s", out)
	}
	// Config findings must NOT print "→" (the ID-resolution line)
	if strings.Contains(out, " → ") {
		t.Errorf("config finding should not render ID→entity line\n%s", out)
	}
	if !strings.Contains(out, "Config issues") {
		t.Errorf("expected 'Config issues' in summary\n%s", out)
	}
}

func TestPrint_MixedFindings_Summary(t *testing.T) {
	results := []*AuditResult{
		{
			Account: resources.Account{ID: 1, Name: "Prod"},
			Findings: []Finding{
				{
					AssetType: "nrql_condition", AssetID: "1:1", AssetName: "C1",
					Location: "condition query", IDType: "appId", IDValue: "1", Resolved: true,
					Suggestion: "Replace with: appName = 'X'",
				},
				{
					AssetType:  "nrql_condition", AssetID: "1:2", AssetName: "C2",
					Location:   "condition configuration",
					Suggestion: "Condition is disabled — enable it or remove it to reduce policy noise",
				},
			},
		},
	}
	var buf bytes.Buffer
	Print(&buf, results)
	out := buf.String()

	if !strings.Contains(out, "Hardcoded ID refs") {
		t.Errorf("expected 'Hardcoded ID refs' in summary\n%s", out)
	}
	if !strings.Contains(out, "Config issues") {
		t.Errorf("expected 'Config issues' in summary\n%s", out)
	}
}

func TestSuggest_IDTypes(t *testing.T) {
	tests := []struct {
		f        Finding
		wantSub  string
	}{
		{
			f:       Finding{IDType: "appId", Resolved: true, EntityName: "MyApp"},
			wantSub: "appName = 'MyApp'",
		},
		{
			f:       Finding{IDType: "appId", Resolved: false},
			wantSub: "Could not resolve appId",
		},
		{
			f:       Finding{IDType: "hostId", Resolved: true, EntityName: "host-1"},
			wantSub: "hostname = 'host-1'",
		},
		{
			f:       Finding{IDType: "hostId", Resolved: false},
			wantSub: "Could not resolve hostId",
		},
		{
			f:       Finding{IDType: "entityGuid", Resolved: true, EntityName: "Dashboard X"},
			wantSub: "Dashboard X",
		},
		{
			f:       Finding{IDType: "entityGuid", Resolved: false},
			wantSub: "account-specific and could not be resolved",
		},
		{
			f:       Finding{IDType: "entityId", Resolved: true, EntityName: "E"},
			wantSub: "reference 'E' by name",
		},
		{
			f:       Finding{IDType: "monitorId", Resolved: true, EntityName: "Synthetics Check"},
			wantSub: "Synthetics Check",
		},
		// Config finding: pre-set Suggestion is preserved
		{
			f:       Finding{IDType: "", Suggestion: "Condition is disabled"},
			wantSub: "Condition is disabled",
		},
	}

	for _, tc := range tests {
		got := suggest(tc.f)
		if !strings.Contains(got, tc.wantSub) {
			t.Errorf("suggest(%+v) = %q, want substring %q", tc.f, got, tc.wantSub)
		}
	}
}
