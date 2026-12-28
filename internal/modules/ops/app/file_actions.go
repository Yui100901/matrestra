package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Use the last recorded attempt, never a browser-supplied status or a
// historical event superseded by another dispatch or reconciliation.
func fileAction(r run, i int) (mode, reason string) {
	d := r.Frozen.Change.Definition
	if i < 0 || i >= len(d.Nodes) || i >= len(r.Results) || i >= len(r.Frozen.Hosts) || i >= len(r.Frozen.Targets) {
		return "", "receipt"
	}
	v, t := r.Results[i], r.Frozen.Targets[i]
	if v.Node != d.Nodes[i] || t.Node != v.Node || r.Frozen.Hosts[i].Binding.NodeID != v.Node || v.Before != t.Before {
		return "", "receipt"
	}
	switch {
	case r.Summary.Status == "running" || r.Summary.Stopped != 0:
		return "", "inactive"
	case v.Status == "unknown" || v.Status == "inflight" || v.Status == "timeout":
		return "", "unknown"
	case v.Attempt < 1 || v.Status == "pending":
		return "", "pending"
	case v.Evidence != "":
		return "", "reconciled"
	case d.Kind == "read" && v.Status == "success" && v.Exit == 0 && constraints.ValidDigest(v.After):
		return "compare", ""
	case d.Kind != "write":
		return "", "receipt"
	case v.Status == "success":
		if !writeReceipt(d, t, v, false) {
			return "", "receipt"
		}
		if !v.Changed {
			return "", "unchanged"
		}
		return "reload", ""
	case d.RestoreRun != "":
		return "", "restore"
	case v.Status == "blocked" || v.Status == "failed" && v.Exit != 0:
		if v.Before != "missing" && !constraints.ValidDigest(v.Before) {
			return "", "receipt"
		}
		return "retry", ""
	}
	return "", "receipt"
}

func sourceKind(mode string) string {
	if mode == "compare" {
		return "read"
	}
	return "write"
}

func followKind(mode string) string {
	if mode == "reload" {
		return "command"
	}
	return "write"
}

// The detail read never opens an SSH connection. A later preview and each
// dispatch repeat the live admission and compare the original identities.
func (s *Service) fileActions(ctx context.Context, tx *sql.Tx, a access.Subject, r run) []api.OpsFileAction {
	grants, err := s.GrantLookup(ctx, tx, a)
	out := make([]api.OpsFileAction, 0, len(r.Results))
	for i, v := range r.Results {
		mode, reason := fileAction(r, i)
		if reason == "" {
			if err != nil || r.Frozen.Actor != a || s.Freeze == nil {
				reason = "permission"
			} else {
				reason = s.fileExclusion(ctx, tx, grants, r, i, mode)
			}
		}
		if reason != "" {
			mode = ""
		}
		out = append(out, api.OpsFileAction{Node: v.Node, Mode: mode, Reason: reason})
	}
	return out
}

func (s *Service) fileExclusion(ctx context.Context, tx *sql.Tx, grants access.GrantLookup, r run, i int, mode string) string {
	id := r.Results[i].Node
	a := r.Frozen.Actor
	kind := followKind(mode)
	if _, err := grants(tx, access.ObjectCheck{Point: domain.Point(sourceKind(mode)), Target: scope(id)},
		access.ObjectCheck{Point: domain.Point(kind), Target: scope(id)}, access.ObjectCheck{Point: "ssh.use", Target: scope(id)}); err != nil {
		return "permission"
	}
	host, err := s.Freeze(ctx, tx, a, id)
	if err != nil || host != r.Frozen.Hosts[i] {
		return "identity"
	}
	if s.Protect != nil && (s.Protect(ctx, tx, host, kind) != nil || mode == "reload" && s.Protect(ctx, tx, host, "write") != nil) {
		return "protected"
	}
	p, err := s.loadPolicy(ctx, tx, a.Space, id)
	prior := r.Frozen.Policies[id]
	if err != nil || r.Frozen.Config != s.ConfigVersion || p.Revision != prior.Revision || p.Root != prior.Root {
		return "policy"
	}
	if mode == "reload" && len(s.catalogFor(p)) == 0 {
		return "command_disabled"
	}
	return ""
}

func (s *Service) visibleFileSource(ctx context.Context, tx *sql.Tx, a access.Subject, allow access.Filter, src *api.OpsFileSource) *api.OpsFileSource {
	if src == nil {
		return nil
	}
	old, err := load(ctx, tx, a.Space, src.Run.ID)
	if err != nil || old.Frozen.Actor != a || !visible(allow, old.Frozen.Change.Definition) {
		return nil
	}
	if old.Frozen.Change.Definition.Kind == "read" {
		read, err := s.ScopeFilter(ctx, tx, "ops.file_read")
		if err != nil || !visible(read, old.Frozen.Change.Definition) {
			return nil
		}
	}
	return src
}
