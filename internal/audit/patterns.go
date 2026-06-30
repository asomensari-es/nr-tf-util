package audit

import (
	"fmt"
	"regexp"
	"strings"
)

// RawMatch is a single ID reference found by pattern scanning.
type RawMatch struct {
	IDType   string
	IDValue  string
	Location string
}

type pattern struct {
	idType string
	re     *regexp.Regexp
}

// scalarPatterns match single-value ID expressions like "appId = 123".
var scalarPatterns = []pattern{
	{
		idType: "entityGuid",
		// Matches: entity.guid = 'MTIz...' or entityGuid = 'MTIz...'
		re: regexp.MustCompile(`(?i)entity\.?guid\s*=\s*'([A-Za-z0-9+/=]{20,})'`),
	},
	{
		idType: "appId",
		re:     regexp.MustCompile(`(?i)\bappId\s*=\s*(\d+)`),
	},
	{
		idType: "hostId",
		re:     regexp.MustCompile(`(?i)\bhostId\s*=\s*(\d+)`),
	},
	{
		idType: "entityId",
		re:     regexp.MustCompile(`(?i)\bentityId\s*=\s*(\d+)`),
	},
	{
		idType: "monitorId",
		re:     regexp.MustCompile(`(?i)\bmonitorId\s*=\s*'([^']+)'`),
	},
}

// inListPatterns match IN-list expressions like "appId IN (123, 456)".
// Each matched list is split into individual RawMatch values.
var inListPatterns = []pattern{
	{
		idType: "entityGuid",
		re:     regexp.MustCompile(`(?i)entity\.?guid\s+IN\s*\(([^)]+)\)`),
	},
	{
		idType: "appId",
		re:     regexp.MustCompile(`(?i)\bappId\s+IN\s*\(([^)]+)\)`),
	},
	{
		idType: "hostId",
		re:     regexp.MustCompile(`(?i)\bhostId\s+IN\s*\(([^)]+)\)`),
	},
	{
		idType: "entityId",
		re:     regexp.MustCompile(`(?i)\bentityId\s+IN\s*\(([^)]+)\)`),
	},
}

// ScanText applies all ID patterns to text and returns every match tagged with
// the given location label. Duplicate (idType, idValue) pairs within the same
// text are deduplicated.
func ScanText(text, location string) []RawMatch {
	seen := make(map[string]bool)
	var matches []RawMatch

	add := func(idType, idValue string) {
		idValue = strings.Trim(idValue, `'"`)
		if idValue == "" {
			return
		}
		key := fmt.Sprintf("%s:%s", idType, idValue)
		if seen[key] {
			return
		}
		seen[key] = true
		matches = append(matches, RawMatch{IDType: idType, IDValue: idValue, Location: location})
	}

	for _, p := range scalarPatterns {
		for _, sub := range p.re.FindAllStringSubmatch(text, -1) {
			if len(sub) >= 2 {
				add(p.idType, strings.TrimSpace(sub[1]))
			}
		}
	}

	for _, p := range inListPatterns {
		for _, sub := range p.re.FindAllStringSubmatch(text, -1) {
			if len(sub) >= 2 {
				for _, val := range strings.Split(sub[1], ",") {
					add(p.idType, strings.TrimSpace(val))
				}
			}
		}
	}

	return matches
}
