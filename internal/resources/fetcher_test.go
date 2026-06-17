package resources

import (
	"testing"
)

// TestSlugify verifies basic slug generation rules.
func TestSlugify(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"My Alert Policy", "my_alert_policy"},
		{"CPU Usage Too High!", "cpu_usage_too_high"},
		{"123 starts with digit", "r_123_starts_with_digit"},
		{"  leading/trailing spaces  ", "leading_trailing_spaces"},
		{"Multiple   Spaces", "multiple_spaces"},
		{"café résumé", "caf_r_sum"},  // non-ASCII stripped
		{"", "unnamed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen := make(map[string]bool)
			got := slugify(tc.name, seen)
			if got != tc.want {
				t.Errorf("slugify(%q) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

// TestSlugify_Deduplication verifies that duplicate names get a numeric suffix.
func TestSlugify_Deduplication(t *testing.T) {
	seen := make(map[string]bool)

	first := slugify("My Policy", seen)
	second := slugify("My Policy", seen)
	third := slugify("My Policy", seen)

	if first != "my_policy" {
		t.Errorf("first = %q, want \"my_policy\"", first)
	}
	if second != "my_policy_2" {
		t.Errorf("second = %q, want \"my_policy_2\"", second)
	}
	if third != "my_policy_3" {
		t.Errorf("third = %q, want \"my_policy_3\"", third)
	}
}

// TestSlugify_ScopedDedup verifies that a fresh seen map resets deduplication.
func TestSlugify_ScopedDedup(t *testing.T) {
	seen1 := make(map[string]bool)
	seen2 := make(map[string]bool)

	a := slugify("My Policy", seen1)
	b := slugify("My Policy", seen2) // different scope

	if a != "my_policy" || b != "my_policy" {
		t.Errorf("expected both to be \"my_policy\", got %q and %q", a, b)
	}
}
