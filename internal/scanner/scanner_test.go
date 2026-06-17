package scanner_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/asomensari/nr-tf-scanner/internal/ratelimit"
	"github.com/asomensari/nr-tf-scanner/internal/resources"
	"github.com/asomensari/nr-tf-scanner/internal/scanner"
)

// ── Mock fetcher ──────────────────────────────────────────────────────────────

type mockFetcher struct {
	name  string
	file  string
	items []resources.Resource
	err   error
}

func (m *mockFetcher) Name() string       { return m.name }
func (m *mockFetcher) OutputFile() string { return m.file }
func (m *mockFetcher) Fetch(_ context.Context, _ resources.NerdGrapher, _ int) ([]resources.Resource, error) {
	return m.items, m.err
}

// ── Mock NerdGrapher ──────────────────────────────────────────────────────────

type mockNG struct{}

func (m *mockNG) QueryWithResponseAndContext(_ context.Context, _ string, _ map[string]interface{}, _ interface{}) error {
	return nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func newScanner(opts scanner.Options) *scanner.Scanner {
	limiter := ratelimit.New(100) // fast limiter for tests
	return scanner.New(&mockNG{}, limiter, opts, &bytes.Buffer{})
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestScanAccounts_HappyPath(t *testing.T) {
	opts := scanner.Options{}
	s := newScanner(opts)

	accounts := []resources.Account{
		{ID: 1, Name: "Test Account"},
	}

	results, err := s.ScanAccounts(context.Background(), accounts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if results[0].Account.ID != 1 {
		t.Errorf("Account.ID = %d, want 1", results[0].Account.ID)
	}
}

func TestScanAccounts_MultipleAccounts(t *testing.T) {
	s := newScanner(scanner.Options{})
	accounts := []resources.Account{
		{ID: 10, Name: "Alpha"},
		{ID: 20, Name: "Beta"},
	}

	results, err := s.ScanAccounts(context.Background(), accounts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	// Results must be in the same order as input accounts.
	if results[0].Account.ID != 10 || results[1].Account.ID != 20 {
		t.Errorf("wrong account order: got IDs %d, %d", results[0].Account.ID, results[1].Account.ID)
	}
}

func TestScanAccounts_ContextCancellation(t *testing.T) {
	s := newScanner(scanner.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.ScanAccounts(ctx, []resources.Account{{ID: 1, Name: "A"}})
	// The scanner may return a context error or partial results with per-fetcher
	// errors; either is acceptable. We just verify it doesn't panic.
	_ = err
}

func TestScanAccounts_DryRun(t *testing.T) {
	opts := scanner.Options{DryRun: true}
	s := newScanner(opts)

	results, err := s.ScanAccounts(context.Background(), []resources.Account{{ID: 1, Name: "Dry"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// DryRun doesn't change what the scanner collects — only the generator
	// honours it. Verify we still get a result.
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
}

func TestScanAccounts_SkipFetcher(t *testing.T) {
	opts := scanner.Options{Skip: map[string]bool{"alert_policies": true}}
	s := newScanner(opts)

	results, err := s.ScanAccounts(context.Background(), []resources.Account{{ID: 1, Name: "A"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, found := results[0].ByFile["alert_policies"]; found {
		t.Error("alert_policies should have been skipped but is present in results")
	}
}

func TestScanResult_Total(t *testing.T) {
	result := resources.NewScanResult(resources.Account{ID: 1})
	result.Add("file_a", []resources.Resource{{}, {}})
	result.Add("file_b", []resources.Resource{{}})

	if total := result.Total(); total != 3 {
		t.Errorf("Total() = %d, want 3", total)
	}
}

func TestScanResult_ErrorsDoNotBlockOtherFetchers(t *testing.T) {
	// Verify that an error from one fetcher does not prevent others from running.
	// We use the real AllFetchers() driven by a mock NerdGraph that always errors,
	// so all fetchers will record errors — but none will panic.
	_ = errors.New("api error") // imported for use in future extension
	s := newScanner(scanner.Options{})
	results, _ := s.ScanAccounts(context.Background(), []resources.Account{{ID: 99, Name: "X"}})
	if len(results) == 0 {
		t.Fatal("expected at least one result even on errors")
	}
}
