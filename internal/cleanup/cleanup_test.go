package cleanup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

// ── Mock NerdGrapher ──────────────────────────────────────────────────────────

type mockNG struct {
	mu        sync.Mutex
	responses []string // FIFO JSON responses for each call; loops on last if exhausted
	calls     []map[string]interface{}
	err       error
}

func newMock(responses ...string) *mockNG { return &mockNG{responses: responses} }

func (m *mockNG) QueryWithResponseAndContext(_ context.Context, _ string, vars map[string]interface{}, response interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cp := make(map[string]interface{}, len(vars))
	for k, v := range vars {
		cp[k] = v
	}
	m.calls = append(m.calls, cp)

	if m.err != nil {
		return m.err
	}
	if len(m.responses) == 0 {
		return nil
	}

	idx := len(m.calls) - 1
	if idx >= len(m.responses) {
		idx = len(m.responses) - 1
	}
	return json.Unmarshal([]byte(m.responses[idx]), response)
}

func (m *mockNG) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *mockNG) callVars(i int) map[string]interface{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[i]
}

// ── CSV helpers ───────────────────────────────────────────────────────────────

const csvHeader = "account_id,account_name,asset_type,asset_id,asset_name,nrql_query,location,id_type,id_value,resolved,entity_name,entity_type,suggestion\n"

func makeCSV(rows ...string) string {
	return csvHeader + strings.Join(rows, "\n") + "\n"
}

func configRow(accountID, accountName, assetType, assetID, assetName, suggestion string) string {
	return accountID + "," + accountName + "," + assetType + "," + assetID + "," +
		assetName + ",,,,,false,,," + suggestion
}

func entityRow(accountID, accountName, assetType, assetID, assetName, location, idValue string) string {
	return accountID + "," + accountName + "," + assetType + "," + assetID + "," +
		assetName + ",," + location + ",entityGuid," + idValue + ",false,,,"
}

func idRefRow(accountID, assetType, assetID string) string {
	return accountID + ",Prod," + assetType + "," + assetID + ",SomeAsset,,cond query,appId,55555,false,,,"
}

// ── ParseCSV — config finding types ──────────────────────────────────────────

