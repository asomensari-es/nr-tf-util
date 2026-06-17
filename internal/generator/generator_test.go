package generator_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asomensari-es/nr-tf-util/internal/config"
	"github.com/asomensari-es/nr-tf-util/internal/generator"
	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

func makeResult(items []resources.Resource) *resources.ScanResult {
	r := resources.NewScanResult(resources.Account{ID: 42, Name: "Test Account"})
	if len(items) > 0 {
		r.Add("alert_policies", items)
	}
	return r
}

func usRegion() config.Region {
	r, _ := config.Lookup("US")
	return r
}

// ── DryRun ────────────────────────────────────────────────────────────────────

func TestGenerate_DryRun_NoFilesWritten(t *testing.T) {
	dir := t.TempDir()
	result := makeResult([]resources.Resource{
		{TFType: "newrelic_alert_policy", TFName: "my_policy", ImportID: "123", Comment: "My Policy"},
	})

	opts := generator.Options{DryRun: true, Version: "test"}
	var buf bytes.Buffer
	if err := generator.Generate(dir, result, usRegion(), opts, &buf); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	// provider.tf and variables.tf must not exist.
	for _, name := range []string{"provider.tf", "variables.tf", "alert_policies.tf"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("dry-run wrote %s, expected no file", name)
		}
	}

	// But output should mention what would be written.
	output := buf.String()
	if !strings.Contains(output, "dry-run") {
		t.Error("dry-run output should mention 'dry-run'")
	}
}

// ── Real write ────────────────────────────────────────────────────────────────

func TestGenerate_WritesProviderAndVariables(t *testing.T) {
	dir := t.TempDir()
	result := makeResult(nil) // no resources — still writes infra files
	opts := generator.Options{Version: "v0.1.0"}

	if err := generator.Generate(dir, result, usRegion(), opts, &bytes.Buffer{}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	for _, name := range []string{"provider.tf", "variables.tf"} {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", name)
		}
	}
}

func TestGenerate_ProviderTF_USRegion(t *testing.T) {
	dir := t.TempDir()
	result := makeResult(nil)
	opts := generator.Options{Version: "test"}
	generator.Generate(dir, result, usRegion(), opts, &bytes.Buffer{})

	content, err := os.ReadFile(filepath.Join(dir, "provider.tf"))
	if err != nil {
		t.Fatalf("read provider.tf: %v", err)
	}
	s := string(content)
	if !strings.Contains(s, `region     = "US"`) {
		t.Errorf("provider.tf missing US region:\n%s", s)
	}
	if strings.Contains(s, "nerdgraph_api_url") {
		t.Error("US provider.tf should not include nerdgraph_api_url")
	}
}

func TestGenerate_ProviderTF_FedRAMPRegion(t *testing.T) {
	dir := t.TempDir()
	result := makeResult(nil)
	fedRamp, _ := config.Lookup("FedRAMP")
	opts := generator.Options{Version: "test"}
	generator.Generate(dir, result, fedRamp, opts, &bytes.Buffer{})

	content, err := os.ReadFile(filepath.Join(dir, "provider.tf"))
	if err != nil {
		t.Fatalf("read provider.tf: %v", err)
	}
	s := string(content)
	if !strings.Contains(s, "nerdgraph_api_url") {
		t.Errorf("FedRAMP provider.tf must include nerdgraph_api_url:\n%s", s)
	}
	if !strings.Contains(s, "gov-api.newrelic.com") {
		t.Errorf("FedRAMP provider.tf must reference gov-api.newrelic.com:\n%s", s)
	}
}

func TestGenerate_ImportBlocks(t *testing.T) {
	dir := t.TempDir()
	items := []resources.Resource{
		{TFType: "newrelic_alert_policy", TFName: "sap_alerts", ImportID: "111", Comment: "SAP Alerts"},
		{TFType: "newrelic_alert_policy", TFName: "yolo_group", ImportID: "222", Comment: "Yolo Group"},
	}
	result := makeResult(items)
	opts := generator.Options{Version: "v0.1.0"}
	generator.Generate(dir, result, usRegion(), opts, &bytes.Buffer{})

	content, err := os.ReadFile(filepath.Join(dir, "alert_policies.tf"))
	if err != nil {
		t.Fatalf("read alert_policies.tf: %v", err)
	}
	s := string(content)

	checks := []string{
		`to = newrelic_alert_policy.sap_alerts`,
		`id = "111"`,
		`to = newrelic_alert_policy.yolo_group`,
		`id = "222"`,
		"# SAP Alerts",
		"# Yolo Group",
	}
	for _, want := range checks {
		if !strings.Contains(s, want) {
			t.Errorf("alert_policies.tf missing %q\nContent:\n%s", want, s)
		}
	}
}

func TestGenerate_EmptyResourceSkipsFile(t *testing.T) {
	dir := t.TempDir()
	result := makeResult(nil) // zero items under alert_policies
	opts := generator.Options{Version: "test"}
	generator.Generate(dir, result, usRegion(), opts, &bytes.Buffer{})

	// alert_policies.tf should NOT be written when there are 0 resources.
	if _, err := os.Stat(filepath.Join(dir, "alert_policies.tf")); err == nil {
		t.Error("alert_policies.tf should not be written for 0 resources")
	}
}

func TestGenerate_OutputDirectory_CreatedAutomatically(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "nested", "output")
	result := makeResult(nil)
	opts := generator.Options{Version: "test"}

	if err := generator.Generate(dir, result, usRegion(), opts, &bytes.Buffer{}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Error("output directory was not created")
	}
}
