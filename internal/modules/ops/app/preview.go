package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
)

func plans(ctx context.Context, tx *sql.Tx, space, node, except string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,snapshot FROM ops_plans WHERE space_id=? AND next_at>0 AND id<>? ORDER BY id", space, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		var raw []byte
		var f snapshot
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		if slices.Contains(f.Change.Definition.Nodes, node) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}
func (s *Service) freeze(ctx context.Context, tx *sql.Tx, a access.Subject, ch api.OpsChange) (snapshot, error) {
	f := snapshot{Actor: a, Change: ch, Config: s.ConfigVersion}
	if err := s.sessionScope(ctx, tx, a, ch); err != nil {
		return f, err
	}
	d := ch.Definition
	if !domain.Valid(d, []string{d.Command}, true, s.Bus.Now()) {
		return f, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return f, access.ErrDenied
	}
	grants, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return f, err
	}
	seen := map[string]bool{}
	for i, id := range d.Nodes {
		if err := checkPoints(grants, tx, id, d.Kind, d.Cron != "", ch.Action == "resolve"); err != nil {
			return f, err
		}
		n, err := s.Resolve(ctx, tx, a.Space, id)
		if err != nil || n.Kind != "server" || n.Retired || n.ID != id {
			return f, access.ErrDenied
		}
		if ch.Action != "resolve" {
			policy, err := s.loadPolicy(ctx, tx, a.Space, id)
			if err != nil {
				return f, err
			}
			if err := s.pinPolicy(&f, policy); err != nil {
				return f, err
			}
		}
		t, err := s.Freeze(ctx, tx, a, id)
		if err != nil {
			return f, err
		}
		b := t.Binding
		if b.NodeID != id || b.NodeRevision != n.Revision || b.Trusted.Fingerprint == "" || seen[b.Trusted.Fingerprint] {
			return f, access.ErrConflict
		}
		seen[b.Trusted.Fingerprint] = true
		if s.Protect != nil {
			if err := s.Protect(ctx, tx, t, d.Kind); err != nil {
				return f, err
			}
		}
		v := api.OpsTarget{Node: id, Name: n.Name, NodeRevision: n.Revision, BindingRevision: b.Revision, CredentialVersion: b.Version, Batch: domain.Batch(d.Batches, i), Services: []string{}, Plans: []string{}}
		if d.Kind == "restart" || d.Kind == "offline" {
			if s.Impact == nil {
				return f, access.ErrDenied
			}
			v.Services, err = s.Impact(ctx, tx, a, id)
			if err != nil {
				return f, err
			}
			v.Plans, err = plans(ctx, tx, a.Space, id, d.ID)
			if err != nil {
				return f, err
			}
		}
		if d.RestoreRun != "" && ch.Action != "resolve" {
			if ch.Action != "run" {
				return f, access.ErrInvalid
			}
			original, err := load(ctx, tx, a.Space, d.RestoreRun)
			if err != nil {
				return f, err
			}
			prior, err := restoreDigest(original, f, t.Binding.NodeID)
			if err != nil {
				return f, err
			}
			j := slices.Index(original.Frozen.Change.Definition.Nodes, id)
			if j < 0 || j >= len(original.Frozen.Hosts) || original.Frozen.Hosts[j] != t {
				return f, access.ErrConflict
			}
			v.RestoreDigest = prior
		}
		f.Targets = append(f.Targets, v)
		f.Hosts = append(f.Hosts, t)
	}
	if err := s.bindFileSource(ctx, tx, grants, &f); err != nil {
		return f, err
	}
	return f, nil
}

// Only the original actor may undo a completed write, on the same path,
// host identity, credential revision and directory policy.
func restoreDigest(old run, live snapshot, node string) (string, error) {
	d := live.Change.Definition
	prior := old.Frozen.Change.Definition
	if old.Frozen.Actor != live.Actor {
		return "", access.ErrDenied
	}
	if old.Summary.ID != d.RestoreRun || old.Summary.Status == "running" || prior.Kind != "write" || prior.RestoreRun != "" || prior.Path != d.Path || old.Frozen.Config != live.Config || !reflect.DeepEqual(old.Frozen.Policies[node], live.Policies[node]) {
		return "", access.ErrConflict
	}
	for _, v := range old.Results {
		if v.Node == node && v.Status == "success" && v.Backup && v.Changed && v.Before != "" && v.After == d.Baseline && v.Before != v.After {
			return v.Before, nil
		}
	}
	return "", access.ErrConflict
}

