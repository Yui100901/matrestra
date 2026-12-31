package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Each optional source resolves visibility inside the caller's transaction.
// No event body, authorization decision or destination URL is persisted here.
type InboxFeed func(context.Context, *sql.Tx, access.Subject, api.NotificationSubscription, func(api.NotificationItem)) error

const inboxLimit = 200

func severity(level string) int {
	switch level {
	case "normal":
		return 1
	case "warning":
		return 2
	case "failure":
		return 3
	}
	return 0
}

func subscribed(p api.NotificationSubscription, source string) bool {
	switch source {
	case "connection":
		return p.Connection
	case "mounts":
		return p.Mounts
	case "operations":
		return p.Operations
	case "incidents":
		return p.Incidents
	case "externalJobs":
		return p.ExternalJobs
	}
	return false
}

func subscription(ctx context.Context, tx *sql.Tx, a access.Subject) (api.NotificationSubscription, error) {
	var p api.NotificationSubscription
	var rules string
	err := tx.QueryRowContext(ctx, `SELECT revision,minimum,connection,mounts,operations,incidents,external_jobs,workflows
 FROM notification_subscriptions WHERE space_id=? AND member_id=?`, a.Space, a.Member).
		Scan(&p.Revision, &p.Minimum, &p.Connection, &p.Mounts, &p.Operations, &p.Incidents, &p.ExternalJobs, &rules)
	if errors.Is(err, sql.ErrNoRows) {
		return api.NotificationSubscription{Minimum: "normal", Connection: true, Mounts: true, Operations: true, Incidents: true, ExternalJobs: true}, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(rules), &p.Workflows)
	}
	return p, err
}

func newest(a, b api.NotificationItem) int {
	if order := cmp.Compare(b.At, a.At); order != 0 {
		return order
	}
	return cmp.Compare(b.ID, a.ID)
}

// Bound memory independently of the number of servers and retained samples.
// The opaque key keeps source sequence numbers out of both the UI and receipts.
func include(items []api.NotificationItem, v api.NotificationItem) []api.NotificationItem {
	key := sha256.Sum256([]byte(v.Source + "\x00" + v.Target + "\x00" + v.ID + "\x00" + v.Kind))
	v.ID = hex.EncodeToString(key[:])
	i, found := slices.BinarySearchFunc(items, v, newest)
	if found || i >= inboxLimit {
		return items
	}
	if len(items) == inboxLimit {
		items = items[:inboxLimit-1]
	}
	return slices.Insert(items, i, v)
}

