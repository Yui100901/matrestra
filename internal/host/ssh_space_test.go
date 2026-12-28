package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSSHSpaceTimers(t *testing.T) {
	h := setupSSH(t, "127.0.0.1:2022", "console", "fixture-value")
	err := h.svc.Run(h.actor, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		const now = 1000000
		for _, space := range []string{a.Space, "elsewhere"} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ssh_metric_policies(space_id,node_id,revision,config,actor,next_at,job)
 VALUES(?,'enabled',1,CAST('{"intervalSeconds":60}' AS BLOB),X'',50,'old'),
 (?,'off',1,X'',X'',0,''), (?,'future',1,X'',X'',2000000,'')`, space, space, space); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO ssh_group_baselines(space_id,group_id,version,membership,baseline,interval_minutes,next_at,actor)
 VALUES(?,'group',1,X'',X'',10,20,X'')`, space); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO ssh_inspections(space_id,node_id,state)
 VALUES(?,'enabled',CAST('{"revision":2,"intervalMinutes":3,"nextAt":90}' AS BLOB))`, space); err != nil {
				return err
			}
		}
		hooks := sshmod.Bundle.Space
		v, err := hooks.Inspect(ctx, tx, a.Space, now)
		if err != nil {
			return err
		}
		if v.Plans != 4 {
			return errors.New("expected two samplers and two inspections")
		}
		if err = hooks.Resume(ctx, tx, a.Space, now); err != nil {
			return err
		}
		var good bool
		err = tx.QueryRowContext(ctx, `SELECT
 (SELECT sum(next_at) FROM ssh_metric_policies WHERE space_id=?)=3060000 AND
 (SELECT job FROM ssh_metric_policies WHERE space_id=? AND node_id='enabled')='' AND
 (SELECT next_at FROM ssh_group_baselines WHERE space_id=?)=1600000 AND
 (SELECT json_extract(CAST(state AS TEXT),'$.nextAt') FROM ssh_inspections WHERE space_id=?)=1180000 AND
 (SELECT sum(next_at) FROM ssh_metric_policies WHERE space_id='elsewhere')=2000050 AND
 (SELECT next_at FROM ssh_group_baselines WHERE space_id='elsewhere')=20`, a.Space, a.Space, a.Space, a.Space).Scan(&good)
		if err != nil {
			return err
		}
		if !good {
			return errors.New("resumed stale jobs or changed another space")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
