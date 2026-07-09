package cleanup

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

// ── Mock NerdGrapher ──────────────────────────────────────────────────────────

type mockNG struct {
	mu    sync.Mutex
	calls []map[string]interface{}
	err   error
}

func (m *mockNG) QueryWithResponseAndContext(_ context.Context, _ string, vars map[string]interface{}, _ interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make(map[string]interface{}, len(vars))
	for k, v := range vars {
		cp[k] = v
	}
	m.calls = append(m.calls, cp)
	return m.err
}

func (m *mockNG) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// ── CSV helpers ───────────────────────────────────────────────────────────────

const csvHeader = "account_id,account_name,asset_type,asset_id,asset_name,nrql_query,location,id_type,id_value,resolved,entity_name,entity_type,suggestion\n"

func makeCSV(rows ...string) string {
	return csvHeader + strings.Join(rows, "\n") + "\n"
}

// configRow builds a CSV row for a config finding (id_type empty).
func configRow(accountID, accountName, assetType, assetID, assetName, suggestion string) string {
	return accountID + "," + accountName + "," + assetType + "," + assetID + "," + assetName + ",,,,,false,,,\"" + suggestion + "\""
}

// idRefRow builds a CSV row for a hardcoded-ID finding (id_type non-empty).
func idRefRow(accountID, assetType, assetID string) string {
	return accountID + ",Prod," + assetType + "," + assetID + ",SomeAsset,,cond query,appId,55555,false,,,"
}

// ── ParseCSV tests ────────────────────────────────────────────────────────────

func TestParseCSV_FiltersConfigFindings(t *testing.T) {
	csv := makeCSV(
		configRow("1234", "Prod", "nrql_condition", "1234:99", "Disabled Alert", "Condition is disabled"),
		idRefRow("1234", "nrql_condition", "1234:77"), // id_type=appId → must be excluded
	)

	targets, err := ParseCSV(strings.NewReader(csv), nil)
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
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	if targets[0].AssetType != "nrql_condition" {
		t.Errorf("AssetType = %q, want nrql_condition", targets[0].AssetType)
	}
}

func TestParseCSV_NoAssetTypeFilter_IncludesAllSupported(t *testing.T) {
	csv := makeCSV(
		configRow("1", "A", "nrql_condition", "1:10", "Cond", "disabled"),
		configRow("1", "A", "alert_policy", "20", "Policy", "empty policy"),
	)

	targets, err := ParseCSV(strings.NewReader(csv), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 2 {
		t.Errorf("got %d targets, want 2", len(targets))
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
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1 (dashboard should be skipped)", len(targets))
	}
	if targets[0].AssetType != "nrql_condition" {
		t.Errorf("AssetType = %q, want nrql_condition", targets[0].AssetType)
	}
}

func TestParseCSV_Deduplication(t *testing.T) {
	// Same asset appearing twice (different rows, e.g. two findings for the same policy)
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

func TestParseCSV_FieldsPopulated(t *testing.T) {
	csv := makeCSV(
		configRow("9", "Staging", "nrql_condition", "9:3", "CPU Alert", "Condition is disabled"),
	)

	targets, err := ParseCSV(strings.NewReader(csv), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(targets))
	}
	tgt := targets[0]
	if tgt.AccountID != 9 {
		t.Errorf("AccountID = %d, want 9", tgt.AccountID)
	}
	if tgt.AccountName != "Staging" {
		t.Errorf("AccountName = %q, want Staging", tgt.AccountName)
	}
	if tgt.AssetName != "CPU Alert" {
		t.Errorf("AssetName = %q, want CPU Alert", tgt.AssetName)
	}
	if tgt.Suggestion != "Condition is disabled" {
		t.Errorf("Suggestion = %q", tgt.Suggestion)
	}
}

func TestParseCSV_MissingRequiredColumn(t *testing.T) {
	// CSV without asset_id column
	badCSV := "account_id,account_name,asset_type\n1,A,nrql_condition\n"
	_, err := ParseCSV(strings.NewReader(badCSV), nil)
	if err == nil {
		t.Error("expected error for missing required column, got nil")
	}
}

func TestParseCSV_Empty(t *testing.T) {
	targets, err := ParseCSV(strings.NewReader(csvHeader), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("got %d targets, want 0", len(targets))
	}
}

// ── Run tests ─────────────────────────────────────────────────────────────────

func TestRun_NoTargets(t *testing.T) {
	mock := &mockNG{}
	var out bytes.Buffer
	err := Run(context.Background(), mock, nil, false, &out, strings.NewReader(""))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls, made %d", mock.callCount())
	}
	if !strings.Contains(out.String(), "nothing to delete") {
		t.Errorf("expected 'nothing to delete' message, got: %q", out.String())
	}
}

