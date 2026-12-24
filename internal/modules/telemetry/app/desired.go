package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sameValue(a, b string) bool {
	var x, y any
	// Both values passed the scalar schema validator, including the integer precision limit.
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}
func desired(ctx context.Context, tx *sql.Tx, space string, n api.Node, key string, actual *api.Reading) (*api.DesiredValue, error) {
	var d api.DesiredValue
	var after int64
	err := tx.QueryRowContext(ctx, `SELECT revision,value_json,requested_at,after_seq FROM telemetry_desired
 WHERE space_id=? AND node_id=? AND type_id=? AND capability=? AND field=?`, space, n.ID, n.TypeID, n.Version, key).Scan(&d.Revision, &d.ValueJSON, &d.RequestedAt, &after)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Confirmed = actual != nil && !actual.Stale && actual.Cursor > after && actual.SampledAt >= d.RequestedAt && sameValue(d.ValueJSON, actual.ValueJSON)
	return &d, nil
}

// Desire records an expectation. It has no path to a device command and
// cannot rewrite or refresh the observation it will eventually be compared to.
func (s *Service) Desire(ctx context.Context, in api.Desire) (api.DesiredValue, error) {
	var out api.DesiredValue
	err := s.Run(ctx, "telemetry.desire", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := s.authorized(ctx, tx, a, in.NodeID, "telemetry.desire")
		if err != nil {
			return err
		}
		if n.Revision != in.NodeRevision {
			return access.ErrConflict
		}
		if _, _, ok := s.Policy(n.Schema, "property", in.Key, []byte(in.ValueJSON)); !ok || len(in.ValueJSON) > 16<<10 {
			return access.ErrInvalid
		}
		current, err := desired(ctx, tx, a.Space, n.Node, in.Key, nil)
		if err != nil {
			return err
		}
		if current == nil && in.Revision != 0 || current != nil && current.Revision != in.Revision {
			return access.ErrConflict
		}
		now := s.Bus.Now().UnixMilli()
		actual, err := Latest(ctx, tx, a.Space, n.Node, "property", in.Key, now)
		if err != nil {
			return err
		}
		var after int64
		if actual != nil {
			after = actual.Cursor
		}
		t := a.Trace(n.ID)
		out = api.DesiredValue{ValueJSON: in.ValueJSON, Revision: in.Revision + 1, RequestedAt: now}
		_, err = tx.ExecContext(ctx, `INSERT INTO telemetry_desired(space_id,node_id,type_id,capability,field,revision,value_json,requested_at,member_id,cause,after_seq)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(space_id,node_id,type_id,capability,field) DO UPDATE SET revision=excluded.revision,value_json=excluded.value_json,requested_at=excluded.requested_at,member_id=excluded.member_id,cause=excluded.cause,after_seq=excluded.after_seq`,
			a.Space, n.ID, n.TypeID, n.Version, in.Key, out.Revision, in.ValueJSON, now, a.Member, t.Cause, after)
		if err != nil {
			return err
		}
		return s.Bus.Audit(ctx, tx, t, "telemetry.desire", "ok")
	})
	if err != nil {
		return api.DesiredValue{}, err
	}
	return out, nil
}
