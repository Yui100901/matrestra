package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// OverviewSources keeps optional modules in charge of their own projections.
// Each adapter runs once for the space in the authenticated read transaction.
type OverviewSources struct {
	Inventory     func(context.Context, *sql.Tx, string) ([]api.NodeDetail, error)
	Groups        func(context.Context, *sql.Tx, access.Subject) ([]api.NodeGroup, error)
	Freshness     func(context.Context, *sql.Tx, string, map[string]api.NodeDetail, map[string]api.NodeDetail, map[string]int64, int64) (map[string]string, map[string]int64, error)
	Unread        func(context.Context, *sql.Tx, access.Subject) (map[string]api.DeviceUnread, error)
	ActiveAlerts  func(context.Context, *sql.Tx, string, map[string]api.NodeDetail) (map[string]int, error)
	Subscriptions func(context.Context, *sql.Tx, access.Subject, map[string]api.NodeDetail) (map[string]int, error)
}

type connection struct {
	state, reason, channel, typeID  string
	generation, detached, idleUntil int64
}

func connections(ctx context.Context, tx *sql.Tx, space string) (map[string]connection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.node_id,d.type_id,d.state,d.reason,d.generation,
 coalesce(s.channel,''),coalesce(s.detached_at,0),coalesce(s.idle_until,0)
 FROM device_identities d LEFT JOIN device_sessions s ON s.device_id=d.id AND s.key_version=d.key_version
 AND s.generation=d.generation AND s.ended_at IS NULL WHERE d.space_id=?`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]connection{}
	for rows.Next() {
		var id string
		var c connection
		if err := rows.Scan(&id, &c.typeID, &c.state, &c.reason, &c.generation, &c.channel, &c.detached, &c.idleUntil); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

func (c connection) health(ready bool, now int64) string {
	switch {
	case c.state != "active":
		return ""
	case c.detached != 0 || c.reason == "offline" || c.reason == "disconnect":
		return "disconnected"
	case ready && c.idleUntil > now:
		return "online"
	default:
		return "offline"
	}
}

type overviewScopes map[string]access.Filter

func (p overviewScopes) allows(point string, scope api.Scope) bool {
	return p[point] != nil && p[point](scope)
}

func (s *Service) overviewScopes(ctx context.Context, tx *sql.Tx, rows bool) (overviewScopes, error) {
	p := overviewScopes{}
	points := []string{"identity.read"}
	// This grant only adds a destination to an already-visible row.
	// It cannot admit devices, names or dimensions to the overview.
	if rows {
		points = append(points, "nodes.read", "nodes.manage", "actions.read", "actions.run")
	}
	src := s.OverviewSources
	if src.Freshness != nil {
		points = append(points, "telemetry.read", "telemetry.events")
	}
	if src.Unread != nil {
		points = append(points, "notices.read")
	}
	if src.ActiveAlerts != nil {
		points = append(points, "events.read", "events.subscribe")
	}
	for _, point := range points {
		allow, err := s.ScopeFilter(ctx, tx, point)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable) {
			continue
		}
		if err != nil {
			return nil, err
		}
		p[point] = allow
	}
	if p["identity.read"] == nil && p["telemetry.read"] == nil && p["telemetry.events"] == nil && p["notices.read"] == nil {
		return nil, access.ErrDenied
	}
	return p, nil
}

type overviewTargets struct {
	items                      []api.DeviceOverviewItem
	generations                map[string]int64
	read, events, alerts, subs map[string]api.NodeDetail
}

// overviewItems intersects each source with its own grants before any
// filtering, ordering or pagination based on caller input.
func (s *Service) overviewItems(ctx context.Context, tx *sql.Tx, a access.Subject, p overviewScopes, now int64) ([]api.DeviceOverviewItem, error) {
	src := s.OverviewSources
	all, err := src.Inventory(ctx, tx, a.Space)
	if err != nil {
		return nil, err
	}
	var sessions map[string]connection
	if p["identity.read"] != nil || p["telemetry.read"] != nil || p["telemetry.events"] != nil {
		sessions, err = connections(ctx, tx, a.Space)
		if err != nil {
			return nil, err
		}
	}
	var unread map[string]api.DeviceUnread
	if p["notices.read"] != nil {
		unread, err = src.Unread(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	// Never authorize a dimension using another dimension's grants. In
	// particular, an inbox recipient gets no inventory or device names.
	targets := overviewTargets{
		generations: map[string]int64{}, read: map[string]api.NodeDetail{}, events: map[string]api.NodeDetail{},
		alerts: map[string]api.NodeDetail{}, subs: map[string]api.NodeDetail{},
	}
	ready := map[string]bool{}
	for _, n := range all {
		sc := nodes.Scope(n.Node)
		identity := p.allows("identity.read", sc)
		properties := p.allows("telemetry.read", sc)
		events := p.allows("telemetry.events", sc)
		notices := p.allows("notices.read", sc)
		counts := unread[n.ID]
		c, registered := sessions[n.ID]
		if registered && c.typeID != n.TypeID {
			continue
		}
		device := n.Kind == "device" || len(n.Schema.Properties) > 0 || len(n.Schema.Events) > 0 || identity && registered
		visible := device && (identity || properties || events)
		if !visible && !(notices && counts.Records > 0) {
			continue
		}
		v := api.DeviceOverviewItem{NodeID: n.ID, Events: events, CanReadNode: p.allows("nodes.read", sc)}
		if identity || properties || events {
			v.Name = n.Name
			v.CanReadActions = p.allows("actions.read", sc)
			if n.Kind == "device" && v.CanReadActions && p.allows("actions.run", sc) && v.CanReadNode && p.allows("nodes.manage", sc) {
				v.SelectionRevision = n.Revision
			}
		}
		if identity {
			if !registered {
				c.state = "new"
			}
			if _, ok := ready[c.channel]; !ok && c.channel != "" {
				err := s.Bus.Require(ctx, tx, c.channel)
				if err != nil && !errors.Is(err, work.ErrUnavailable) {
					return nil, err
				}
				ready[c.channel] = err == nil
			}
			v.State, v.Connection = c.state, c.health(ready[c.channel], now)
		}
		if properties {
			targets.read[n.ID] = n
		}
		if events {
			targets.events[n.ID] = n
		}
		if properties || events {
			targets.generations[n.ID] = c.generation
		}
		if (properties || events) && p.allows("events.read", sc) {
			v.CanReadAlarms = true
			if properties {
				targets.alerts[n.ID] = n
			}
			if p.allows("events.subscribe", sc) {
				targets.subs[n.ID] = n
			}
		}
		if notices {
			v.Unread = &counts
		}
		targets.items = append(targets.items, v)
	}

	return src.observe(ctx, tx, a, now, targets)
}

func (src OverviewSources) observe(ctx context.Context, tx *sql.Tx, a access.Subject, now int64, targets overviewTargets) ([]api.DeviceOverviewItem, error) {
	var err error
	var freshness map[string]string
	var reported map[string]int64
	var active, following map[string]int
	if len(targets.read)+len(targets.events) > 0 {
		freshness, reported, err = src.Freshness(ctx, tx, a.Space, targets.read, targets.events, targets.generations, now)
		if err != nil {
			return nil, err
		}
	}
	if len(targets.alerts) > 0 {
		active, err = src.ActiveAlerts(ctx, tx, a.Space, targets.alerts)
		if err != nil {
			return nil, err
		}
	}
	if len(targets.subs) > 0 && src.Subscriptions != nil {
		following, err = src.Subscriptions(ctx, tx, a, targets.subs)
		if err != nil {
			return nil, err
		}
	}
	for i := range targets.items {
		v := &targets.items[i]
		v.Freshness = freshness[v.NodeID]
		if _, ok := targets.generations[v.NodeID]; ok {
			at := reported[v.NodeID]
			v.LastReportedAt = &at
		}
		if _, ok := targets.alerts[v.NodeID]; ok {
			count := active[v.NodeID]
			v.ActiveAlerts = &count
		}
		if _, ok := targets.subs[v.NodeID]; ok && src.Subscriptions != nil {
			count := following[v.NodeID]
			v.Subscriptions = &count
		}
	}
	return targets.items, nil
}

func (s *Service) Overview(ctx context.Context, q api.DeviceOverviewQuery) (api.DeviceOverview, error) {
	out := api.DeviceOverview{Items: []api.DeviceOverviewItem{}}
	err := s.Run(ctx, "identity.overview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		matches, ok := overviewFilters[q.Filter]
		if !ok || q.Offset < 0 || utf8.RuneCountInString(q.Keyword) > 128 ||
			len(q.GroupID) > 128 || len(q.NodeID) > 128 || q.SummaryOnly && (q.NodeID != "" || q.GroupID != "") ||
			q.Connection != "" && q.Connection != "online" && q.Connection != "offline" && q.Connection != "disconnected" {
			return access.ErrInvalid
		}
		p, err := s.overviewScopes(ctx, tx, !q.SummaryOnly)
		if err != nil {
			return err
		}
		if s.OverviewSources.Inventory == nil {
			return work.ErrUnavailable
		}

		out.At = s.Bus.Now().UnixMilli()
		if p["notices.read"] != nil {
			out.Inbox = &api.DeviceInboxTotals{}
		}
		items, err := s.overviewItems(ctx, tx, a, p, out.At)
		if err != nil {
			return err
		}
		var members map[string]bool
		if !q.SummaryOnly && p["nodes.read"] != nil && s.OverviewSources.Groups != nil {
			groups, err := s.OverviewSources.Groups(ctx, tx, a)
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, work.ErrUnavailable) {
				return err
			}
			if err == nil {
				out.Groups, members = overviewGroups(groups, items, q.GroupID)
			}
		}
		if q.GroupID != "" && members == nil {
			return access.ErrDenied
		}
		// Do not use a hidden inventory name even as a sorting key.
		if !q.SummaryOnly {
			slices.SortFunc(items, func(a, b api.DeviceOverviewItem) int {
				return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.NodeID, b.NodeID))
			})
		}
		keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
		for _, v := range items {
			tally(&out, v)
			if members != nil && !members[v.NodeID] || q.NodeID != "" && v.NodeID != q.NodeID ||
				q.Connection != "" && v.Connection != q.Connection || !matches(v) || keyword != "" && !strings.Contains(strings.ToLower(v.Name+" "+v.NodeID), keyword) {
				continue
			}
			out.Matched++
			if q.SummaryOnly || out.Matched <= q.Offset {
				continue
			}
			if len(out.Items) < 30 {
				out.Items = append(out.Items, v)
			} else if out.Next == 0 {
				out.Next = out.Matched - 1
			}
		}
		return nil
	})
	if err != nil {
		return api.DeviceOverview{}, err
	}
	return out, nil
}

// Only groups whose entire membership passes nodes.read reach this point.
// A group used to narrow the list can include other types. Offer whole-group
// planning only when every member is a selectable device at this revision.
func overviewGroups(groups []api.NodeGroup, items []api.DeviceOverviewItem, id string) ([]api.DeviceOverviewGroup, map[string]bool) {
	revisions := make(map[string]int64, len(items))
	for _, v := range items {
		if v.Name != "" {
			revisions[v.NodeID] = v.SelectionRevision
		}
	}
	var result []api.DeviceOverviewGroup
	var members map[string]bool
	for _, g := range groups {
		opt := api.DeviceOverviewGroup{ID: g.ID, Name: g.Name, Revision: g.Revision}
		found := false
		whole := true
		for _, m := range g.Members {
			rev, ok := revisions[m.ID]
			found = found || ok
			whole = whole && ok && rev > 0 && rev == m.Revision
		}
		if !found {
			continue
		}
		if whole {
			opt.Targets = len(g.Members)
		}
		result = append(result, opt)
		if id == g.ID {
			members = make(map[string]bool, len(g.Members))
			for _, m := range g.Members {
				members[m.ID] = true
			}
		}
	}
	return result, members
}
