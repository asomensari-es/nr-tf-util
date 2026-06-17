package config_test

import (
	"testing"

	"github.com/asomensari/nr-tf-scanner/internal/config"
)

func TestLookup_KnownRegions(t *testing.T) {
	cases := []struct {
		input            string
		wantName         string
		wantClientRegion string
		wantOverride     string
	}{
		{"US", "US", "US", ""},
		{"us", "US", "US", ""},   // case-insensitive
		{"EU", "EU", "EU", ""},
		{"eu", "EU", "EU", ""},
		{"JP", "JP", "JP", ""},
		{"jp", "JP", "JP", ""},
		{
			"FedRAMP", "FedRAMP", "US",
			"https://gov-api.newrelic.com/graphql",
		},
		{
			"fedramp", "FedRAMP", "US",
			"https://gov-api.newrelic.com/graphql",
		},
		{
			"FEDRAMP", "FedRAMP", "US",
			"https://gov-api.newrelic.com/graphql",
		},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			r, ok := config.Lookup(tc.input)
			if !ok {
				t.Fatalf("Lookup(%q) returned false, want true", tc.input)
			}
			if r.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", r.Name, tc.wantName)
			}
			if r.ClientRegion != tc.wantClientRegion {
				t.Errorf("ClientRegion = %q, want %q", r.ClientRegion, tc.wantClientRegion)
			}
			if r.NerdGraphOverride != tc.wantOverride {
				t.Errorf("NerdGraphOverride = %q, want %q", r.NerdGraphOverride, tc.wantOverride)
			}
			if r.NerdGraphURL == "" {
				t.Error("NerdGraphURL must not be empty")
			}
		})
	}
}

func TestLookup_UnknownRegion(t *testing.T) {
	_, ok := config.Lookup("MARS")
	if ok {
		t.Error("Lookup(\"MARS\") returned true, want false")
	}
}

func TestValidNames_NotEmpty(t *testing.T) {
	names := config.ValidNames()
	if len(names) == 0 {
		t.Error("ValidNames() returned empty slice")
	}
}
