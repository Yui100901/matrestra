package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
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
	times := make([]int64, len(detail.Probes))
	for i, record := range detail.Probes {
		times[i] = record.At
	}
	raw, err := json.Marshal(times)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.key,m.observed_at,m.sample
 FROM json_each(?) p JOIN ssh_metric_samples m ON m.seq=(
   SELECT seq FROM ssh_metric_samples WHERE space_id=? AND node_id=?
   AND observed_at>=max(?,p.value-?+1) AND observed_at<p.value
   ORDER BY observed_at DESC,seq DESC LIMIT 1
 )`, string(raw), space, detail.Binding.NodeID, cutoff, freshness.Milliseconds())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var at int64
		var data []byte
		if err := rows.Scan(&index, &at, &data); err != nil {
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
	return rows.Err()
}
