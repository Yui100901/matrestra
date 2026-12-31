package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The provider returns the visible subset in request order. Never send the
// stored project or graph IDs to a reader who has since lost access.
type WorkflowFeed func(context.Context, *sql.Tx, access.Subject, api.NotificationSubscription, bool, int, func(api.NotificationItem)) ([]api.NotificationWorkflowRule, []api.NotificationWorkflowOption, error)

func validWorkflowRules(rules []api.NotificationWorkflowRule) bool {
	if len(rules) > 64 {
		return false
	}
	seen := map[[2]string]bool{}
	for _, r := range rules {
		key := [2]string{r.ProjectID, r.GraphID}
		if r.ProjectID == "" || len(r.ProjectID) > 128 || len(r.GraphID) > 128 || seen[key] ||
			!slices.Contains([]string{"failure", "recovery", "all"}, r.Mode) {
			return false
		}
		seen[key] = true
	}
	return true
}

func (s *Service) workflowInbox(ctx context.Context, tx *sql.Tx, a access.Subject, page *api.NotificationInboxPage, choices bool) error {
	p := page.Subscription
	page.Subscription.Workflows = nil
	if s.Workflows == nil {
		return nil
	}
	for _, name := range []string{"engine", "projects"} {
		if err := s.Bus.Require(ctx, tx, name); err != nil {
			if unavailable(err) {
				return nil
			}
			return err
		}
	}
	items := slices.Clone(page.Items)
	rules, options, err := s.Workflows(ctx, tx, a, p, choices, inboxLimit, func(v api.NotificationItem) {
		if v.Source == "workflows" && severity(v.Level) >= severity(p.Minimum) {
			items = include(items, v)
		}
	})
	if unavailable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	page.Items, page.Subscription.Workflows = items, rules
	page.WorkflowChoices = options
	page.Sources = append(page.Sources, "workflows")
	return nil
}