func same(f, live snapshot) bool {
	if len(f.Targets) != len(live.Targets) {
		return false
	}
	for i := range live.Targets {
		live.Targets[i].Before = f.Targets[i].Before
		live.Targets[i].Changed = f.Targets[i].Changed
		if live.Change.Action == "resolve" {
			live.Targets[i].RestoreDigest = f.Targets[i].RestoreDigest
			live.Targets[i].SourceDigest = f.Targets[i].SourceDigest
		}
	}
	return reflect.DeepEqual(f, live)
}

func planRevision(ctx context.Context, tx *sql.Tx, f snapshot) (int64, error) {
	var revision int64
	if d := f.Change.Definition; d.ID != "" {
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM ops_plans WHERE space_id=? AND id=? AND member=?", f.Actor.Space, d.ID, f.Actor.Member).Scan(&revision); err != nil {
			return 0, access.ErrConflict
		}
	}
	return revision, nil
}

func (s *Service) validate(ctx context.Context, tx *sql.Tx, f snapshot) error {
	if rev, err := planRevision(ctx, tx, f); err != nil || rev != f.Change.Definition.Revision {
		return access.ErrConflict
	}
	if id := f.Change.Definition.SnapshotID; id != "" {
		if s.CheckFrozen == nil {
			return access.ErrDenied
		}
		if err := s.CheckFrozen(ctx, tx, f.Actor, id); err != nil {
			return err
		}
	}
	live, err := s.freeze(ctx, tx, f.Actor, f.Change)
	if err != nil {
		return err
	}
	if !same(f, live) {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, ch api.OpsChange) (confirmation, error) {
	var p confirmation
	if ch.Session != "" && (ch.Action != "run" || ch.RequestID == "" || ch.FileSource != nil) {
		return p, access.ErrInvalid
	}
	if ch.FileSource != nil && ch.Action != "run" && ch.Action != "resume" && ch.Action != "retry" {
		return p, access.ErrInvalid
	}
	if ch.SavedTarget != nil {
		if err := s.matchTarget(ctx, tx, a, ch); err != nil {
			return p, err
		}
	}
	var previous *snapshot
	if ch.RequestID != "" {
		create := ch.Action == "save" && ch.Definition.ID == ""
		if !create && ch.Action != "run" {
			return p, access.ErrInvalid
		}
		id, err := access.CreationID(a, "ops."+ch.Action, ch.RequestID)
		if err != nil {
			return p, err
		}
		// A previous receipt may have been lost. Reject reuse before
		// another preflight or password challenge, and again at apply.
		var used bool
		if create {
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ops_plans WHERE space_id=? AND id=?)", a.Space, id).Scan(&used)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ops_runs WHERE space_id=? AND id=?)", a.Space, id).Scan(&used)
		}
		if err != nil {
			return p, err
		}
		if used {
			return p, access.ErrConflict
		}
	}
	if ch.Action == "run" || ch.Action == "save" {
		if ch.Run != (api.OpsRef{}) || ch.Node != "" || ch.Outcome != "" || ch.Evidence != "" {
			return p, access.ErrInvalid
		}
		d := ch.Definition
		if ch.Action == "save" && domain.Once(d.Cron) {
			now := s.Bus.Now().UnixMilli()
			if next, err := domain.NextStart(d.Cron, d.Zone, now, now); err != nil || next == 0 {
				return p, access.ErrInvalid
			}
		}
		if d.ID != "" {
			old, _, err := s.planAccess(ctx, tx, a, d.ID)
			if err != nil {
				return p, err
			}
			// A run referencing a saved group may not silently shed the
			// snapshot requirement. Explicitly save a manual replacement first.
			if old.Revision != d.Revision || ch.Action == "run" && old.SnapshotID != "" && d.SnapshotID == "" {
				return p, access.ErrConflict
			}
			if ch.Action == "save" {
				p.Affected, err = s.affected(ctx, tx, a, d)
				if err != nil {
					return p, err
				}
			}
			if old.Cron != "" && ch.Action == "save" {
				p.Previous = &api.OpsSchedule{Name: old.Name, Nodes: old.Nodes, Cron: old.Cron, Zone: old.Zone, Missed: old.Missed}
			}
		} else if d.Revision != 0 {
			return p, access.ErrInvalid
		}
	} else {
		r, err := load(ctx, tx, a.Space, ch.Run.ID)
		if err != nil {
			return p, err
		}
		if r.Frozen.Actor != a {
			return p, access.ErrDenied
		}
		if r.Summary.OpsRef != ch.Run || r.Summary.Status == "running" || r.Summary.Stopped > 0 {
			return p, access.ErrConflict
		}
		switch ch.Action {
		case "retire":
			return s.retirement(ctx, tx, a, r, ch)
		case "resume", "retry":
			if ch.Action == "retry" && r.Frozen.Change.Definition.Kind == "write" ||
				ch.FileSource != nil && !reflect.DeepEqual(ch.FileSource, r.Frozen.Change.FileSource) {
				return p, access.ErrConflict
			}
			ch.FileSource = r.Frozen.Change.FileSource
			if ch.Node != "" || ch.Outcome != "" || ch.Evidence != "" || r.Summary.Unconfirmed != 0 {
				return p, access.ErrConflict
			}
			// An obsolete pause can only be released via explicit retirement.
			// Do not enqueue a doomed job just to remove the overlap guard.
			p.PlanRevision, err = planRevision(ctx, tx, r.Frozen)
			if err != nil {
				return p, err
			}
			if r.Summary.Status == "paused" && p.PlanRevision != r.Frozen.Change.Definition.Revision {
				return p, access.ErrConflict
			}
			for _, v := range r.Results {
				if domain.Eligible(v, ch.Action == "retry") {
					p.Selected = append(p.Selected, v.Node)
				}
			}
			if len(p.Selected) == 0 {
				return p, access.ErrConflict
			}
		case "resolve":
			if (ch.Outcome != "success" && ch.Outcome != "failed") || !domain.ID.MatchString(ch.Evidence) || !slices.ContainsFunc(r.Results, func(v api.OpsResult) bool { return v.Node == ch.Node && v.Status == "unknown" }) {
				return p, access.ErrInvalid
			}
			p.Selected = []string{ch.Node}
		default:
			return p, access.ErrInvalid
		}
		previous = &r.Frozen
		ch.Definition = r.Frozen.Change.Definition
	}
	f, err := s.freeze(ctx, tx, a, ch)
	if err != nil {
		return p, err
	}
	// Resolving an unknown result records evidence only. A later regrouping
	// must not prevent reconciliation of the original fixed targets.
	if d := ch.Definition; d.SnapshotID != "" && ch.Action != "resolve" {
		p.Excluded, err = s.exclusions(ctx, tx, a, f)
		if err != nil {
			return p, err
		}
	}
	if previous != nil {
		previous.Change = ch
		if ch.Action == "resolve" {
			// A retired command cannot be dispatched again, but an operator
			// still needs to record the outcome of a previous dispatch.
			f.Policies = previous.Policies
		}
		if !same(*previous, f) {
			return p, access.ErrConflict
		}
	}
	checks := []access.ObjectCheck{}
	// Removing a target or the entire schedule needs live scheduling
	// authority over every old target, even when the new list is disjoint.
	if p.Previous != nil {
		for _, node := range p.Previous.Nodes {
			checks = append(checks, access.ObjectCheck{Point: "ops.read", Target: scope(node)}, access.ObjectCheck{Point: "ops.schedule", Target: scope(node)})
		}
	}
	points := []string{"ops.read", domain.Point(ch.Definition.Kind), "ssh.use"}
	if ch.Definition.Cron != "" {
		points = append(points, "ops.schedule")
	}
	if ch.FileSource != nil && sourceKind(ch.FileSource.Mode) != ch.Definition.Kind {
		points = append(points, domain.Point(sourceKind(ch.FileSource.Mode)))
	}
	if ch.Action == "resolve" {
		points = append(points, "ops.reconcile")
	}
	for _, node := range ch.Definition.Nodes {
		for _, point := range points {
			checks = append(checks, access.ObjectCheck{Point: point, Target: scope(node)})
		}
	}
	stamp, err := s.StreamStamp(ctx, tx, checks...)
	p.Stamp = hex.EncodeToString([]byte(stamp))
	p.Frozen = f
	return p, err
}
func (s *Service) Preview(ctx context.Context, ch api.OpsChange) (api.OpsPreview, error) {
	var p confirmation
	err := s.Run(ctx, "ops.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		p, err = s.inspect(ctx, tx, a, ch)
		return err
	})
	if err != nil {
		return api.OpsPreview{}, err
	}
	f := p.Frozen
	// Preflight is read-only, and never keeps the SQLite writer while dialing.
	if ch.Action == "run" || ch.Action == "save" {
		checks := make([]api.OpsResult, len(f.Hosts))
		// Complete each set of connection guards before starting more.
		// A continuous stream of new contenders can starve an earlier
		// guard waiting on the single SQLite writer until its deadline.
		for base := 0; base < len(f.Hosts); base += domain.MaxConcurrent {
			limit := min(base+domain.MaxConcurrent, len(f.Hosts))
			group, gctx := errgroup.WithContext(ctx)
			for i := base; i < limit; i++ {
				group.Go(func() error {
					bounded, cancel := context.WithTimeout(gctx, 10*time.Second)
					defer cancel()
					request := f.call(i, "")
					v, err := s.Invoke(bounded, request, func(ctx context.Context, tx *sql.Tx) error { return s.validate(ctx, tx, f) })
					if preflight.Code(err) != "" {
						return err
					}
					if err != nil || v.Status != "success" || request.Before != "" && request.Before != v.Before {
						return access.ErrConflict
					}
					if d := f.Change.Definition; d.Kind == "write" && !writeReceipt(d, f.Targets[i], v, true) {
						return access.ErrConflict
					}
					checks[i] = v
					return nil
				})
			}
			if err = group.Wait(); err != nil {
				return api.OpsPreview{}, err
			}
		}
		for i, v := range checks {
			f.Targets[i].Before = v.Before
			f.Targets[i].Changed = v.Changed
		}
	}
	p.ID = rand.Text()
	p.Expires = s.Bus.Now().Add(2 * time.Minute).UnixMilli()
	err = s.Run(ctx, "ops.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.match(ctx, tx, a, p); err != nil {
			return err
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM ops_previews WHERE expires_at<=?", s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO ops_previews(id,space_id,member,expires_at,snapshot) VALUES(?,?,?,?,?)", p.ID, a.Space, a.Member, p.Expires, raw)
		return err
	})
	if err != nil {
		return api.OpsPreview{}, err
	}
	out := p.preview()
	if ch.Session != "" {
		// The request key is already mandatory for a command session. Use the
		// same scoped identity as the eventual write, without reserving a run.
		out.ExpectedRunID, err = access.CreationID(f.Actor, "ops.run", ch.RequestID)
		if err != nil {
			return api.OpsPreview{}, err
		}
	}
	return out, nil
}

func (s *Service) match(ctx context.Context, tx *sql.Tx, a access.Subject, p confirmation) error {
	if p.Expires <= s.Bus.Now().UnixMilli() || p.Frozen.Actor != a {
		return access.ErrConflict
	}
	live, err := s.inspect(ctx, tx, a, p.Frozen.Change)
	if err != nil {
		return err
	}
	if p.Stamp != live.Stamp || !slices.Equal(p.Excluded, live.Excluded) || !slices.Equal(p.Selected, live.Selected) ||
		!reflect.DeepEqual(p.Replacement, live.Replacement) || !slices.Equal(p.Bindings, live.Bindings) ||
		p.PlanRevision != live.PlanRevision || !reflect.DeepEqual(p.Previous, live.Previous) || !reflect.DeepEqual(p.Affected, live.Affected) || !same(p.Frozen, live.Frozen) {
		return access.ErrConflict
	}
	return nil
}
func (s *Service) ticket(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (confirmation, error) {
	p, err := read[confirmation](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_previews WHERE id=? AND space_id=? AND member=?", id, a.Space, a.Member))
	if err != nil {
		return p, err
	}
	return p, s.match(ctx, tx, a, p)
}
