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
	d := ch.Definition
	if !domain.Valid(d, s.Commands, s.Lifecycle, s.Bus.Now()) {
		return f, access.ErrInvalid
	}
	if d.Preset != "" {
		if _, _, ok := s.command(d.Command, d.Preset); !ok {
			return f, access.ErrInvalid
		}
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
		f.Targets = append(f.Targets, v)
		f.Hosts = append(f.Hosts, t)
	}
	return f, nil
}

func same(f, live snapshot) bool {
	if len(f.Targets) != len(live.Targets) {
		return false
	}
	for i := range live.Targets {
		live.Targets[i].Before = f.Targets[i].Before
		live.Targets[i].Changed = f.Targets[i].Changed
	}
	return reflect.DeepEqual(f, live)
}

func (s *Service) validate(ctx context.Context, tx *sql.Tx, f snapshot) error {
	if d := f.Change.Definition; d.ID != "" {
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM ops_plans WHERE space_id=? AND id=? AND member=?", f.Actor.Space, d.ID, f.Actor.Member).Scan(&revision); err != nil || revision != d.Revision {
			return access.ErrConflict
		}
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
	var previous *snapshot
	if ch.Action == "run" || ch.Action == "save" {
		if ch.Run.ID != "" || ch.Node != "" || ch.Outcome != "" || ch.Evidence != "" {
			return p, access.ErrInvalid
		}
		d := ch.Definition
		if d.ID != "" {
			old, err := read[snapshot](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND id=? AND member=?", a.Space, d.ID, a.Member))
			if err != nil {
				return p, err
			}
			// A run referencing a saved group may not silently shed the
			// snapshot requirement. Explicitly save a manual replacement first.
			if old.Change.Definition.Revision != d.Revision || ch.Action == "run" && old.Change.Definition.SnapshotID != "" && d.SnapshotID == "" {
				return p, access.ErrConflict
			}
			if old.Change.Definition.Cron != "" && ch.Action == "save" {
				for _, node := range old.Change.Definition.Nodes {
					if err := s.Demand(ctx, tx, "ops.schedule", scope(node)); err != nil {
						return p, err
					}
				}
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
		if r.Summary.OpsRef != ch.Run || r.Summary.Status == "running" {
			return p, access.ErrConflict
		}
		switch ch.Action {
		case "resume", "retry":
			if ch.Node != "" || ch.Outcome != "" || ch.Evidence != "" || r.Summary.Unconfirmed != 0 || len(domain.Next(r.Results, ch.Action == "retry")) == 0 {
				return p, access.ErrConflict
			}
		case "resolve":
			if (ch.Outcome != "success" && ch.Outcome != "failed") || !domain.ID.MatchString(ch.Evidence) || !slices.ContainsFunc(r.Results, func(v api.OpsResult) bool { return v.Node == ch.Node && v.Status == "unknown" }) {
				return p, access.ErrInvalid
			}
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
		p.Excluded, err = s.exclusions(ctx, tx, a, d)
		if err != nil {
			return p, err
		}
	}
	if previous != nil {
		previous.Change = ch
		if !same(*previous, f) {
			return p, access.ErrConflict
		}
	}
	checks := []access.ObjectCheck{}
	for _, node := range ch.Definition.Nodes {
		for _, point := range []string{"ops.read", domain.Point(ch.Definition.Kind), "ssh.use"} {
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
				target := f.Hosts[i]
				group.Go(func() error {
					bounded, cancel := context.WithTimeout(gctx, 10*time.Second)
					defer cancel()
					v, err := s.Invoke(bounded, Call{Actor: f.Actor, Target: target, Definition: f.Change.Definition, Check: true}, func(ctx context.Context, tx *sql.Tx) error { return s.validate(ctx, tx, f) })
					if err != nil || v.Status != "success" {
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
	return api.OpsPreview{ID: p.ID, Action: ch.Action, Definition: f.Change.Definition, Targets: f.Targets, Excluded: p.Excluded, ExpiresAt: p.Expires}, nil
}

func (s *Service) match(ctx context.Context, tx *sql.Tx, a access.Subject, p confirmation) error {
	if p.Expires <= s.Bus.Now().UnixMilli() || p.Frozen.Actor != a {
		return access.ErrConflict
	}
	live, err := s.inspect(ctx, tx, a, p.Frozen.Change)
	if err != nil {
		return err
	}
	if p.Stamp != live.Stamp || !slices.Equal(p.Excluded, live.Excluded) || !same(p.Frozen, live.Frozen) {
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
func (s *Service) Review(ctx context.Context, in api.OpsReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, "ops.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.ticket(ctx, tx, a, in.ID)
	})
}
