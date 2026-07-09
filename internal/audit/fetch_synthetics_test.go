package audit

import (
	"context"
	"testing"
)

// listResp builds a single-page entitySearch response for synthetic monitors.
func syntheticsListResp(monitors []map[string]interface{}, nextCursor string) string {
	entities := make([]map[string]interface{}, 0, len(monitors))
	for _, m := range monitors {
		entities = append(entities, m)
	}
	b := mustJSON(map[string]interface{}{
		"actor": map[string]interface{}{
			"entitySearch": map[string]interface{}{
				"results": map[string]interface{}{
					"entities":   entities,
					"nextCursor": nextCursor,
				},
			},
		},
	})
	return string(b)
}

func syntheticsMonitorEntry(guid, name, monitorType, status string) map[string]interface{} {
	return map[string]interface{}{
		"guid":        guid,
		"name":        name,
		"monitorType": monitorType,
		"monitorSummary": map[string]interface{}{
			"status": status,
		},
	}
}

func syntheticsScriptResp(scriptText string) string {
	var scriptField interface{}
	if scriptText != "" {
		scriptField = map[string]interface{}{"text": scriptText}
	}
	b := mustJSON(map[string]interface{}{
		"actor": map[string]interface{}{
			"account": map[string]interface{}{
				"synthetics": map[string]interface{}{
					"script": scriptField,
				},
			},
		},
	})
	return string(b)
}

func TestSyntheticsAuditFetcher_DisabledSimpleMonitor(t *testing.T) {
	// A disabled non-scripted monitor: 1 list call, 0 script calls, 1 config finding.
	listJSON := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-1", "Ping Check", "SIMPLE", "DISABLED"),
	}, "")
	mock := newMock(listJSON)

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.AssetType != "synthetics_monitor" {
		t.Errorf("AssetType = %q, want synthetics_monitor", f.AssetType)
	}
	if f.AssetID != "MON-1" {
		t.Errorf("AssetID = %q, want MON-1", f.AssetID)
	}
	if f.IDType != "" {
		t.Errorf("IDType = %q, want empty (config finding)", f.IDType)
	}
	if f.Location != "monitor configuration" {
		t.Errorf("Location = %q, want monitor configuration", f.Location)
	}
	if mock.calls() != 1 {
		t.Errorf("expected 1 API call (list only), got %d", mock.calls())
	}
}

func TestSyntheticsAuditFetcher_ScriptedMonitorHardcodedID(t *testing.T) {
	// An enabled scripted monitor whose script contains a hardcoded appId.
	listJSON := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-2", "API Health Check", "SCRIPT_API", "ENABLED"),
	}, "")
	scriptJSON := syntheticsScriptResp("const appId = 99999; // hardcoded ID\nif (response.appId === 99999) {}")
	mock := newMock(listJSON, scriptJSON)

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	f := findings[0]
	if f.IDType != "appId" {
		t.Errorf("IDType = %q, want appId", f.IDType)
	}
	if f.IDValue != "99999" {
		t.Errorf("IDValue = %q, want 99999", f.IDValue)
	}
	if f.Location != "monitor script" {
		t.Errorf("Location = %q, want monitor script", f.Location)
	}
	if mock.calls() != 2 {
		t.Errorf("expected 2 API calls (list + script), got %d", mock.calls())
	}
}

func TestSyntheticsAuditFetcher_DisabledScriptedBothFindings(t *testing.T) {
	// A disabled SCRIPT_BROWSER monitor with a hardcoded entityGuid → 2 findings.
	listJSON := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-3", "Browser Login", "SCRIPT_BROWSER", "DISABLED"),
	}, "")
	script := "var appId = 88888; // hardcoded ref"
	scriptJSON := syntheticsScriptResp(script)
	mock := newMock(listJSON, scriptJSON)

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2 (1 disabled + 1 hardcoded ID)", len(findings))
	}
	types := map[string]bool{}
	for _, f := range findings {
		if f.IDType == "" {
			types["config"] = true
		} else {
			types["id_ref"] = true
		}
	}
	if !types["config"] {
		t.Error("expected a disabled-monitor config finding")
	}
	if !types["id_ref"] {
		t.Error("expected a hardcoded-ID finding")
	}
}

func TestSyntheticsAuditFetcher_ScriptBrowserNoIDs(t *testing.T) {
	// An enabled SCRIPT_BROWSER whose script has no hardcoded IDs → 0 findings.
	listJSON := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-4", "Login Flow", "SCRIPT_BROWSER", "ENABLED"),
	}, "")
	scriptJSON := syntheticsScriptResp(`$browser.get("https://myapp.example.com/login")`)
	mock := newMock(listJSON, scriptJSON)

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestSyntheticsAuditFetcher_NoMonitors(t *testing.T) {
	listJSON := syntheticsListResp([]map[string]interface{}{}, "")
	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), newMock(listJSON), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d findings, want 0", len(findings))
	}
}

func TestSyntheticsAuditFetcher_ListAPIError(t *testing.T) {
	_, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), newMock(`not json`), 1)
	if err == nil {
		t.Error("expected error from malformed JSON, got nil")
	}
}

func TestSyntheticsAuditFetcher_Pagination(t *testing.T) {
	// Two list pages: page 1 has a disabled SIMPLE, page 2 has an enabled SCRIPT_API
	// with a hardcoded ID.
	page1 := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-A", "Ping", "SIMPLE", "DISABLED"),
	}, "cur2")
	page2 := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-B", "API Script", "SCRIPT_API", "ENABLED"),
	}, "")
	scriptJSON := syntheticsScriptResp("WHERE appId = 11111")
	mock := newMock(page1, page2, scriptJSON)

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 1 disabled config finding + 1 hardcoded-ID finding
	if len(findings) != 2 {
		t.Errorf("got %d findings, want 2", len(findings))
	}
	if mock.calls() != 3 {
		t.Errorf("expected 3 API calls (2 list pages + 1 script), got %d", mock.calls())
	}
}

func TestSyntheticsAuditFetcher_SkipsScriptFetchError(t *testing.T) {
	// If the per-monitor script fetch errors, that monitor is skipped but the
	// rest of the scan continues. The disabled config finding is still emitted.
	listJSON := syntheticsListResp([]map[string]interface{}{
		syntheticsMonitorEntry("MON-X", "Bad Script Monitor", "SCRIPT_API", "DISABLED"),
	}, "")
	mock := newMock(listJSON, `not json`) // script fetch returns invalid JSON

	findings, err := (&syntheticsAuditFetcher{}).Fetch(context.Background(), mock, 1)
	if err != nil {
		t.Fatalf("should not propagate script fetch errors: %v", err)
	}
	// Config finding from disabled status should still be present
	if len(findings) != 1 {
		t.Errorf("got %d findings, want 1 (disabled config)", len(findings))
	}
	if findings[0].IDType != "" {
		t.Errorf("expected config finding (empty IDType), got IDType=%q", findings[0].IDType)
	}
}
