package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/metrics"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func preferredInterface(network map[string]metrics.Network, selected string) string {
	if selected != "" {
		return selected
	}
	for _, name := range slices.Sorted(maps.Keys(network)) {
		selected = name
		if name != "lo" {
			break
		}
	}
	return selected
}

// A display preference must never alter the collector's owner, policy
// revision, active alert episodes or next scheduled sample.
func (s *Service) MetricInterface(ctx context.Context, in api.SSHMetricInterfaceChange) (api.SSHMetricInterface, error) {
	var out api.SSHMetricInterface
	err := s.Run(ctx, "ssh.metric_interface", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(in.Name) > 15 || in.Revision < 0 {
			return access.ErrInvalid
		}
		id := in.Target.NodeID
		n, b, err := s.metricAccess(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if err = s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)); err != nil {
			return err
		}
		if b.SSHRef != in.Target {
			return access.ErrConflict
		}
		if in.Name != "" {
			var raw []byte
			err = tx.QueryRowContext(ctx, `SELECT m.resources FROM ssh_bindings b JOIN ssh_metric_samples m
 ON m.space_id=b.space_id AND m.node_id=b.node_id AND m.observed_at=b.sampled_at
 WHERE b.space_id=? AND b.node_id=? AND b.sampled_at>0 ORDER BY m.seq DESC LIMIT 1`, a.Space, id).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrConflict
			}
			if err != nil {
				return err
			}
			var r resources
			if len(raw) == 0 || json.Unmarshal(raw, &r) != nil {
				return access.ErrConflict
			}
			if _, ok := r.Network[in.Name]; !ok {
				return access.ErrInvalid
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE ssh_bindings SET metric_interface=?,metric_interface_revision=metric_interface_revision+1
 WHERE space_id=? AND node_id=? AND revision=? AND metric_interface_revision=?`, in.Name, a.Space, id, b.Revision, in.Revision)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed != 1 {
			return access.ErrConflict
		}
		out = api.SSHMetricInterface{Name: in.Name, Revision: in.Revision + 1}
		return s.Audit(ctx, tx, a, "ssh.metric_interface", id)
	})
	if err != nil {
		return api.SSHMetricInterface{}, err
	}
	return out, nil
}
