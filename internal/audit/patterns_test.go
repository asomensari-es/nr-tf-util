package audit

import (
	"testing"
)

// testGUID is a 32-char base64 string that satisfies the entityGuid regex.
const testGUID = "MTIzNDU2N3xBUE18QVBQTENGQVRJTw=="

func TestScanText_ScalarPatterns(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantType string
		wantVal  string
	}{
		{
			name:     "entityGuid with dot",
			text:     "WHERE entity.guid = '" + testGUID + "'",
			wantType: "entityGuid",
			wantVal:  testGUID,
		},
		{
			name:     "entityGuid without dot",
			text:     "WHERE entityGuid = '" + testGUID + "'",
			wantType: "entityGuid",
			wantVal:  testGUID,
		},
		{
			name:     "entityGuid case insensitive",
			text:     "WHERE ENTITY.GUID = '" + testGUID + "'",
			wantType: "entityGuid",
			wantVal:  testGUID,
		},
		{
			name:     "appId scalar",
			text:     "WHERE appId = 123456",
			wantType: "appId",
			wantVal:  "123456",
		},
		{
			name:     "appId case insensitive",
			text:     "WHERE APPID = 999",
			wantType: "appId",
			wantVal:  "999",
		},
		{
			name:     "hostId scalar",
			text:     "WHERE hostId = 78901",
			wantType: "hostId",
			wantVal:  "78901",
		},
		{
			name:     "entityId scalar",
			text:     "WHERE entityId = 11111",
			wantType: "entityId",
			wantVal:  "11111",
		},
		{
			name:     "monitorId scalar",
			text:     "WHERE monitorId = 'abc-def-123'",
			wantType: "monitorId",
			wantVal:  "abc-def-123",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			matches := ScanText(tc.text, "loc")
			if len(matches) != 1 {
				t.Fatalf("ScanText(%q) got %d match(es), want 1", tc.text, len(matches))
			}
			if matches[0].IDType != tc.wantType {
				t.Errorf("IDType = %q, want %q", matches[0].IDType, tc.wantType)
			}
			if matches[0].IDValue != tc.wantVal {
				t.Errorf("IDValue = %q, want %q", matches[0].IDValue, tc.wantVal)
			}
			if matches[0].Location != "loc" {
				t.Errorf("Location = %q, want %q", matches[0].Location, "loc")
			}
		})
	}
}

func TestScanText_InListPatterns(t *testing.T) {
	guid2 := "VVdYWVpBQkNERUZHSElKS0xNTg=="

	tests := []struct {
		name      string
		text      string
		wantType  string
		wantCount int
		wantVals  []string
	}{
		{
			name:      "appId IN list",
			text:      "appId IN (111, 222, 333)",
			wantType:  "appId",
			wantCount: 3,
			wantVals:  []string{"111", "222", "333"},
		},
		{
			name:      "hostId IN list",
			text:      "hostId IN (11, 22)",
			wantType:  "hostId",
			wantCount: 2,
			wantVals:  []string{"11", "22"},
		},
		{
			name:      "entityId IN list",
			text:      "entityId IN (5)",
			wantType:  "entityId",
			wantCount: 1,
			wantVals:  []string{"5"},
		},
		{
			name:      "entityGuid IN list",
			text:      "entity.guid IN ('" + testGUID + "', '" + guid2 + "')",
			wantType:  "entityGuid",
			wantCount: 2,
			wantVals:  []string{testGUID, guid2},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			matches := ScanText(tc.text, "list-loc")
			if len(matches) != tc.wantCount {
				t.Fatalf("got %d matches, want %d", len(matches), tc.wantCount)
			}
			for i, m := range matches {
				if m.IDType != tc.wantType {
					t.Errorf("[%d] IDType = %q, want %q", i, m.IDType, tc.wantType)
				}
				if m.IDValue != tc.wantVals[i] {
					t.Errorf("[%d] IDValue = %q, want %q", i, m.IDValue, tc.wantVals[i])
				}
			}
		})
	}
}

func TestScanText_Deduplication(t *testing.T) {
	text := "appId = 999 AND appId = 999"
	matches := ScanText(text, "loc")
	if len(matches) != 1 {
		t.Errorf("expected deduplication to yield 1 match, got %d", len(matches))
	}
}

func TestScanText_MultipleTypes(t *testing.T) {
	text := "appId = 1 AND hostId = 2"
	matches := ScanText(text, "loc")
	if len(matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(matches))
	}
	types := map[string]bool{}
	for _, m := range matches {
		types[m.IDType] = true
	}
	if !types["appId"] || !types["hostId"] {
		t.Errorf("expected appId and hostId matches, got types: %v", types)
	}
}

func TestScanText_EmptyText(t *testing.T) {
	if got := ScanText("", "loc"); len(got) != 0 {
		t.Errorf("expected no matches on empty text, got %d", len(got))
	}
}

func TestScanText_NoMatch(t *testing.T) {
	text := "SELECT count(*) FROM Transaction WHERE name = 'checkout'"
	if got := ScanText(text, "loc"); len(got) != 0 {
		t.Errorf("expected no matches, got %d", len(got))
	}
}

func TestScanText_GUIDTooShort(t *testing.T) {
	// GUIDs must be 20+ chars; shorter strings should not match.
	text := "entity.guid = 'short'"
	if got := ScanText(text, "loc"); len(got) != 0 {
		t.Errorf("expected no match for short GUID, got %d", len(got))
	}
}

func TestScanText_LocationPassthrough(t *testing.T) {
	matches := ScanText("appId = 1", "widget: Error Rate")
	if len(matches) != 1 {
		t.Fatalf("expected 1 match")
	}
	if matches[0].Location != "widget: Error Rate" {
		t.Errorf("Location = %q, want %q", matches[0].Location, "widget: Error Rate")
	}
}
