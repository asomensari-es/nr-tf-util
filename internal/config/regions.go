// Package config holds static configuration shared across the scanner,
// primarily the mapping of region identifiers to their API endpoints and
// Terraform provider settings.
package config

import "strings"

// Region describes one New Relic deployment region: where to send API
// requests and how to configure the Terraform provider for that region.
type Region struct {
	// Name is the canonical display label (e.g. "US", "EU", "FedRAMP", "JP").
	Name string

	// NerdGraphURL is the GraphQL endpoint the scanner will query.
	NerdGraphURL string

	// RESTURL is the base URL for the New Relic REST API v2 (no trailing slash,
	// no path). Used to query legacy alert conditions that are not accessible
	// via NerdGraph.
	RESTURL string

	// ClientRegion is the value passed to newrelic.ConfigRegion() when
	// building the New Relic SDK client.
	ClientRegion string

	// NerdGraphOverride, when non-empty, must be passed to
	// newrelic.ConfigNerdGraphBaseURL() in addition to ClientRegion.
	// Used for FedRAMP which shares the "US" client region but routes to a
	// separate, FedRAMP-compliant endpoint.
	NerdGraphOverride string
}

// regions is the authoritative set of supported New Relic regions.
// Keys are stored upper-cased for case-insensitive lookup.
var regions = map[string]Region{
	"US": {
		Name:         "US",
		NerdGraphURL: "https://api.newrelic.com/graphql",
		RESTURL:      "https://api.newrelic.com",
		ClientRegion: "US",
	},
	"EU": {
		Name:         "EU",
		NerdGraphURL: "https://api.eu.newrelic.com/graphql",
		RESTURL:      "https://api.eu.newrelic.com",
		ClientRegion: "EU",
	},
	// FedRAMP uses the US client region but a dedicated, FedRAMP-compliant
	// NerdGraph endpoint. The generated provider.tf will include
	// nerdgraph_api_url to match.
	"FEDRAMP": {
		Name:              "FedRAMP",
		NerdGraphURL:      "https://gov-api.newrelic.com/graphql",
		RESTURL:           "https://gov-api.newrelic.com",
		ClientRegion:      "US",
		NerdGraphOverride: "https://gov-api.newrelic.com/graphql",
	},
	// JP — New Relic Japanese datacenter.
	"JP": {
		Name:         "JP",
		NerdGraphURL: "https://api.jp.newrelic.com/graphql",
		RESTURL:      "https://api.jp.newrelic.com",
		ClientRegion: "JP",
	},
}

// Lookup returns the Region for the given name (case-insensitive).
// Returns false if the name is not recognised.
func Lookup(name string) (Region, bool) {
	r, ok := regions[strings.ToUpper(name)]
	return r, ok
}

// ValidNames returns all recognised region identifiers, for use in error
// messages and flag documentation.
func ValidNames() []string {
	names := make([]string, 0, len(regions))
	for k := range regions {
		names = append(names, k)
	}
	return names
}
