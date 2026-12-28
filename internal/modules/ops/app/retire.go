package app

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Keep the recent history bounded. An older pause must remain reachable
// even after a hundred unrelated runs. Fetch one accessible blocker per
// visible plan, then surface the next one when the list is refreshed.
func earlierPauses(ctx context.Context, tx *sql.Tx, a access.Subject, allow access.Filter, plans []api.OpsPlan, oldest api.OpsSummary) error {
	waiting := map[string]*api.OpsPlan{}
	for i := range plans {
		if d := plans[i].Definition; d.Revision > 1 {
			waiting[d.ID] = &plans[i]
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT plan_id,id FROM ops_runs WHERE space_id=? AND member=? AND status='paused' AND plan_id<>''
 AND (started_at<? OR (started_at=? AND id>?)) ORDER BY started_at,id`, a.Space, a.Member, oldest.StartedAt, oldest.StartedAt, oldest.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for len(waiting) > 0 && rows.Next() {
		var plan, id string
		if err := rows.Scan(&plan, &id); err != nil {
			return err
		}
		p := waiting[plan]
		if p == nil {
			continue
		}
		r, err := load(ctx, tx, a.Space, id)
		if err != nil {
			return err
		}
		d := r.Frozen.Change.Definition
		if r.Frozen.Actor == a && d.ID == plan && d.Revision < p.Definition.Revision && visible(allow, d) {
			p.EarlierPause = &r.Summary.OpsRef
			delete(waiting, plan)
		}
	}
	return rows.Err()
}

// Retirement is local bookkeeping. Never turn an expired credential into a
// fresh execution snapshot or resolve a new reference on behalf of the run.
func (s *Service) retirement(ctx context.Context, tx *sql.Tx, a access.Subject, r run, ch api.OpsChange) (confirmation, error) {
	var p confirmation
	d := r.Frozen.Change.Definition
	if ch.Node != "" || ch.Outcome != "" || !domain.ID.MatchString(ch.Evidence) ||
		!reflect.DeepEqual(ch.Definition, api.OpsDefinition{}) && !reflect.DeepEqual(ch.Definition, d) {
		return p, access.ErrInvalid
	}
	v := r.Summary
	if v.Status != "paused" || v.Member != a.Member || v.Unconfirmed != 0 || v.Pending < 1 ||
		d.ID == "" || v.PlanID != d.ID || d.Revision < 1 || len(r.Results) != len(d.Nodes) || len(r.Active) != 0 || r.Job == "" {
		return p, access.ErrConflict
	}
	active, err := s.Bus.ActiveJob(ctx, tx, a.Space, r.Job)
	if err != nil {
		return p, err
	}
	if active {
		return p, access.ErrConflict
	}
	for i, result := range r.Results {
		if result.Node != d.Nodes[i] || result.Batch != domain.Batch(d.Batches, i) {
			return p, access.ErrConflict
		}
		switch result.Status {
		case "pending":
			if result.Attempt != 0 || result.Exit != -1 || result.Retryable || result.Evidence != "" {
				return p, access.ErrConflict
			}
			p.Selected = append(p.Selected, result.Node)
		case "success", "failed", "blocked":
		default:
			// Also reject unknown and inflight receipts independently of
			// summary counts, coordinator state or the caller's selection.
			return p, access.ErrConflict
		}
	}
	if len(p.Selected) != v.Pending {
		return p, access.ErrConflict
	}
	var live snapshot
	var raw []byte
	var next int64
	err = tx.QueryRowContext(ctx, `SELECT p.revision,p.next_at,p.snapshot FROM ops_plans p
 JOIN ops_runs r ON r.space_id=p.space_id AND r.member=p.member AND r.plan_id=p.id
 WHERE p.space_id=? AND p.member=? AND p.id=? AND r.id=? AND r.status='paused'`,
		a.Space, a.Member, d.ID, v.ID).Scan(&p.PlanRevision, &next, &raw)
	if err == sql.ErrNoRows {
		return p, access.ErrConflict
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &live); err != nil {
		return p, err
	}
	current := live.Change.Definition
	exhausted := domain.Once(current.Cron) && next == 0
	if live.Actor != a || current.ID != d.ID || current.Revision != p.PlanRevision || current.Revision <= d.Revision ||
		current.Cron == "" && next != 0 || current.Cron != "" && !exhausted && next <= s.Bus.Now().UnixMilli() {
		// Leave an already due instant to the normal overlap/missed policy.
		return p, access.ErrConflict
	}
	p.Replacement = &api.OpsPlan{Definition: current, Member: a.Member, NextAt: next}
	p.Frozen = r.Frozen
	p.Frozen.Change = ch
	p.Frozen.Change.Definition = d
	err = s.retirementAuthority(ctx, tx, &p, live)
	return p, err
}

func (s *Service) retirementAuthority(ctx context.Context, tx *sql.Tx, p *confirmation, live snapshot) error {
	if s.Trusted == nil || s.Bus.Require(ctx, tx, "ops") != nil {
		return access.ErrDenied
	}
	a := p.Frozen.Actor
	scheduled := p.Frozen.Change.Definition.Cron != "" || live.Change.Definition.Cron != ""
	var checks []access.ObjectCheck
	for _, f := range []snapshot{p.Frozen, live} {
		d := f.Change.Definition
		if len(d.Nodes) == 0 || len(d.Nodes) > domain.MaxHosts || len(d.Nodes) != len(f.Targets) || len(d.Nodes) != len(f.Hosts) {
			return access.ErrConflict
		}
		points := []string{"ops.read", "ops.retire", domain.Point(d.Kind), "nodes.read", "ssh.read", "ssh.use"}
		if scheduled {
			points = append(points, "ops.schedule")
		}
		for _, id := range d.Nodes {
			for _, point := range points {
				checks = append(checks, access.ObjectCheck{Point: point, Target: scope(id)})
			}
		}
	}
	stream, err := s.StreamStamp(ctx, tx, checks...)
	if err != nil {
		return err
	}
	space, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "vault.use"})
	if err != nil {
		return err
	}
	p.Stamp = hex.EncodeToString([]byte(stream)) + space
	bindings := map[string]api.SSHBinding{}
	for _, f := range []snapshot{p.Frozen, live} {
		d := f.Change.Definition
		for i, id := range d.Nodes {
			b, ok := bindings[id]
			if !ok {
				n, err := s.Resolve(ctx, tx, a.Space, id)
				if err != nil || n.Kind != "server" || n.ID != id || n.Retired {
					return access.ErrDenied
				}
				b, err = s.Trusted(ctx, tx, a, id)
				if err != nil {
					return err
				}
				if b.NodeID != id || b.NodeRevision != n.Revision || b.EndpointID == "" || b.Address == "" ||
					b.State != "trusted" || b.Trusted.Fingerprint == "" || b.Trusted != b.Observed {
					return access.ErrConflict
				}
				bindings[id] = b
				p.Bindings = append(p.Bindings, b)
			}
			// The credential or binding revision may have rotated. Both
			// saved hosts must still designate this exact trusted endpoint.
			old, target := f.Hosts[i].Binding, f.Targets[i]
			if target.Node != id || target.NodeRevision != b.NodeRevision || target.BindingRevision != old.Revision || target.CredentialVersion != old.Version ||
				old.NodeID != id || old.NodeRevision != b.NodeRevision || old.State != "trusted" || old.Observed != old.Trusted ||
				old.Trusted != b.Trusted || old.EndpointID != b.EndpointID || old.Address != b.Address || old.User != b.User {
				return access.ErrConflict
			}
			if s.Protect != nil {
				if err := s.Protect(ctx, tx, f.Hosts[i], d.Kind); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// The ticket and run were rechecked under this writer. Retain every
// previous outcome and add receipts only for never-dispatched targets.
func (s *Service) stopRemaining(ctx context.Context, tx *sql.Tx, r *run, p confirmation) error {
	for i := range r.Results {
		v := &r.Results[i]
		if v.Status != "pending" {
			continue
		}
		v.Status, v.Evidence = "blocked", p.Frozen.Change.Evidence
		if err := s.event(ctx, tx, r, *v); err != nil {
			return err
		}
	}
	r.Summary.Status = "blocked"
	if err := s.save(ctx, tx, r); err != nil {
		return err
	}
	if next := p.Replacement.NextAt; next > 0 && next <= s.Bus.Now().UnixMilli() {
		return access.ErrConflict
	}
	return nil
}
