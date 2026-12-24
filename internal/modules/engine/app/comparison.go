package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) Evidence(ctx context.Context, tx *sql.Tx, a access.Subject, c contract.Comparison) (contract.Observation, error) {
	var out contract.Observation
	x, err := load(ctx, tx, a.Space, c.RunID)
	if err != nil {
		return out, err
	}
	if err = s.Background(ctx, tx, a, "engine.read", contract.Scope(x.GraphID)); err != nil {
		return out, err
	}
	if x.Status != "success" {
		return out, access.ErrConflict
	}
	out.Graph = api.GraphRef{ID: x.GraphID, Version: x.Version}
	p, err := s.version(ctx, tx, a.Space, out.Graph)
	if err != nil {
		return out, err
	}
	if _, err := s.settings(ctx, tx, a, p.Plan.Draft, x.Entry); err != nil {
		return contract.Observation{}, err
	}
	out.InputDigest = x.InputDigest
	if c.Parent != "" {
		out.Matched = x.Parent == c.Parent && x.Source == "UPSTREAM"
		return out, nil
	}
	for _, n := range p.Plan.Draft.Nodes {
		if n.ID != x.Entry || n.Type != "engine.start" {
			continue
		}
		kinds := map[string]string{}
		for _, port := range c.Ports {
			if !domain.SafePort(port) || port.Kind == "credential" || port.Kind == "repository" || port.Kind == "artifact" {
				return out, access.ErrInvalid
			}
			kinds[port.Name] = port.Kind
		}
		expected := map[string]string{}
		for _, v := range c.Expected {
			expected[v.Name] = v.Value
		}
		if len(expected) != len(c.Expected) || len(kinds) != len(c.Ports) || len(expected) != len(kinds) {
			return out, nil
		}
		values := []api.GraphValue{}
		for _, port := range n.Parameters {
			if port.Kind == "repository" && c.Repository != "" {
				values = append(values, api.GraphValue{Name: port.Name, Value: c.Repository})
				continue
			}
			value, ok := expected[port.Name]
			if !ok || port.Kind != kinds[port.Name] || !domain.ValidValue(port, value) {
				return out, nil
			}
			delete(expected, port.Name)
			values = append(values, api.GraphValue{Name: port.Name, Value: value})
		}
		out.Matched = len(expected) == 0 && domain.ValueDigest(values) == x.InputDigest
		return out, nil
	}
	return out, access.ErrConflict
}

// Quiescent checks all revisions. A superseded graph must still be
// drainable before restoring the previous writer.
func (s *Service) Quiescent(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.GraphRef, current bool) error {
	for _, point := range []string{"engine.read", "engine.rules"} {
		if err := s.Background(ctx, tx, a, point, contract.Scope(ref.ID)); err != nil {
			return err
		}
	}
	if current {
		if _, err := s.activePlan(ctx, tx, a.Space, ref); err != nil {
			return err
		}
	}
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM engine_runs WHERE space_id=?1 AND graph_id=?2 AND status IN ('running','review'))
 OR EXISTS(SELECT 1 FROM engine_rules WHERE space_id=?1 AND (graph_id=?2 OR upstream=?2) AND enabled=1)`, a.Space, ref.ID).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return access.ErrConflict
	}
	return nil
}
