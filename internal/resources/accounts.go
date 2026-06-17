package resources

import "context"

// FetchAccounts returns every New Relic account accessible to the API key
// bound to ng. It uses a single NerdGraph query (accounts are not paginated).
func FetchAccounts(ctx context.Context, ng NerdGrapher) ([]Account, error) {
	const query = `{
  actor {
    accounts {
      id
      name
    }
  }
}`

	var resp struct {
		Actor struct {
			Accounts []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"accounts"`
		} `json:"actor"`
	}

	if err := ng.QueryWithResponseAndContext(ctx, query, nil, &resp); err != nil {
		return nil, err
	}

	accounts := make([]Account, len(resp.Actor.Accounts))
	for i, a := range resp.Actor.Accounts {
		accounts[i] = Account{ID: a.ID, Name: a.Name}
	}
	return accounts, nil
}
