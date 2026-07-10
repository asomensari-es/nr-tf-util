package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/asomensari-es/nr-tf-util/internal/audit"
)

// nrRESTClient implements audit.LegacyConditionsClient against the
// New Relic REST API v2. The same User API key used for NerdGraph works here.
type nrRESTClient struct {
	httpClient *http.Client
	apiKey     string
	baseURL    string // e.g. "https://api.newrelic.com"
}

func newNRRESTClient(apiKey, baseURL string) *nrRESTClient {
	return &nrRESTClient{
		httpClient: &http.Client{},
		apiKey:     apiKey,
		baseURL:    baseURL,
	}
}

// DeleteLegacyCondition deletes a single non-NRQL condition via the REST API v2.
func (c *nrRESTClient) DeleteLegacyCondition(ctx context.Context, conditionID int) error {
	reqURL := fmt.Sprintf("%s/v2/alerts_conditions/%d.json", c.baseURL, conditionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Api-Key", c.apiKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("REST API returned %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// ListLegacyConditions fetches all non-NRQL conditions for policyID, handling
// REST API v2 page-based pagination internally.
func (c *nrRESTClient) ListLegacyConditions(ctx context.Context, policyID int) ([]audit.LegacyCondition, error) {
	type restPage struct {
		Conditions []audit.LegacyCondition `json:"conditions"`
	}

	var all []audit.LegacyCondition
	for page := 1; ; page++ {
		params := url.Values{
			"policy_id": {fmt.Sprintf("%d", policyID)},
			"page":      {fmt.Sprintf("%d", page)},
		}
		reqURL := c.baseURL + "/v2/alerts_conditions.json?" + params.Encode()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Api-Key", c.apiKey)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnprocessableEntity {
			// Policy not found in REST API — it was created via NerdGraph and has no
			// legacy conditions. Treat as empty rather than an error.
			break
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("REST API returned %d: %s", resp.StatusCode, string(body))
		}

		var pageResp restPage
		if err := json.Unmarshal(body, &pageResp); err != nil {
			return nil, err
		}
		if len(pageResp.Conditions) == 0 {
			break
		}
		all = append(all, pageResp.Conditions...)
	}
	return all, nil
}
