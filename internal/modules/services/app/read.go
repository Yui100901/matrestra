package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/domain"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type Collector struct {
	Revision func(context.Context, *sql.Tx, access.Subject, string) (int64, error)
	Collect  func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation
}
type Service struct {
	ServerMuted func(context.Context, *sql.Tx, string, api.ServiceRef, api.ServiceAddress, int64) bool
	access.Runtime
	Index    func(context.Context, *sql.Tx, string, api.Resource) error
	Direct   probe.HTTP
	Optional map[string]Collector
	Notify   func(context.Context, *sql.Tx, string, string, api.ServiceEvent) error
}

func object(v api.ServicePolicy) api.Object {
	return api.Object{ID: v.ID, Revision: v.Revision, Scope: contract.Scope(v.ID)}
}
func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,revision,name FROM service_records WHERE space_id=? ORDER BY id", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []module.Target{}
	for rows.Next() {
		var v api.ServicePolicy
		if err := rows.Scan(&v.ID, &v.Revision, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, module.Target{Space: space, Object: object(v), DisplayName: v.Name})
	}
	return out, rows.Err()
}

type record struct {
	policy     api.ServicePolicy
	actor      access.Subject
	job        string
	generation int64
}

func get(ctx context.Context, tx *sql.Tx, space, id string) (record, error) {
	var r record
	var p, a []byte
	err := tx.QueryRowContext(ctx, "SELECT policy,actor,job,generation FROM service_records WHERE space_id=? AND id=?", space, id).Scan(&p, &a, &r.job, &r.generation)
	if errors.Is(err, sql.ErrNoRows) {
		return r, access.ErrDenied
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(p, &r.policy); err != nil {
		return r, err
	}
	if err = json.Unmarshal(a, &r.actor); err != nil {
		return r, err
	}
	if r.policy.ID != id || r.actor.Space != space {
		return record{}, access.ErrDenied
	}
	return r, nil
}

// Directory health reflects each current address's last observation. An
// incident may still be below threshold or muted during maintenance, so
// counting alerts alone is not enough. A newly added address is pending.
func health(total int, observations []api.ServiceObservation) (string, int64) {
	var last int64
	failed, offline, unavailable := false, false, false
	for _, v := range observations {
		last = max(last, v.At)
		switch {
		case v.Quality == "unavailable":
			unavailable = true
		case v.Cause == "unreachable":
			offline = true
		case v.Quality != "good" || v.Cause != "":
			failed = true
		}
	}
	switch {
	case offline:
		return "offline", last
	case failed:
		return "unhealthy", last
	case unavailable:
		return "unavailable", last
	case len(observations) < total || total == 0:
		return "pending", last
	default:
		return "healthy", last
	}
}

// Only publish the location label and measured data in the directory.
// Network addresses and server identifiers stay in the selected detail.
func locations(addresses []api.ServiceAddress, latest []api.ServiceObservation) []api.ServiceAddressSummary {
	out := make([]api.ServiceAddressSummary, len(addresses))
	for i, a := range addresses {
		row := api.ServiceAddressSummary{ID: a.ID, Label: a.Label, Source: a.Source, Health: "pending"}
		for j, sample := range latest {
			if sample.Target == a.ID {
				row.Health, _ = health(1, latest[j:j+1])
				row.Latest = &latest[j]
				break
			}
		}
		out[i] = row
	}
	return out
}

func (s *Service) List(ctx context.Context) (api.ServicesPage, error) {
	return s.list(ctx, nil)
}

// Matches resolves only caller-supplied URLs. Batch matches report the
// position in this request without returning monitor URLs to the browser.
func (s *Service) Matches(ctx context.Context, input api.ServiceAddressFilter) (api.ServicesPage, error) {
	batch := input.Target == ""
	if batch && len(input.Targets) == 0 || !batch && len(input.Targets) > 0 || len(input.Targets) > 128 {
		return api.ServicesPage{}, access.ErrInvalid
	}
	if !batch {
		input.Targets = []string{input.Target}
	}
	targets := make(map[string]*int, len(input.Targets))
	for i, target := range input.Targets {
		if _, duplicate := targets[target]; duplicate || !domain.ValidURL(target, "http") && !domain.ValidURL(target, "https") {
			return api.ServicesPage{}, access.ErrInvalid
		}
		targets[target] = nil
		if batch {
			targets[target] = &i
		}
	}
	return s.list(ctx, targets)
}

func (s *Service) list(ctx context.Context, targets map[string]*int) (api.ServicesPage, error) {
	out := api.ServicesPage{Items: []api.ServiceSummary{}, Sources: []string{"http", "https"}}
	err := s.LocalRead(ctx, "services.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "services.read")
		if err != nil {
			return err
		}
		canManage, err := s.ScopeFilter(ctx, tx, "services.manage")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		canProbe, err := s.ScopeFilter(ctx, tx, "services.probe")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		for id := range s.Optional {
			if s.Bus.Require(ctx, tx, id) == nil {
				out.Sources = append(out.Sources, id)
			}
		}
		slices.Sort(out.Sources)
		return visitDirectory(ctx, tx, a.Space, allow, targets, func(v api.ServicePolicy, current []api.ServiceObservation, summary api.ServiceSummary) {
			summary.Health, summary.LastAt = health(len(v.Addresses), current)
			summary.Locations = locations(v.Addresses, current)
			for i, address := range v.Addresses {
				summary.Locations[i].MatchIndex = targets[address.Target]
			}
			summary.IntervalSeconds = v.IntervalSeconds
			summary.CanProbe = canProbe != nil && canProbe(contract.Scope(v.ID))
			summary.CanManage = canManage != nil && canManage(contract.Scope(v.ID))
			summary.ID, summary.Name, summary.Owner = v.ID, v.Name, v.Owner
			summary.Addresses, summary.Revision, summary.Enabled = len(v.Addresses), v.Revision, v.Enabled
			out.Items = append(out.Items, summary)
		})
	})
	if err != nil {
		return api.ServicesPage{}, err
	}
	return out, nil
}

