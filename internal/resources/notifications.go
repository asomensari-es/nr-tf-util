package resources

import (
	"context"
	"fmt"
)

// ── Notification destinations ─────────────────────────────────────────────────

type notificationDestinationsFetcher struct{}

func (f *notificationDestinationsFetcher) Name() string       { return "notification_destinations" }
func (f *notificationDestinationsFetcher) OutputFile() string { return "notification_destinations" }

func (f *notificationDestinationsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      aiNotifications {
        destinations(cursor: $cursor) {
          entities { id name }
          nextCursor
        }
      }
    }
  }
}`

	type page struct {
		Actor struct {
			Account struct {
				AiNotifications struct {
					Destinations struct {
						Entities []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"entities"`
						NextCursor string `json:"nextCursor"`
					} `json:"destinations"`
				} `json:"aiNotifications"`
			} `json:"account"`
		} `json:"actor"`
	}

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp page
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, d := range resp.Actor.Account.AiNotifications.Destinations.Entities {
			results = append(results, Resource{
				TFType:   "newrelic_notification_destination",
				TFName:   slugify(d.Name, seen),
				ImportID: fmt.Sprintf("%d:%s", accountID, d.ID),
				Comment:  d.Name,
			})
		}
		return resp.Actor.Account.AiNotifications.Destinations.NextCursor, nil
	})

	return results, err
}

// ── Notification channels ─────────────────────────────────────────────────────

type notificationChannelsFetcher struct{}

func (f *notificationChannelsFetcher) Name() string       { return "notification_channels" }
func (f *notificationChannelsFetcher) OutputFile() string { return "notification_channels" }

func (f *notificationChannelsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      aiNotifications {
        channels(cursor: $cursor) {
          entities { id name }
          nextCursor
        }
      }
    }
  }
}`

	type page struct {
		Actor struct {
			Account struct {
				AiNotifications struct {
					Channels struct {
						Entities []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"entities"`
						NextCursor string `json:"nextCursor"`
					} `json:"channels"`
				} `json:"aiNotifications"`
			} `json:"account"`
		} `json:"actor"`
	}

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp page
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, c := range resp.Actor.Account.AiNotifications.Channels.Entities {
			results = append(results, Resource{
				TFType:   "newrelic_notification_channel",
				TFName:   slugify(c.Name, seen),
				ImportID: fmt.Sprintf("%d:%s", accountID, c.ID),
				Comment:  c.Name,
			})
		}
		return resp.Actor.Account.AiNotifications.Channels.NextCursor, nil
	})

	return results, err
}

// ── Workflows ─────────────────────────────────────────────────────────────────

type workflowsFetcher struct{}

func (f *workflowsFetcher) Name() string       { return "workflows" }
func (f *workflowsFetcher) OutputFile() string { return "workflows" }

func (f *workflowsFetcher) Fetch(ctx context.Context, ng NerdGrapher, accountID int) ([]Resource, error) {
	const query = `
query($accountId: Int!, $cursor: String) {
  actor {
    account(id: $accountId) {
      aiWorkflows {
        workflows(cursor: $cursor) {
          entities { id name }
          nextCursor
        }
      }
    }
  }
}`

	type page struct {
		Actor struct {
			Account struct {
				AiWorkflows struct {
					Workflows struct {
						Entities []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"entities"`
						NextCursor string `json:"nextCursor"`
					} `json:"workflows"`
				} `json:"aiWorkflows"`
			} `json:"account"`
		} `json:"actor"`
	}

	var results []Resource
	seen := make(map[string]bool)

	err := paginate(ctx, func(cursor string) (string, error) {
		var resp page
		vars := map[string]interface{}{"accountId": accountID, "cursor": cursor}
		if err := ng.QueryWithResponseAndContext(ctx, query, vars, &resp); err != nil {
			return "", err
		}
		for _, w := range resp.Actor.Account.AiWorkflows.Workflows.Entities {
			results = append(results, Resource{
				TFType:   "newrelic_workflow",
				TFName:   slugify(w.Name, seen),
				ImportID: fmt.Sprintf("%d:%s", accountID, w.ID),
				Comment:  w.Name,
			})
		}
		return resp.Actor.Account.AiWorkflows.Workflows.NextCursor, nil
	})

	return results, err
}