func (s *Service) gather(ctx context.Context, tx *sql.Tx, a access.Subject, page *api.NotificationInboxPage, choices bool) error {
	if err := s.workflowInbox(ctx, tx, a, page, choices); err != nil {
		return err
	}
	p := page.Subscription
	for _, source := range []struct {
		module string
		feed   InboxFeed
		kinds  []string
	}{
		{"ssh", s.Servers, []string{"connection", "mounts"}},
		{"ops", s.Operations, []string{"operations"}},
		{"services", s.Incidents, []string{"incidents"}},
		{"delivery", s.ExternalJobs, []string{"externalJobs"}},
	} {
		if source.feed == nil {
			continue
		}
		if err := s.Bus.Require(ctx, tx, source.module); err != nil {
			if unavailable(err) {
				continue
			}
			return err
		}
		// Commit a feed to the combined view only after all of its checks pass.
		items := slices.Clone(page.Items)
		err := source.feed(ctx, tx, a, p, func(v api.NotificationItem) {
			if slices.Contains(source.kinds, v.Source) && subscribed(p, v.Source) && severity(v.Level) >= severity(p.Minimum) {
				items = include(items, v)
			}
		})
		if unavailable(err) {
			continue
		}
		if err != nil {
			return err
		}
		page.Items = items
		page.Sources = append(page.Sources, source.kinds...)
	}
	if len(page.Items) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT event_key,read_at FROM notification_inbox_reads
 WHERE space_id=? AND member_id=? AND occurred_at>=?`, a.Space, a.Member, page.Items[len(page.Items)-1].At)
	if err != nil {
		return err
	}
	defer rows.Close()
	visible := map[string]*api.NotificationItem{}
	for i := range page.Items {
		visible[page.Items[i].ID] = &page.Items[i]
	}
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return err
		}
		if item := visible[id]; item != nil {
			item.ReadAt = at
		}
	}
	return rows.Err()
}

func matches(v api.NotificationItem, q api.NotificationInboxQuery) bool {
	return (q.Source == "" || q.Source == v.Source) && (q.Level == "" || q.Level == v.Level)
}

func filter(page *api.NotificationInboxPage, q api.NotificationInboxQuery) {
	page.Total = len(page.Items)
	page.Items = slices.DeleteFunc(page.Items, func(v api.NotificationItem) bool {
		if v.ReadAt == 0 {
			page.Unread++
		}
		return !matches(v, q) || q.State == "read" && v.ReadAt == 0 || q.State == "unread" && v.ReadAt != 0
	})
}

func (s *Service) Inbox(ctx context.Context, q api.NotificationInboxQuery) (api.NotificationInboxPage, error) {
	return s.inbox(ctx, "notifications.inbox", q, nil, nil)
}

func (s *Service) ReadNotifications(ctx context.Context, in api.NotificationRead) (api.NotificationInboxPage, error) {
	if len(in.IDs) == 0 || len(in.IDs) > inboxLimit {
		return api.NotificationInboxPage{}, access.ErrInvalid
	}
	return s.inbox(ctx, "notifications.inbox.read", in.Query, in.IDs, nil)
}

func (s *Service) Subscribe(ctx context.Context, in api.NotificationSubscription) (api.NotificationInboxPage, error) {
	if in.Revision < 0 || severity(in.Minimum) == 0 || !validWorkflowRules(in.Workflows) {
		return api.NotificationInboxPage{}, access.ErrInvalid
	}
	return s.inbox(ctx, "notifications.inbox.subscribe", api.NotificationInboxQuery{}, nil, &in)
}

func (s *Service) inbox(ctx context.Context, action string, q api.NotificationInboxQuery, ids []string, change *api.NotificationSubscription) (api.NotificationInboxPage, error) {
	out := api.NotificationInboxPage{Items: []api.NotificationItem{}, Sources: []string{}}
	err := s.Run(ctx, action, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !slices.Contains([]string{"", "connection", "mounts", "operations", "incidents", "externalJobs", "workflows"}, q.Source) ||
			!slices.Contains([]string{"", "read", "unread"}, q.State) || q.Level != "" && severity(q.Level) == 0 {
			return access.ErrInvalid
		}
		p, err := subscription(ctx, tx, a)
		if err != nil {
			return err
		}
		if change != nil {
			if change.Revision != p.Revision {
				return access.ErrConflict
			}
			stored := p.Workflows
			p = *change
			if p.Workflows == nil {
				p.Workflows = stored
			}
			p.Revision++
			rules, err := json.Marshal(p.Workflows)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO notification_subscriptions(space_id,member_id,revision,minimum,connection,mounts,operations,incidents,external_jobs,workflows)
 VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(space_id,member_id) DO UPDATE SET revision=excluded.revision,minimum=excluded.minimum,
 connection=excluded.connection,mounts=excluded.mounts,operations=excluded.operations,incidents=excluded.incidents,external_jobs=excluded.external_jobs,workflows=excluded.workflows`,
				a.Space, a.Member, p.Revision, p.Minimum, p.Connection, p.Mounts, p.Operations, p.Incidents, p.ExternalJobs, string(rules))
			if err != nil {
				return err
			}
		}
		out.Subscription = p
		if err := s.gather(ctx, tx, a, &out, q.WorkflowChoices); err != nil {
			return err
		}
		// The source resolves both scopes even when no matching run exists.
		// A stale or forged choice rolls the whole preference change back.
		if change != nil && change.Workflows != nil && !slices.Equal(change.Workflows, out.Subscription.Workflows) {
			return access.ErrDenied
		}
		if ids != nil {
			if err := s.applyRead(ctx, tx, a, out.Items, q, ids); err != nil {
				return err
			}
		}
		filter(&out, q)
		if ids != nil || change != nil {
			return s.Audit(ctx, tx, a, action, a.Member)
		}
		return nil
	})
	if err != nil {
		return api.NotificationInboxPage{}, err
	}
	return out, nil
}

// Mark only the submitted keys. Concurrent arrivals stay unread. One item
// disappearing or losing access invalidates the complete request.
func (s *Service) applyRead(ctx context.Context, tx *sql.Tx, a access.Subject, items []api.NotificationItem, q api.NotificationInboxQuery, ids []string) error {
	visible := map[string]*api.NotificationItem{}
	for i := range items {
		v := &items[i]
		if matches(*v, q) && (q.State != "read" || v.ReadAt != 0) {
			visible[v.ID] = v
		}
	}
	now := s.Bus.Now().UnixMilli()
	for _, id := range ids {
		v := visible[id]
		if v == nil {
			return access.ErrDenied
		}
		if v.ReadAt == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notification_inbox_reads(space_id,member_id,event_key,occurred_at,read_at)
 VALUES(?,?,?,?,?)`, a.Space, a.Member, id, v.At, now); err != nil {
				return err
			}
			v.ReadAt = now
		}
	}
	return nil
}
