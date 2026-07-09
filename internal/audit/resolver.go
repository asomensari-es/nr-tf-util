package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/asomensari-es/nr-tf-util/internal/ratelimit"
	"github.com/asomensari-es/nr-tf-util/internal/resources"
)

// ResolvedEntity holds the metadata retrieved for a hardcoded ID.
type ResolvedEntity struct {
	Name        string
	EntityType  string
	Domain      string
	AccountID   int
	AccountName string
}

// Resolver resolves hardcoded IDs to entity names via NerdGraph.
// Results are cached so the same ID is only looked up once per Resolver instance.
type Resolver struct {
	ng      resources.NerdGrapher
	limiter *ratelimit.Limiter
	cache   map[string]*ResolvedEntity // "idType:idValue" → entity (nil = unresolvable)
}

// NewResolver creates a Resolver backed by the given NerdGrapher and limiter.
func NewResolver(ng resources.NerdGrapher, limiter *ratelimit.Limiter) *Resolver {
	return &Resolver{
		ng:      ng,
		limiter: limiter,
		cache:   make(map[string]*ResolvedEntity),
	}
}

// ResolveAll fills in EntityName, EntityType, Resolved, and Suggestion on each
// finding. It batches entity GUID lookups (25 per request) and resolves numeric
// IDs via entitySearch. Results are cached across calls.
func (r *Resolver) ResolveAll(ctx context.Context, accountID int, findings []Finding) []Finding {
	// Collect unique IDs not yet in cache.
	type idKey struct{ idType, idValue string }
	needed := make(map[idKey]bool)
	for _, f := range findings {
		k := idKey{f.IDType, f.IDValue}
		if _, cached := r.cache[cacheKey(f.IDType, f.IDValue)]; !cached {
			needed[k] = true
		}
	}

	// Batch-resolve entity GUIDs.
	var guids []string
	for k := range needed {
		if k.idType == "entityGuid" {
			guids = append(guids, k.idValue)
		}
	}
	if len(guids) > 0 {
		resolved := r.resolveGUIDBatch(ctx, guids)
		for guid, entity := range resolved {
			e := entity
			r.cache[cacheKey("entityGuid", guid)] = e
		}
		// Mark any that came back nil as explicitly unresolvable.
		for _, guid := range guids {
			if _, ok := resolved[guid]; !ok {
				r.cache[cacheKey("entityGuid", guid)] = nil
			}
		}
	}

	// Resolve numeric IDs one at a time.
	for k := range needed {
		if k.idType == "entityGuid" {
			continue
		}
		ck := cacheKey(k.idType, k.idValue)
		if _, cached := r.cache[ck]; cached {
			continue
		}
		entity := r.resolveNumericID(ctx, accountID, k.idType, k.idValue)
		r.cache[ck] = entity
	}

	// Apply cache to findings and generate suggestions.
	result := make([]Finding, len(findings))
	copy(result, findings)
	for i := range result {
		entity := r.cache[cacheKey(result[i].IDType, result[i].IDValue)]
		if entity != nil {
			result[i].EntityName = entity.Name
			result[i].EntityType = entity.EntityType
			result[i].Resolved = true
		}
		result[i].Suggestion = suggest(result[i])
	}
	return result
}

func cacheKey(idType, idValue string) string {
	return idType + ":" + idValue
}

const guidBatchSize = 25

