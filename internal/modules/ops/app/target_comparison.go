package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

// A reference marks a full saved-target selection, never a partial, manually
// changed list. Re-evaluate this on preview, review and final acceptance.
func (s *Service) matchTarget(ctx context.Context, tx *sql.Tx, a access.Subject, ch api.OpsChange) error {
	ref, d := *ch.SavedTarget, ch.Definition
	if !domain.ID.MatchString(ref.ID) || ref.Revision < 1 || d.SnapshotID != "" || d.RestoreRun != "" ||
		(ch.Action != "run" && (ch.Action != "save" || d.Cron == "")) ||
		len(d.Nodes) == 0 || len(d.Nodes) > domain.MaxHosts {
		return access.ErrInvalid
	}
	if s.Servers == nil {
		return access.ErrDenied
	}
	allow, err := tasklist.ReviewScope(ctx, tx, s.Authority, "nodes.read", "ops.read")
	if err != nil {
		return err
	}
	rule, err := read[api.OpsSavedTarget](tx.QueryRowContext(ctx, `SELECT rule FROM ops_saved_targets
 WHERE space_id=? AND member=? AND id=?`, a.Space, a.Member, ref.ID))
	if err != nil {
		return err
	}
	if rule.OpsRef != ref || !validTarget(rule) {
		return access.ErrConflict
	}
	current, err := s.Servers(ctx, tx, a.Space, allow)
	if err != nil {
		return err
	}
	matched, visible := map[string]bool{}, map[string]bool{}
	for _, server := range current {
		if server.Kind != "server" || server.Retired || !allow(scope(server.ID)) {
			continue
		}
		visible[server.ID] = true
		if slices.Contains(rule.Include, server.ID) || len(rule.Tags) > 0 && !slices.Contains(rule.Exclude, server.ID) &&
			!slices.ContainsFunc(rule.Tags, func(tag string) bool { return !slices.Contains(server.Profile.Tags, tag) }) {
			matched[server.ID] = true
		}
	}
	for _, id := range slices.Concat(rule.Include, rule.Exclude) {
		if !visible[id] {
			return access.ErrDenied
		}
	}
	for _, id := range d.Nodes {
		if !matched[id] {
			return access.ErrConflict
		}
		delete(matched, id)
	}
	if len(matched) > 0 {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) confirmTargets(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.OpsRef, ids []string) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE ops_saved_targets SET confirmed=?,confirmed_at=?
 WHERE space_id=? AND member=? AND id=? AND revision=?`, raw, s.Bus.Now().UnixMilli(), a.Space, a.Member, ref.ID, ref.Revision)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return s.Audit(ctx, tx, a, "ops.target.confirm", ref.ID)
}
