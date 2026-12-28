package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Each follow-up is a new, manually confirmed run. Resolve the original
// receipt on every guard, including the worker's last check before SSH.
func (s *Service) bindFileSource(ctx context.Context, tx *sql.Tx, grants access.GrantLookup, f *snapshot) error {
	src, d := f.Change.FileSource, f.Change.Definition
	if src == nil {
		return nil
	}
	if !domain.ID.MatchString(src.Run.ID) || src.Run.Revision < 1 || !domain.Relative(src.Path) ||
		src.Mode != "compare" && src.Mode != "retry" && src.Mode != "reload" ||
		f.Change.Action != "run" && f.Change.Action != "resume" && f.Change.Action != "retry" ||
		d.ID != "" || d.Revision != 0 || d.Cron != "" || d.SnapshotID != "" || d.RestoreRun != "" || f.Change.SavedTarget != nil ||
		d.Kind != followKind(src.Mode) || d.Kind == "write" && d.Path != src.Path ||
		src.Reference != "" && (src.Mode != "compare" || !domain.ID.MatchString(src.Reference) || slices.Contains(d.Nodes, src.Reference)) {
		return access.ErrInvalid
	}
	old, err := load(ctx, tx, f.Actor.Space, src.Run.ID)
	if err != nil {
		return err
	}
	prior := old.Frozen.Change.Definition
	if old.Frozen.Actor != f.Actor || old.Summary.Member != f.Actor.Member {
		return access.ErrDenied
	}
	// A stale link cannot turn a previously visible multi-host receipt into
	// an oracle about a target the operator can no longer inspect.
	for _, id := range prior.Nodes {
		checks := []access.ObjectCheck{{Point: "ops.read", Target: scope(id)}}
		if prior.Kind == "read" {
			checks = append(checks, access.ObjectCheck{Point: "ops.file_read", Target: scope(id)})
		}
		if _, err := grants(tx, checks...); err != nil {
			return err
		}
	}
	if old.Summary.OpsRef != src.Run || prior.Kind != sourceKind(src.Mode) || prior.Path != src.Path || old.Frozen.Config != f.Config ||
		src.Mode == "retry" && (prior.Content != d.Content || prior.Validation != d.Validation || prior.Baseline != d.Baseline) {
		return access.ErrConflict
	}
	if src.Reference != "" {
		// A redacted or edited copy is never a server reference. Local imports
		// take the separate, explicit path with no reference node.
		j := slices.Index(prior.Nodes, src.Reference)
		if mode, _ := fileAction(old, j); mode != "compare" || d.Content == "" || old.Results[j].Output != d.Content || old.Results[j].After != constraints.FileDigest(d.Content) {
			return access.ErrConflict
		}
		if _, err := grants(tx, access.ObjectCheck{Point: "ssh.use", Target: scope(src.Reference)}); err != nil {
			return err
		}
		host, err := s.Freeze(ctx, tx, f.Actor, src.Reference)
		if err != nil || host != old.Frozen.Hosts[j] {
			return access.ErrConflict
		}
		if s.Protect != nil && s.Protect(ctx, tx, host, "read") != nil {
			return access.ErrDenied
		}
		policy, err := s.loadPolicy(ctx, tx, f.Actor.Space, src.Reference)
		frozen := old.Frozen.Policies[src.Reference]
		if err != nil || policy.Revision != frozen.Revision || policy.Root != frozen.Root {
			return access.ErrConflict
		}
	}
	for i, id := range d.Nodes {
		if _, err := grants(tx, access.ObjectCheck{Point: domain.Point(prior.Kind), Target: scope(id)}, access.ObjectCheck{Point: "ssh.use", Target: scope(id)}); err != nil {
			return err
		}
		if src.Mode == "reload" && s.Protect != nil && s.Protect(ctx, tx, f.Hosts[i], "write") != nil {
			return access.ErrDenied
		}
		j := slices.Index(prior.Nodes, id)
		previous, live := old.Frozen.Policies[id], f.Policies[id]
		if mode, _ := fileAction(old, j); mode != src.Mode || old.Frozen.Hosts[j] != f.Hosts[i] || previous.Revision != live.Revision || previous.Root != live.Root {
			return access.ErrConflict
		}
		v := old.Results[j]
		f.Targets[i].SourceDigest = v.After
		if src.Mode == "retry" {
			// A definite failure may itself be a version conflict. Disclose the
			// prior version and require a new preview instead of replaying it.
			f.Targets[i].SourceDigest = v.Before
		}
	}
	return nil
}

func (f snapshot) call(i int, runID string) Call {
	target := f.Targets[i]
	c := Call{
		Actor: f.Actor, Target: f.Hosts[i], Definition: f.Change.Definition, Policy: f.Policies[target.Node],
		Check: runID == "", RunID: runID, RestoreDigest: target.RestoreDigest, Before: target.Before,
	}
	if src := f.Change.FileSource; src != nil {
		if src.Mode == "compare" && c.Check || src.Mode == "reload" {
			c.Before = target.SourceDigest
		}
		if src.Mode == "reload" {
			c.ReloadPath = src.Path
		}
	}
	return c
}