func TestRun_DryRun(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:42", AssetName: "Slow Query"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	err := Run(context.Background(), mock, targets, true, &out, strings.NewReader(""))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 API calls in dry-run, made %d", mock.callCount())
	}
	if !strings.Contains(out.String(), "DRY-RUN") {
		t.Errorf("expected DRY-RUN marker in output, got: %q", out.String())
	}
}

func TestRun_WrongConfirmation(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:42", AssetName: "Slow Query"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	err := Run(context.Background(), mock, targets, false, &out, strings.NewReader("yes\n"))
	if err == nil {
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
	err := Run(context.Background(), mock, targets, false, &out, strings.NewReader("delete 1 assets\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 1 {
		t.Fatalf("expected 1 API call, made %d", mock.callCount())
	}
	vars := mock.calls[0]
	if vars["accountId"] != 1 {
		t.Errorf("accountId = %v, want 1", vars["accountId"])
	}
	if vars["id"] != "42" {
		t.Errorf("id = %v, want 42 (condition part only)", vars["id"])
	}
}

func TestRun_CorrectConfirmation_AlertPolicy(t *testing.T) {
	targets := []Target{
		{AccountID: 2, AccountName: "Staging", AssetType: "alert_policy", AssetID: "999", AssetName: "Empty Policy"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	err := Run(context.Background(), mock, targets, false, &out, strings.NewReader("delete 1 assets\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.callCount() != 1 {
		t.Fatalf("expected 1 API call, made %d", mock.callCount())
	}
	vars := mock.calls[0]
	if vars["accountId"] != 2 {
		t.Errorf("accountId = %v, want 2", vars["accountId"])
	}
	if vars["id"] != "999" {
		t.Errorf("id = %v, want 999 (bare policy ID)", vars["id"])
	}
}

func TestRun_MultipleTargets_TokenMatchesCount(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:10", AssetName: "A"},
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:11", AssetName: "B"},
		{AccountID: 2, AccountName: "Dev", AssetType: "alert_policy", AssetID: "5", AssetName: "C"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	// Token must be "delete 3 assets" — wrong count should fail
	err := Run(context.Background(), mock, targets, false, &out, strings.NewReader("delete 2 assets\n"))
	if err == nil {
		t.Fatal("expected error for wrong token count")
	}
	if mock.callCount() != 0 {
		t.Errorf("expected 0 calls after bad token, made %d", mock.callCount())
	}

	// Correct token
	mock2 := &mockNG{}
	var out2 bytes.Buffer
	err = Run(context.Background(), mock2, targets, false, &out2, strings.NewReader("delete 3 assets\n"))
	if err != nil {
		t.Fatalf("unexpected error with correct token: %v", err)
	}
	if mock2.callCount() != 3 {
		t.Errorf("expected 3 API calls, made %d", mock2.callCount())
	}
}

func TestRun_PartialFailure_ReportsError(t *testing.T) {
	targets := []Target{
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:10", AssetName: "A"},
		{AccountID: 1, AccountName: "Prod", AssetType: "nrql_condition", AssetID: "1:11", AssetName: "B"},
	}
	mock := &mockNG{err: errors.New("API unavailable")}
	var out bytes.Buffer
	err := Run(context.Background(), mock, targets, false, &out, strings.NewReader("delete 2 assets\n"))
	if err == nil {
		t.Fatal("expected error when deletions fail")
	}
	if !strings.Contains(out.String(), "FAIL") {
		t.Errorf("expected FAIL lines in output, got: %q", out.String())
	}
}

func TestRun_OutputShowsPlanBeforeConfirmation(t *testing.T) {
	targets := []Target{
		{AccountID: 42, AccountName: "MyAccount", AssetType: "alert_policy", AssetID: "7", AssetName: "Old Policy"},
	}
	mock := &mockNG{}
	var out bytes.Buffer
	// Abort immediately to check pre-confirmation output
	_ = Run(context.Background(), mock, targets, false, &out, strings.NewReader("wrong\n"))

	output := out.String()
	if !strings.Contains(output, "MyAccount") {
		t.Errorf("expected account name in output, got: %q", output)
	}
	if !strings.Contains(output, "Old Policy") {
		t.Errorf("expected asset name in output, got: %q", output)
	}
	if !strings.Contains(output, "delete 1 assets") {
		t.Errorf("expected confirmation token in output, got: %q", output)
	}
}