func TestParseCSV_FiltersConfigFindings(t *testing.T) {
	csv := makeCSV(
		configRow("1234", "Prod", "nrql_condition", "1234:99", "Disabled Alert", "Condition is disabled"),
		idRefRow("1234", "nrql_condition", "1234:77"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"nrql_condition"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	if targets[0].AssetID != "1234:99" {
		t.Errorf("AssetID = %q, want 1234:99", targets[0].AssetID)
	}
}

func TestParseCSV_AssetTypeFilter(t *testing.T) {
	csv := makeCSV(
		configRow("1", "A", "nrql_condition", "1:10", "Cond", "disabled"),
		configRow("1", "A", "alert_policy", "20", "Policy", "empty policy"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"nrql_condition"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 || targets[0].AssetType != "nrql_condition" {
		t.Errorf("got %d targets with type %q, want 1 nrql_condition", len(targets), targets[0].AssetType)
	}
}

func TestParseCSV_NoFilter_IncludesAllSupported(t *testing.T) {
	csv := makeCSV(
		configRow("1", "A", "nrql_condition", "1:10", "Cond", "disabled"),
		configRow("1", "A", "alert_policy", "20", "Policy", "empty policy"),
		entityRow("1", "A", "workload", "99", "WL", "static entity list", "GUID-1"),
		entityRow("1", "A", "workflow", "wf-1", "WF", "filter predicate: entity.guid", "GUID-2"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 4 {
		t.Errorf("got %d targets, want 4", len(targets))
	}
}

func TestParseCSV_Deduplication(t *testing.T) {
	csv := makeCSV(
		configRow("1", "A", "alert_policy", "50", "P1", "no conditions"),
		configRow("1", "A", "alert_policy", "50", "P1", "no notification"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Errorf("got %d targets after dedup, want 1", len(targets))
	}
}

func TestParseCSV_SkipsUnsupportedAssetTypes(t *testing.T) {
	csv := makeCSV(
		configRow("1", "A", "dashboard", "guid-abc", "My Dashboard", "some issue"),
		configRow("1", "A", "nrql_condition", "1:5", "Cond", "disabled"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 || targets[0].AssetType != "nrql_condition" {
		t.Errorf("got unexpected targets: %+v", targets)
	}
}

func TestParseCSV_MissingRequiredColumn(t *testing.T) {
	badCSV := "account_id,account_name,asset_type\n1,A,nrql_condition\n"
	_, err := ParseCSV(strings.NewReader(badCSV), nil)
	if err == nil {
		t.Error("expected error for missing column, got nil")
	}
}

// ── ParseCSV — entity-removal types ──────────────────────────────────────────

func TestParseCSV_WorkloadEntity_MatchesStaticList(t *testing.T) {
	csv := makeCSV(
		entityRow("1", "Prod", "workload", "42", "My Workload", "static entity list", "GUID-AAA"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"workload_entity"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	tgt := targets[0]
	if tgt.AssetType != "workload_entity" {
		t.Errorf("AssetType = %q, want workload_entity", tgt.AssetType)
	}
	if tgt.AssetID != "42" {
		t.Errorf("AssetID = %q, want 42", tgt.AssetID)
	}
	if tgt.IDValue != "GUID-AAA" {
		t.Errorf("IDValue = %q, want GUID-AAA", tgt.IDValue)
	}
}

func TestParseCSV_WorkloadEntity_SkipsDynamicFilter(t *testing.T) {
	// entityGuid found in a dynamic filter query should NOT be selected as workload_entity
	csv := makeCSV(
		entityRow("1", "Prod", "workload", "42", "My Workload", "dynamic filter [1]", "GUID-AAA"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"workload_entity"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("got %d targets, want 0 (dynamic filter should be excluded)", len(targets))
	}
}

func TestParseCSV_WorkflowEntity_Matches(t *testing.T) {
	csv := makeCSV(
		entityRow("1", "Prod", "workflow", "wf-abc", "My Workflow", "filter predicate: entity.guid", "GUID-BBB"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"workflow_entity"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	tgt := targets[0]
	if tgt.AssetType != "workflow_entity" {
		t.Errorf("AssetType = %q, want workflow_entity", tgt.AssetType)
	}
	if tgt.IDValue != "GUID-BBB" {
		t.Errorf("IDValue = %q, want GUID-BBB", tgt.IDValue)
	}
}

func TestParseCSV_EntityDeduplication(t *testing.T) {
	// Same entity GUID in same workload twice (shouldn't happen but be safe)
	csv := makeCSV(
		entityRow("1", "A", "workload", "42", "WL", "static entity list", "GUID-X"),
		entityRow("1", "A", "workload", "42", "WL", "static entity list", "GUID-X"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"workload_entity"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Errorf("got %d targets after dedup, want 1", len(targets))
	}
}

func TestParseCSV_EntityDeduplication_DifferentGUIDs(t *testing.T) {
	// Two different GUIDs in the same workload — both should be targeted
	csv := makeCSV(
		entityRow("1", "A", "workload", "42", "WL", "static entity list", "GUID-1"),
		entityRow("1", "A", "workload", "42", "WL", "static entity list", "GUID-2"),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"workload_entity"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 2 {
		t.Errorf("got %d targets, want 2", len(targets))
	}
}

// ── Run tests ─────────────────────────────────────────────────────────────────

func TestRun_NoTargets(t *testing.T) {
	mock := &mockNG{}
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, nil, false, &out, strings.NewReader("")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls, made %d", mock.callCount())
	}
}

func TestRun_DryRun(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:42", AssetName: "Slow Query"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, true, &out, strings.NewReader("")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls in dry-run, made %d", mock.callCount())
	}
	if !strings.Contains(out.String(), "DRY-RUN") {
		t.Errorf("expected DRY-RUN in output, got: %q", out.String())
	}
}

func TestRun_WrongConfirmation(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:42", AssetName: "Slow Query"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("yes\n")); err == nil {
		t.Fatal("expected error for wrong confirmation, got nil")
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls after abort, made %d", mock.callCount())
	}
}

func TestRun_CorrectConfirmation_NRQLCondition(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:42", AssetName: "Slow Query"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 1 {
		t.Fatalf("expected 1 API call, made %d", mock.callCount())
	}
	vars := mock.callVars(0)
	if vars["accountId"] != 1 {
		t.Errorf("accountId = %v, want 1", vars["accountId"])
	}
	if vars["id"] != "42" {
		t.Errorf("id = %v, want 42", vars["id"])
	}
}

func TestRun_CorrectConfirmation_AlertPolicy(t *testing.T) {
	targets := []Target{
		{AccountID: 2, AccountName: "Staging", AssetType: "alert_policy", AssetID: "999", AssetName: "Empty Policy"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	vars := mock.callVars(0)
	if vars["id"] != "999" {
		t.Errorf("id = %v, want 999", vars["id"])
	}
}

func TestRun_CorrectConfirmation_WorkloadEntity(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "workload_entity", AssetID: "WL-GUID", AssetName: "Checkout Workload", IDValue: "ENTITY-1"},
	}
	mock := newMock(
		workloadFetchResp("WL-GUID", "ENTITY-1", "ENTITY-2"),
		`{}`, // update response
	)
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 2 {
		t.Errorf("expected 2 API calls (fetch + update), made %d", mock.callCount())
	}
	if !strings.Contains(out.String(), "OK") {
		t.Errorf("expected OK in output, got: %q", out.String())
	}
}

func TestRun_CorrectConfirmation_WorkflowEntity(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "workflow_entity", AssetID: "wf-1", AssetName: "Alert Router", IDValue: "GUID-A"},
	}
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-A", "GUID-B"}},
	}
	mock := newMock(workflowFetchResp("wf-1", predicates), workflowUpdateOKResp())
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 2 {
		t.Errorf("expected 2 API calls (fetch + update), made %d", mock.callCount())
	}
	if !strings.Contains(out.String(), "OK") {
		t.Errorf("expected OK in output, got: %q", out.String())
	}
}

func TestRun_PartialFailure_ReportsError(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:10", AssetName: "A"},
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:11", AssetName: "B"},
	}
	mock := &mockNG{err: errors.New("API unavailable")}
	var out bytes.Buffer
	err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 2 assets\n"))
	if err == nil {
		t.Fatal("expected error when deletions fail")
	}
	if !strings.Contains(out.String(), "FAIL") {
		t.Errorf("expected FAIL lines in output, got: %q", out.String())
	}
}

// ── Workload entity removal tests ─────────────────────────────────────────────

func workloadFetchResp(guid string, entityGUIDs ...string) string {
	entities := make([]map[string]string, 0, len(entityGUIDs))
	for _, g := range entityGUIDs {
		entities = append(entities, map[string]string{"guid": g})
	}
	b, _ := json.Marshal(map[string]interface{}{
		"actor": map[string]interface{}{
			"account": map[string]interface{}{
				"workload": map[string]interface{}{
					"collection": map[string]interface{}{
						"guid":     guid,
						"entities": entities,
					},
				},
			},
		},
	})
	return string(b)
}

func TestRemoveWorkloadEntity_Success(t *testing.T) {
	mock := newMock(
		workloadFetchResp("WL-GUID", "ENTITY-1", "ENTITY-2", "ENTITY-3"),
		`{}`, // update response
	)
	err := removeWorkloadEntity(context.Background(), mock, 1, "WL-GUID", "ENTITY-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 2 {
		t.Fatalf("expected 2 API calls (fetch + update), made %d", mock.callCount())
	}
	fetchVars := mock.callVars(0)
	if fetchVars["workloadGuid"] != "WL-GUID" {
		t.Errorf("fetch workloadGuid = %v, want WL-GUID", fetchVars["workloadGuid"])
	}
	updateVars := mock.callVars(1)
	if updateVars["guid"] != "WL-GUID" {
		t.Errorf("update guid = %v, want WL-GUID", updateVars["guid"])
	}
	guids, _ := updateVars["entityGuids"].([]string)
	for _, g := range guids {
		if g == "ENTITY-2" {
			t.Error("ENTITY-2 should have been removed from entityGuids")
		}
	}
	if len(guids) != 2 {
		t.Errorf("entityGuids length = %d, want 2", len(guids))
	}
}

func TestRemoveWorkloadEntity_GUIDNotFound(t *testing.T) {
	mock := newMock(workloadFetchResp("WL-GUID", "ENTITY-1"))
	err := removeWorkloadEntity(context.Background(), mock, 1, "WL-GUID", "ENTITY-NOT-HERE")
	if err == nil {
		t.Fatal("expected error when GUID not in workload")
	}
	if mock.callCount() != 1 {
		t.Errorf("expected 1 call (fetch only), made %d", mock.callCount())
	}
}

func TestRemoveWorkloadEntity_WorkloadNotFound(t *testing.T) {
	mock := newMock(`{"actor":{"account":{"workload":{"collection":null}}}}`)
	err := removeWorkloadEntity(context.Background(), mock, 1, "WL-GUID-MISSING", "ENTITY-1")
	if err == nil {
		t.Fatal("expected error when workload collection is null")
	}
}

// ── Workflow entity removal tests ─────────────────────────────────────────────

func workflowFetchResp(id string, predicates []map[string]interface{}) string {
	b, _ := json.Marshal(map[string]interface{}{
		"actor": map[string]interface{}{
			"account": map[string]interface{}{
				"aiWorkflows": map[string]interface{}{
					"workflows": map[string]interface{}{
						"entities": []map[string]interface{}{
							{
								"id": id,
								"issuesFilter": map[string]interface{}{
									"type":       "FILTER",
									"predicates": predicates,
								},
							},
						},
					},
				},
			},
		},
	})
	return string(b)
}

func workflowUpdateOKResp() string {
	return `{"aiWorkflowsUpdateWorkflow":{"workflow":{"id":"wf-1"},"errors":[]}}`
}

func TestRemoveWorkflowEntity_Success(t *testing.T) {
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-A", "GUID-B", "GUID-C"}},
		{"attribute": "labels.policyIds", "operator": "EXACTLY_MATCHES", "values": []string{"99"}},
	}
	mock := newMock(
		workflowFetchResp("wf-1", predicates),
		workflowUpdateOKResp(),
	)
	err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-B")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 2 {
		t.Fatalf("expected 2 API calls, made %d", mock.callCount())
	}
	updateVars := mock.callVars(1)
	data, _ := updateVars["updateWorkflowData"].(map[string]interface{})
	if data["id"] != "wf-1" {
		t.Errorf("updateWorkflowData.id = %v, want wf-1", data["id"])
	}
}

func TestRemoveWorkflowEntity_DropsEmptyPredicate(t *testing.T) {
	// Only one GUID in predicate — after removal the predicate is dropped;
	// a second predicate remains so the update should still proceed.
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-ONLY"}},
		{"attribute": "labels.policyIds", "operator": "EXACTLY_MATCHES", "values": []string{"99"}},
	}
	mock := newMock(workflowFetchResp("wf-1", predicates), workflowUpdateOKResp())
	if err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-ONLY"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 2 calls: fetch + update
	if mock.callCount() != 2 {
		t.Errorf("expected 2 calls, made %d", mock.callCount())
	}
}

func TestRemoveWorkflowEntity_AbortsIfAllPredicatesWouldBeEmpty(t *testing.T) {
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-ONLY"}},
	}
	mock := newMock(workflowFetchResp("wf-1", predicates))
	err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-ONLY")
	if err == nil {
		t.Fatal("expected error when all predicates would be removed")
	}
	if mock.callCount() != 1 {
		t.Errorf("expected 1 call (fetch only), made %d", mock.callCount())
	}
}

func TestRemoveWorkflowEntity_GUIDNotFound(t *testing.T) {
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-A"}},
	}
	mock := newMock(workflowFetchResp("wf-1", predicates))
	err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-NOT-HERE")
	if err == nil {
		t.Fatal("expected error when GUID not found in predicates")
	}
}

func TestRemoveWorkflowEntity_WorkflowNotFound(t *testing.T) {
	mock := newMock(`{"actor":{"account":{"aiWorkflows":{"workflows":{"entities":[]}}}}}`)
	err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-A")
	if err == nil {
		t.Fatal("expected error when workflow not found")
	}
}

func TestDeleteAsset_UnsupportedType(t *testing.T) {
	mock := newMock()
	err := deleteAsset(context.Background(), mock, nil, Target{
		AssetType: "unsupported_type",
		AssetID:   "123",
	})
	if err == nil {
		t.Fatal("expected error for unsupported asset type, got nil")
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls for unsupported type, got %d", mock.callCount())
	}
}

func TestRemoveWorkflowEntity_APIErrorOnUpdate(t *testing.T) {
	predicates := []map[string]interface{}{
		{"attribute": "entity.guid", "operator": "CONTAINS", "values": []string{"GUID-A", "GUID-B"}},
	}
	resp := `{"aiWorkflowsUpdateWorkflow":{"workflow":{"id":""},"errors":[{"description":"permission denied","type":"FORBIDDEN"}]}}`
	mock := newMock(workflowFetchResp("wf-1", predicates), resp)
	err := removeWorkflowEntity(context.Background(), mock, 1, "wf-1", "GUID-A")
	if err == nil {
		t.Fatal("expected error when API returns errors array")
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected permission denied in error, got: %v", err)
	}
}

// ── Synthetics monitor deletion tests ────────────────────────────────────────

func TestDeleteSyntheticsMonitor_Success(t *testing.T) {
	mock := newMock(`{"syntheticsDeleteMonitor":{"deletedGuid":"MON-GUID-1"}}`)
	err := deleteSyntheticsMonitor(context.Background(), mock, "MON-GUID-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 1 {
		t.Errorf("expected 1 API call, got %d", mock.callCount())
	}
	vars := mock.callVars(0)
	if vars["guid"] != "MON-GUID-1" {
		t.Errorf("guid = %v, want MON-GUID-1", vars["guid"])
	}
}

func TestParseCSV_SyntheticsMonitor(t *testing.T) {
	csv := makeCSV(
		configRow("1", "Prod", "synthetics_monitor", "MON-GUID-1", "Ping Check", "Monitor is disabled"),
		configRow("1", "Prod", "nrql_condition", "1:99", "Dormant Alert", ""),
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"synthetics_monitor"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	if targets[0].AssetType != "synthetics_monitor" {
		t.Errorf("AssetType = %q, want synthetics_monitor", targets[0].AssetType)
	}
	if targets[0].AssetID != "MON-GUID-1" {
		t.Errorf("AssetID = %q, want MON-GUID-1", targets[0].AssetID)
	}
}

func TestRun_CorrectConfirmation_SyntheticsMonitor(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "synthetics_monitor", AssetID: "MON-GUID-42", AssetName: "Ping Check"},
	}
	mock := newMock(`{"syntheticsDeleteMonitor":{"deletedGuid":"MON-GUID-42"}}`)
	var out bytes.Buffer
	if err := Run(context.Background(), mock, nil, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 1 {
		t.Errorf("expected 1 API call, got %d", mock.callCount())
	}
	vars := mock.callVars(0)
	if vars["guid"] != "MON-GUID-42" {
		t.Errorf("guid = %v, want MON-GUID-42", vars["guid"])
	}
	if !strings.Contains(out.String(), "OK") {
		t.Errorf("expected OK in output, got: %q", out.String())
	}
}

// ── Legacy condition deletion tests ──────────────────────────────────────────

type mockRESTClient struct {
	calls []int
	err   error
}

func (m *mockRESTClient) DeleteLegacyCondition(_ context.Context, conditionID int) error {
	m.calls = append(m.calls, conditionID)
	return m.err
}

func TestParseCSV_LegacyCondition(t *testing.T) {
	csv := makeCSV(
		// migration-notice row (id_type empty) — should be matched
		configRow("1", "Prod", "legacy_condition", "10:55", "Apdex", "Legacy apm_app_metric condition"),
		// entity-ID row (id_type non-empty) — should be skipped
		"1,Prod,legacy_condition,10:55,Apdex,,monitored entities list,appId,111111,false,,,",
	)
	targets, err := ParseCSV(strings.NewReader(csv), []string{"legacy_condition"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1 (only migration-notice row)", len(targets))
	}
	if targets[0].AssetType != "legacy_condition" {
		t.Errorf("AssetType = %q, want legacy_condition", targets[0].AssetType)
	}
	if targets[0].AssetID != "10:55" {
		t.Errorf("AssetID = %q, want 10:55", targets[0].AssetID)
	}
}

func TestDeleteLegacyCondition_Success(t *testing.T) {
	rest := &mockRESTClient{}
	if err := deleteLegacyCondition(context.Background(), rest, "10:55"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rest.calls) != 1 || rest.calls[0] != 55 {
		t.Errorf("expected DeleteLegacyCondition(55), got calls=%v", rest.calls)
	}
}

func TestDeleteLegacyCondition_NilRest(t *testing.T) {
	if err := deleteLegacyCondition(context.Background(), nil, "10:55"); err == nil {
		t.Fatal("expected error when REST client is nil")
	}
}

func TestDeleteLegacyCondition_BadAssetID(t *testing.T) {
	rest := &mockRESTClient{}
	if err := deleteLegacyCondition(context.Background(), rest, "no-colon"); err == nil {
		t.Fatal("expected error for malformed asset_id")
	}
	if len(rest.calls) != 0 {
		t.Errorf("expected no REST calls on bad asset_id, got %d", len(rest.calls))
	}
}

func TestRun_LegacyCondition(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "legacy_condition", AssetID: "10:55", AssetName: "Apdex"},
	}
	ng := &mockNG{}
	rest := &mockRESTClient{}
	var out bytes.Buffer
	if err := Run(context.Background(), ng, rest, targets, false, &out, strings.NewReader("delete 1 assets\n")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ng.callCount() != 0 {
		t.Errorf("expected 0 NerdGraph calls for legacy_condition, got %d", ng.callCount())
	}
	if len(rest.calls) != 1 || rest.calls[0] != 55 {
		t.Errorf("expected REST DeleteLegacyCondition(55), got calls=%v", rest.calls)
	}
	if !strings.Contains(out.String(), "OK") {
		t.Errorf("expected OK in output, got: %q", out.String())
	}
}