func history[T any](rows *sql.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		var raw []byte
		var v T
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func (s *Service) Detail(ctx context.Context, in api.ServiceRef) (api.ServiceDetail, error) {
	out := api.ServiceDetail{Latest: []api.ServiceObservation{}}
	err := s.LocalRead(ctx, "services.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		sc := contract.Scope(in.ID)
		if err := s.Demand(ctx, tx, "services.read", sc); err != nil {
			return err
		}
		r, err := get(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.Policy = r.policy
		out.CanManage = s.Demand(ctx, tx, "services.manage", sc) == nil
		out.CanProbe = s.Demand(ctx, tx, "services.probe", sc) == nil
		out.History, err = history[api.ServiceObservation](tx.QueryContext(ctx, "SELECT sample FROM service_observations WHERE space_id=? AND service_id=? ORDER BY seq DESC LIMIT 120", a.Space, in.ID))
		if err != nil {
			return err
		}
		// A frequently rechecked location can fill the whole history window.
		// Look up each current location's last retained observation separately.
		latest, err := history[api.ServiceObservation](tx.QueryContext(ctx, `SELECT sample FROM service_observations
 WHERE seq IN (SELECT max(seq) FROM service_observations WHERE space_id=? AND service_id=? GROUP BY target)`, a.Space, in.ID))
		if err != nil {
			return err
		}
		for _, location := range locations(out.Policy.Addresses, latest) {
			if location.Latest != nil {
				out.Latest = append(out.Latest, *location.Latest)
			}
		}
		out.Incidents, err = history[api.ServiceIncident](tx.QueryContext(ctx, "SELECT incident FROM service_incidents WHERE space_id=? AND service_id=? ORDER BY (closed_at=0) DESC,seq DESC LIMIT 60", a.Space, in.ID))
		if err != nil {
			return err
		}
		out.Events, err = history[api.ServiceEvent](tx.QueryContext(ctx, "SELECT event FROM service_events WHERE space_id=? AND service_id=? ORDER BY seq DESC LIMIT 120", a.Space, in.ID))
		return err
	})
	if err != nil {
		return api.ServiceDetail{}, err
	}
	return out, nil
}

func visitDirectory(ctx context.Context, tx *sql.Tx, space string, allow access.Filter, targets map[string]*int, visit func(api.ServicePolicy, []api.ServiceObservation, api.ServiceSummary)) error {
	rows, err := tx.QueryContext(ctx, `SELECT s.id,s.policy,
  (SELECT count(*) FROM service_incidents i WHERE i.space_id=s.space_id AND i.service_id=s.id AND i.closed_at=0 AND json_extract(i.incident,'$.state') IN ('open','muted')),
  (SELECT json_group_array(json(CAST(o.sample AS TEXT))) FROM service_observations o
   WHERE o.seq IN (
    SELECT max(r.seq) FROM service_observations r
    WHERE r.space_id=s.space_id AND r.service_id=s.id GROUP BY r.target))
  FROM service_records s WHERE s.space_id=? ORDER BY s.name,s.id`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw, samples []byte
		var summary api.ServiceSummary
		if err := rows.Scan(&id, &raw, &summary.Alerts, &samples); err != nil {
			return err
		}
		if !allow(contract.Scope(id)) {
			continue
		}
		var v api.ServicePolicy
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		if id != v.ID {
			continue
		}
		if targets != nil {
			v.Addresses = slices.DeleteFunc(v.Addresses, func(addr api.ServiceAddress) bool {
				_, match := targets[addr.Target]
				return (addr.Source != "http" && addr.Source != "https") || !match
			})
			if len(v.Addresses) == 0 {
				continue
			}
		}
		var latest []api.ServiceObservation
		if err := json.Unmarshal(samples, &latest); err != nil {
			return err
		}
		// Keep prior addresses in history but exclude them from the current
		// health and time. IDs are immutable for an address and never reused.
		current := slices.DeleteFunc(latest, func(o api.ServiceObservation) bool {
			return !slices.ContainsFunc(v.Addresses, func(addr api.ServiceAddress) bool { return addr.ID == o.Target })
		})
		visit(v, current, summary)
	}
	return rows.Err()
}

// UnhealthyAddresses is an in-transaction lookup for project cards. Only
// exact, currently configured HTTP targets from readable monitors can match.
// Missing observations, stale addresses and other sources stay out.
func (s *Service) UnhealthyAddresses(ctx context.Context, tx *sql.Tx, a access.Subject) (func(string) bool, error) {
	if s.Bus.Require(ctx, tx, "services") != nil {
		return nil, nil
	}
	allow, err := s.ScopeFilter(ctx, tx, "services.read")
	if errors.Is(err, access.ErrDenied) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	failed := map[string]bool{}
	err = visitDirectory(ctx, tx, a.Space, allow, nil, func(v api.ServicePolicy, current []api.ServiceObservation, _ api.ServiceSummary) {
		for i, row := range locations(v.Addresses, current) {
			switch row.Health {
			case "unhealthy", "unavailable", "offline":
				if row.Source == "http" || row.Source == "https" {
					failed[v.Addresses[i].Target] = true
				}
			}
		}
	})
	if err != nil || len(failed) == 0 {
		return nil, err
	}
	return func(address string) bool { return failed[address] }, nil
}
