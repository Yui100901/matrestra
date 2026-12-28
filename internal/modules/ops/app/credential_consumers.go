package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// A frozen plan/run proves only the selected credential version. Never infer
// a successful login, return a command or project part of a mixed-scope run.
func (s *Service) CredentialConsumers(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, history bool, out *api.VaultUsage) error {
	if v.Purpose != "connection" || !history {
		return nil
	}
	out.Sources = append(out.Sources, "ops")
	filters := make([]access.Filter, 0, 3)
	for _, point := range []string{"ops.read", "nodes.read", "ssh.read"} {
		filter, err := s.ScopeFilter(ctx, tx, point)
		if err != nil {
			return nil
		}
		filters = append(filters, filter)
	}
	fileRead, _ := s.ScopeFilter(ctx, tx, "ops.file_read")
	add := func(f snapshot, loc api.VaultLocation, state string, at int64) {
		d := f.Change.Definition
		if f.Actor != a || len(f.Hosts) == 0 || len(f.Hosts) != len(d.Nodes) {
			return
		}
		for _, allow := range filters {
			if !visible(allow, d) {
				return
			}
		}
		if d.Kind == "read" && (fileRead == nil || !visible(fileRead, d)) {
			return
		}
		versions := map[int64]bool{}
		for i, h := range f.Hosts {
			b := h.Binding
			if b.NodeID != d.Nodes[i] {
				return
			}
			if b.CredentialID == v.ID {
				versions[b.Version] = true
			}
		}
		for _, version := range slices.Sorted(maps.Keys(versions)) {
			row := api.VaultConsumer{VaultLocation: loc, Name: sanitize.Redact(d.Name), Version: version, State: state, At: at}
			if loc.Kind == "ops_plan" {
				out.Current = append(out.Current, row)
			} else {
				out.History = append(out.History, row)
			}
		}
	}
	plans, err := tx.QueryContext(ctx, `SELECT id,snapshot,next_at FROM ops_plans WHERE space_id=? AND member=? ORDER BY id`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer plans.Close()
	for plans.Next() {
		var id string
		var raw []byte
		var next int64
		if err = plans.Scan(&id, &raw, &next); err != nil {
			return err
		}
		var f snapshot
		if err = json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.Change.Definition.ID != id {
			continue
		}
		state := "saved"
		if next > 0 {
			state = "scheduled"
		}
		add(f, api.VaultLocation{Kind: "ops_plan", ID: id, Revision: f.Change.Definition.Revision}, state, 0)
	}
	if err = plans.Err(); err != nil {
		return err
	}
	runs, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM ops_runs WHERE space_id=? AND member=? ORDER BY started_at DESC,id LIMIT 100`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer runs.Close()
	for runs.Next() {
		var id string
		var raw []byte
		if err = runs.Scan(&id, &raw); err != nil {
			return err
		}
		var r struct {
			Frozen  snapshot
			Summary api.OpsSummary
		}
		if err = json.Unmarshal(raw, &r); err != nil {
			return err
		}
		if r.Summary.ID != id || r.Summary.Member != a.Member {
			continue
		}
		add(r.Frozen, api.VaultLocation{Kind: "ops_run", ID: id, Revision: r.Summary.Revision}, r.Summary.Status, r.Summary.StartedAt)
	}
	return runs.Err()
}
