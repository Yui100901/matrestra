package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const pageSize = 50

func read(row interface{ Scan(...any) error }, now int64) (api.Reading, error) {
	var r api.Reading
	err := row.Scan(&r.ID, &r.Cursor, &r.TypeID, &r.Capability, &r.Key, &r.Kind, &r.ValueJSON, &r.SampledAt, &r.ReceivedAt, &r.FreshUntil, &r.Quality, &r.Generation, &r.Sequence, &r.Disposition, &r.Reason)
	r.Stale = r.FreshUntil <= now
	return r, err
}

// Latest is an internal lookup. Callers must first resolve and authorize the
// live node. Retained and untrusted reports never participate in this index.
func Latest(ctx context.Context, tx *sql.Tx, space string, n api.Node, kind, key string, now int64) (*api.Reading, error) {
	row := tx.QueryRowContext(ctx, `SELECT id,seq,type_id,capability,field,kind,value_json,sampled_at,received_at,fresh_until,quality,generation,sequence,disposition,reason
 FROM telemetry_records WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND kind=? AND field=? AND disposition<>'history' ORDER BY seq DESC LIMIT 1`, space, n.ID, n.TypeID, n.Version, kind, key)
	r, err := read(row, now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CurrentProperty scopes the display value to the authorized node's current
// connection. Latest still provides ingestion ordering across reconnects.
func CurrentProperty(ctx context.Context, tx *sql.Tx, space string, n api.Node, key string, generation, now int64) (*api.Reading, error) {
	r, _, err := sessionProperty(ctx, tx, space, n, key, generation, now)
	return r, err
}

// Distinguish a reconnect from a device that has never reported, without
// exposing any values, timestamps or identifiers from earlier sessions.
func sessionProperty(ctx context.Context, tx *sql.Tx, space string, n api.Node, key string, generation, now int64) (*api.Reading, bool, error) {
	if generation <= 0 {
		return nil, false, nil
	}
	r, err := Latest(ctx, tx, space, n, "property", key, now)
	if err != nil || r == nil {
		return nil, false, err
	}
	if r.Generation != generation {
		return nil, true, nil
	}
	return r, false, nil
}

func (s *Service) authorized(ctx context.Context, tx *sql.Tx, a access.Subject, id, point string) (api.NodeDetail, error) {
	n, err := s.Resolve(ctx, tx, a.Space, id)
	if err != nil {
		return api.NodeDetail{}, err
	}
	if err = s.Demand(ctx, tx, point, nodes.Scope(n.Node)); err != nil {
		return api.NodeDetail{}, err
	}
	return n, nil
}

// Return only nodes whose telemetry this member can see. No endpoint or
// inventory administration permissions are implied.
func (s *Service) Nodes(ctx context.Context) ([]api.Node, error) {
	out := []api.Node{}
	err := s.LocalRead(ctx, "telemetry.nodes", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var filters []access.Filter
		for _, point := range []string{"telemetry.read", "telemetry.events"} {
			filter, err := s.ScopeFilter(ctx, tx, point)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			filters = append(filters, filter)
		}
		if len(filters) == 0 {
			return access.ErrDenied
		}
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		for _, n := range list {
			scope := nodes.Scope(n)
			if n.Retired {
				continue
			}
			for _, filter := range filters {
				if filter(scope) {
					out = append(out, n)
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Properties(ctx context.Context, in api.NodeRef) (api.PropertyView, error) {
	var out api.PropertyView
	err := s.LocalRead(ctx, "telemetry.properties", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := s.authorized(ctx, tx, a, in.ID, "telemetry.read")
		if err != nil {
			return err
		}
		generation, err := s.Generation(ctx, tx, a.Space, n.Node)
		if err != nil {
			return err
		}
		out = api.PropertyView{Node: n.Node, Properties: []api.PropertyState{}}
		now := s.Bus.Now().UnixMilli()
		var prior, current bool
		for _, field := range n.Schema.Properties {
			actual, previous, err := sessionProperty(ctx, tx, a.Space, n.Node, field.Key, generation, now)
			if err != nil {
				return err
			}
			prior = prior || previous
			current = current || actual != nil
			target, err := desired(ctx, tx, a.Space, n.Node, field.Key, actual)
			if err != nil {
				return err
			}
			out.Properties = append(out.Properties, api.PropertyState{Field: field, Actual: actual, Desired: target})
		}
		out.WaitingForReport = prior && !current
		return nil
	})
	if err != nil {
		return api.PropertyView{}, err
	}
	return out, nil
}

func (s *Service) History(ctx context.Context, in api.ObservationsQuery) (api.ObservationPage, error) {
	return s.history(ctx, in, "property", "telemetry.history")
}
func (s *Service) Events(ctx context.Context, in api.ObservationsQuery) (api.ObservationPage, error) {
	return s.history(ctx, in, "event", "telemetry.events")
}
func (s *Service) history(ctx context.Context, in api.ObservationsQuery, kind, point string) (api.ObservationPage, error) {
	out := api.ObservationPage{Items: []api.Reading{}}
	err := s.Run(ctx, point, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorized(ctx, tx, a, in.NodeID, point); err != nil {
			return err
		}
		if in.Before < 0 || len(in.Key) > 48 {
			return access.ErrInvalid
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,seq,type_id,capability,field,kind,value_json,sampled_at,received_at,fresh_until,quality,generation,sequence,disposition,reason
 FROM telemetry_records WHERE space_id=? AND node_id=? AND kind=? AND (?='' OR field=?) AND (?=0 OR seq<?) ORDER BY seq DESC LIMIT ?`, a.Space, in.NodeID, kind, in.Key, in.Key, in.Before, in.Before, pageSize+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		now := s.Bus.Now().UnixMilli()
		for rows.Next() {
			if len(out.Items) == pageSize {
				out.Next = out.Items[pageSize-1].Cursor
				break
			}
			r, err := read(rows, now)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, r)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ObservationPage{}, err
	}
	return out, nil
}