// resolveGUIDBatch resolves multiple entity GUIDs in a single NerdGraph request
// using GraphQL field aliases. Returns a map of GUID → entity (missing entries
// were not found or returned an error).
func (r *Resolver) resolveGUIDBatch(ctx context.Context, guids []string) map[string]*ResolvedEntity {
	result := make(map[string]*ResolvedEntity)

	for start := 0; start < len(guids); start += guidBatchSize {
		end := start + guidBatchSize
		if end > len(guids) {
			end = len(guids)
		}
		batch := guids[start:end]

		if err := r.limiter.Wait(ctx); err != nil {
			break
		}

		// Build a query with one aliased field per GUID:
		//   e0: entity(guid: "...") { name entityType domain account { id name } }
		var sb strings.Builder
		sb.WriteString("{\n  actor {\n")
		for i, guid := range batch {
			fmt.Fprintf(&sb, "    e%d: entity(guid: %q) { name entityType domain account { id name } }\n", i, guid)
		}
		sb.WriteString("  }\n}")

		var resp struct {
			Actor map[string]json.RawMessage `json:"actor"`
		}
		if err := r.ng.QueryWithResponseAndContext(ctx, sb.String(), nil, &resp); err != nil {
			continue
		}

		for i, guid := range batch {
			raw, ok := resp.Actor[fmt.Sprintf("e%d", i)]
			if !ok || string(raw) == "null" {
				continue
			}
			var e struct {
				Name       string `json:"name"`
				EntityType string `json:"entityType"`
				Domain     string `json:"domain"`
				Account    struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"account"`
			}
			if err := json.Unmarshal(raw, &e); err != nil || e.Name == "" {
				continue
			}
			entity := &ResolvedEntity{
				Name:        e.Name,
				EntityType:  e.EntityType,
				Domain:      e.Domain,
				AccountID:   e.Account.ID,
				AccountName: e.Account.Name,
			}
			result[guid] = entity
		}
	}
	return result
}

// resolveNumericID looks up a numeric ID (appId, hostId, entityId, monitorId)
// via entitySearch. Returns nil if the entity cannot be found.
func (r *Resolver) resolveNumericID(ctx context.Context, accountID int, idType, idValue string) *ResolvedEntity {
	var searchQuery string
	switch idType {
	case "appId":
		searchQuery = fmt.Sprintf("domain = 'APM' AND type = 'APPLICATION' AND accountId = %d AND id = '%s'", accountID, idValue)
	case "hostId":
		searchQuery = fmt.Sprintf("domain = 'INFRA' AND type = 'HOST' AND accountId = %d AND id = '%s'", accountID, idValue)
	case "entityId":
		searchQuery = fmt.Sprintf("accountId = %d AND id = '%s'", accountID, idValue)
	case "monitorId":
		searchQuery = fmt.Sprintf("domain = 'SYNTH' AND type = 'MONITOR' AND accountId = %d AND id = '%s'", accountID, idValue)
	default:
		return nil
	}

	const query = `
query($searchQuery: String!) {
  actor {
    entitySearch(query: $searchQuery) {
      results {
        entities {
          name
          entityType
          domain
          account { id name }
        }
      }
    }
  }
}`
	var resp struct {
		Actor struct {
			EntitySearch struct {
				Results struct {
					Entities []struct {
						Name       string `json:"name"`
						EntityType string `json:"entityType"`
						Domain     string `json:"domain"`
						Account    struct {
							ID   int    `json:"id"`
							Name string `json:"name"`
						} `json:"account"`
					} `json:"entities"`
				} `json:"results"`
			} `json:"entitySearch"`
		} `json:"actor"`
	}

	if err := r.limiter.Wait(ctx); err != nil {
		return nil
	}
	if err := r.ng.QueryWithResponseAndContext(ctx, query, map[string]interface{}{"searchQuery": searchQuery}, &resp); err != nil {
		return nil
	}

	entities := resp.Actor.EntitySearch.Results.Entities
	if len(entities) == 0 {
		return nil
	}
	e := entities[0]
	return &ResolvedEntity{
		Name:        e.Name,
		EntityType:  e.EntityType,
		Domain:      e.Domain,
		AccountID:   e.Account.ID,
		AccountName: e.Account.Name,
	}
}

// suggest returns a migration recommendation for a finding based on its ID type
// and whether it was successfully resolved to a live entity.
func suggest(f Finding) string {
	switch f.IDType {
	case "appId":
		if f.Resolved {
			return fmt.Sprintf("Replace with: appName = '%s'", f.EntityName)
		}
		return "Could not resolve appId — entity may have been deleted or is inaccessible"
	case "hostId":
		if f.Resolved {
			return fmt.Sprintf("Replace with: hostname = '%s'", f.EntityName)
		}
		return "Could not resolve hostId — entity may have been deleted or is inaccessible"
	case "entityGuid":
		if f.Resolved {
			return fmt.Sprintf("GUID is account-specific; after migration find '%s' by name to get the new GUID", f.EntityName)
		}
		return "GUID is account-specific and could not be resolved — entity may have been deleted"
	case "entityId":
		if f.Resolved {
			return fmt.Sprintf("Numeric ID is account-specific; after migration reference '%s' by name", f.EntityName)
		}
		return "Numeric ID unresolved — verify the entity still exists"
	case "monitorId":
		if f.Resolved {
			return fmt.Sprintf("Monitor ID changes on migration; after re-import reference '%s' by name", f.EntityName)
		}
		return "Monitor ID unresolved — monitor may have been deleted or is in another account"
	}
	return f.Suggestion // preserve pre-set suggestion for config findings (empty IDType)
}
