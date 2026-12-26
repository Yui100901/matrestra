package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type Collector struct {
	Revision func(context.Context, *sql.Tx, access.Subject, string) (int64, error)
	Collect  func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation
}
type Service struct {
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

func (s *Service) List(ctx context.Context) (api.ServicesPage, error) {
	out := api.ServicesPage{Items: []api.ServiceSummary{}, Sources: []string{"http", "https"}}
	err := s.Run(ctx, "services.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "services.read")
		if err != nil {
			return err
		}
		for id := range s.Optional {
			if s.Bus.Require(ctx, tx, id) == nil {
				out.Sources = append(out.Sources, id)
			}
		}
		slices.Sort(out.Sources)
		rows, err := tx.QueryContext(ctx, `SELECT s.policy,
  (SELECT count(*) FROM service_incidents i WHERE i.space_id=s.space_id AND i.service_id=s.id AND i.closed_at=0 AND json_extract(i.incident,'$.state') IN ('open','muted')),
  COALESCE((SELECT max(o.at) FROM service_observations o WHERE o.space_id=s.space_id AND o.service_id=s.id),0)
  FROM service_records s WHERE s.space_id=? ORDER BY s.name,s.id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var summary api.ServiceSummary
			if err := rows.Scan(&raw, &summary.Alerts, &summary.LastAt); err != nil {
				return err
			}
			var v api.ServicePolicy
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if !allow(contract.Scope(v.ID)) {
				continue
			}
			summary.ID, summary.Name, summary.Owner = v.ID, v.Name, v.Owner
			summary.Addresses, summary.Revision, summary.Enabled = len(v.Addresses), v.Revision, v.Enabled
			out.Items = append(out.Items, summary)
		}
		return rows.Err()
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
	err := s.Run(ctx, "services.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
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
		for _, addr := range out.Policy.Addresses {
			for _, o := range out.History {
				if o.Target == addr.ID {
					out.Latest = append(out.Latest, o)
					break
				}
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
