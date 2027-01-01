package app

import (
	"context"
	"database/sql"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The provider returns the visible subset in request order. Never send the
// stored project or graph IDs to a reader who has since lost access.
type WorkflowFeed func(context.Context, *sql.Tx, access.Subject, api.NotificationSubscription, bool, int, func(api.NotificationItem)) ([]api.NotificationWorkflowRule, []api.NotificationWorkflowOption, error)

// Resolve only one automatic result in the source module, with its current
// project, grant and revision. No operator, inputs or log content is needed.
type WorkflowTarget func(context.Context, *sql.Tx, access.Subject, string) (api.NotificationItem, string, error)

func (s *Service) WorkflowAlert(ctx context.Context, tx *sql.Tx, space, run, status string) error {
	level := "failure"
	switch status {
	case "success":
		level = "normal"
	case "cancelled":
		level = "warning"
	case "failed", "partial", "timeout", "review":
	default:
		return nil
	}
	return s.alert(ctx, tx, space, run, "workflow", run+"."+status, level, nil)
}

func (s *Service) workflowStamp(ctx context.Context, tx *sql.Tx, a access.Subject, run, source string) (string, error) {
	sub, err := subscription(ctx, tx, a)
	if err != nil {
		return "", err
	}
	if len(sub.Workflows) == 0 {
		return "", access.ErrDenied
	}
	v, stamp, err := s.WorkflowDelivery(ctx, tx, a, run)
	if err != nil {
		return "", err
	}
	// A result awaiting review may have been resolved while the letter
	// was queued. Never send a stale result or silently replace its status.
	status := v.Kind
	if status == "recovered" {
		status = "success"
	}
	if stamp == "" || v.ProjectID == "" || v.GraphID == "" || run+"."+status != source {
		return "", access.ErrDenied
	}
	mode := ""
	for _, rule := range sub.Workflows {
		if rule.ProjectID != v.ProjectID {
			continue
		}
		if rule.GraphID == v.GraphID {
			mode = rule.Mode
			break
		}
		if rule.GraphID == "" {
			mode = rule.Mode
		}
	}
	if mode != "all" && !(mode == "recovery" && v.Kind == "recovered") &&
		!((mode == "failure" || mode == "recovery") && v.Level == "failure") {
		return "", access.ErrDenied
	}
	return stamp + "." + v.Kind + "." + strconv.FormatInt(sub.Revision, 10), nil
}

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
