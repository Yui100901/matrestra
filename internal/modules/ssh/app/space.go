package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var SpaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM ssh_metric_policies WHERE space_id=? AND next_at>0) +
 (SELECT count(*) FROM ssh_group_baselines WHERE space_id=? AND next_at>0) +
 (SELECT count(*) FROM ssh_inspections WHERE space_id=? AND json_extract(CAST(state AS TEXT),'$.nextAt')>0),
 (SELECT count(*) FROM ssh_bindings WHERE space_id=? AND collection_status='running' AND attempted_at>?)`,
			space, space, space, space, now-collectionLease.Milliseconds()).Scan(&v.Plans, &v.Running)
		return v, err
	},
	Resume: resumeSampling,
}

// BeforeResume is only called for a historical copy. Keep individual
// schedules available for inspection, but hold the two independent clocks
// (sampling and history retention) until the space policy is reviewed.
// Spaces with active timers may still use the implicit enabled policy.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE ssh_monitor_policies SET enabled=0,cleanup_at=0,revision=revision+1 WHERE enabled=1 OR cleanup_at>0`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ssh_monitor_policies(space_id,revision,enabled,concurrency,retention_days,cleanup_at)
 SELECT space_id,1,0,3,0,0 FROM (
 SELECT space_id FROM ssh_metric_policies WHERE next_at>0 OR job<>''
 UNION SELECT space_id FROM ssh_group_baselines WHERE next_at>0
 UNION SELECT space_id FROM ssh_inspections WHERE json_extract(CAST(state AS TEXT),'$.nextAt')>0
 ) WHERE true ON CONFLICT(space_id) DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ssh_metric_policies SET job='' WHERE job<>''`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE ssh_bindings SET collection_id='',collection_status='interrupted' WHERE collection_status='running'`)
	return err
}

// Leave disabled and future timers intact. An interrupted job must not be
// accepted on a later lease or turn into a burst of missed reports.
func resumeSampling(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE ssh_metric_policies SET job='',
 next_at=?+1000*json_extract(CAST(config AS TEXT),'$.intervalSeconds')
 WHERE space_id=? AND next_at>0 AND (next_at<=? OR job<>'')`, now, space, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ssh_group_baselines SET next_at=?+interval_minutes*60000
 WHERE space_id=? AND next_at>0 AND next_at<=?`, now, space, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE ssh_inspections SET state=CAST(json_set(CAST(state AS TEXT),
 '$.revision',json_extract(CAST(state AS TEXT),'$.revision')+1,
 '$.nextAt',?+60000*(coalesce(json_extract(CAST(state AS TEXT),'$.intervalMinutes'),0)+
 60*coalesce(json_extract(CAST(state AS TEXT),'$.intervalHours'),0))) AS BLOB)
 WHERE space_id=? AND json_extract(CAST(state AS TEXT),'$.nextAt') BETWEEN 1 AND ?`, now, space, now)
	return err
}
