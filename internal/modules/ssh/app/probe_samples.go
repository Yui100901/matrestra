package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// Attach measurements only on an authorized detail read. Never store them
// in the test log or initiate a collection. Each timestamp is a bounded
// lookup on ssh_metric_time. A failed newer sample masks an older success.
func (s *Service) probeSamples(ctx context.Context, tx *sql.Tx, space string, detail *api.SSHDetail) error {
	if len(detail.Probes) == 0 || detail.Collection == nil || detail.Collection.SampledAt == 0 ||
		detail.Binding.Observed != detail.Binding.Trusted || detail.Binding.Trusted.Fingerprint == "" {
		return nil
	}
	policy, err := monitorPolicy(ctx, tx, space)
	if err != nil {
		return err
	}
	cutoff := historyCutoff(s.Bus.Now(), policy.RetentionDays)
	stmt := store.Repeated(tx)
	for index, record := range detail.Probes {
		if record.At <= cutoff {
			continue
		}
		var at int64
		var data []byte
		err := stmt.QueryRowContext(ctx, `SELECT observed_at,sample FROM ssh_metric_samples
 WHERE space_id=? AND node_id=? AND observed_at>=? AND observed_at<?
 ORDER BY observed_at DESC,seq DESC LIMIT 1`, space, detail.Binding.NodeID,
			max(cutoff, record.At-freshness.Milliseconds()+1), record.At).Scan(&at, &data)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var point api.SSHMetricPoint
		if err := json.Unmarshal(data, &point); err != nil {
			return err
		}
		if point.At == at && point.Usage != nil {
			detail.Probes[index].SampledAt = at
			detail.Probes[index].Usage = point.Usage
		}
	}
	return nil
}
