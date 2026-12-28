package app

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Use the version actually run, matching the workflow task list.
func (s *Service) IncidentActivity(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
	var v api.ServiceIncidentActivity
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.graph_id,g.name,r.version,r.member,r.status,r.started_at,r.finished_at,r.source
 FROM engine_runs r JOIN engine_versions g ON g.space_id=r.space_id AND g.graph_id=r.graph_id AND g.version=r.version
 WHERE r.space_id=? AND r.id=?`, a.Space, id).Scan(&v.ID, &v.Object, &v.Name, &version, &v.Actor, &v.Status, &v.StartedAt, &v.FinishedAt, &v.Origin)
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	if err = s.Demand(ctx, tx, "engine.read", contract.Scope(v.Object)); err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	v.Kind, v.Name = "workflow", sanitize.Redact(v.Name)+" · v"+strconv.FormatInt(version, 10)
	return v, nil
}
