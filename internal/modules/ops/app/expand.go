package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Expand is a read-only proposal. It never grants permission to connect or
// changes the user's selection. The same checks run again on confirmation.
func (s *Service) Expand(ctx context.Context, in api.OpsGroupRequest) (api.OpsExpansion, error) {
	var out api.OpsExpansion
	point := "nodes.groups"
	if len(in.Nodes) > 0 {
		if in.SnapshotID != "" || len(in.Nodes) > domain.MaxHosts {
			return out, access.ErrInvalid
		}
		point = ""
	}
	err := s.Run(ctx, "ops.expand", point, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.expand(ctx, tx, a, in)
		return err
	})
	return out, err
}

// Resolve grant sources once per writer, never across requests or effects.
// GrantLookup still checks every target scope and the current time.
func checkPoints(grants access.GrantLookup, tx *sql.Tx, id, kind string, scheduled, reconcile bool) error {
	sc := scope(id)
	checks := []access.ObjectCheck{{Point: "ops.read", Target: sc}, {Point: domain.Point(kind), Target: sc}}
	if scheduled {
		checks = append(checks, access.ObjectCheck{Point: "ops.schedule", Target: sc})
	}
	if reconcile {
		checks = append(checks, access.ObjectCheck{Point: "ops.reconcile", Target: sc})
	}
	_, err := grants(tx, checks...)
	return err
}

func (s *Service) expand(ctx context.Context, tx *sql.Tx, a access.Subject, in api.OpsGroupRequest) (api.OpsExpansion, error) {
	var out api.OpsExpansion
	point := domain.Point(in.Kind)
	if (len(in.Nodes) == 0 && !domain.ID.MatchString(in.SnapshotID)) || point == "" || point == "ops.lifecycle" && (!s.Lifecycle || in.Scheduled) {
		return out, access.ErrInvalid
	}
	if (len(in.Nodes) == 0 && s.RequireTargets == nil) || s.Candidate == nil || s.Protect == nil {
		return out, access.ErrDenied
	}
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return out, err
	}
	if _, err := s.ScopeFilter(ctx, tx, "ops.read"); err != nil {
		return out, err
	}
	var f api.FrozenGroup
	manual := len(in.Nodes) > 0
	if manual {
		unique := map[string]bool{}
		for _, id := range in.Nodes {
			if !domain.ID.MatchString(id) || unique[id] {
				return out, access.ErrInvalid
			}
			unique[id] = true
			f.Group.Members = append(f.Group.Members, api.NodePlacement{ID: id})
		}
	} else {
		var err error
		f, err = s.RequireTargets(ctx, tx, a, in.SnapshotID)
		if err != nil {
			return out, err
		}
	}
	grants, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return out, err
	}
	// The snapshot is canonically ordered by node ID. A denied alias cannot
	// displace an eligible one. Never return fingerprints or credential IDs.
	out.Group, out.Revision = f.Group.Name, f.Group.Revision
	out.Targets, out.Excluded = []api.OpsCandidate{}, []api.OpsCandidate{}
	hosts := map[string]string{}
	for _, m := range f.Group.Members {
		// Hand-picked IDs are untrusted. Do not resolve a node or disclose any
		// of its metadata before both object-level read grants are established.
		hidden := api.OpsCandidate{Node: m.ID, Reason: "permission"}
		if manual {
			if _, err := grants(tx, access.ObjectCheck{Point: "nodes.read", Target: scope(m.ID)}, access.ObjectCheck{Point: "ops.read", Target: scope(m.ID)}); err != nil {
				if !errors.Is(err, access.ErrDenied) {
					return api.OpsExpansion{}, err
				}
				out.Excluded = append(out.Excluded, hidden)
				continue
			}
		}
		n, err := s.Resolve(ctx, tx, a.Space, m.ID)
		if manual && (err != nil || n.Retired || n.ID != m.ID || n.Kind != "server") {
			out.Excluded = append(out.Excluded, hidden)
			continue
		}
		if err != nil {
			return api.OpsExpansion{}, err
		}
		if n.Retired || n.ID != m.ID || !manual && n.Revision != m.Revision {
			return api.OpsExpansion{}, access.ErrConflict
		}
		v := api.OpsCandidate{Node: n.ID, Name: n.Name, NodeRevision: n.Revision}
		if n.Kind != "server" {
			v.Reason = "not_server"
		} else if err = checkPoints(grants, tx, n.ID, in.Kind, in.Scheduled, false); err != nil {
			if !errors.Is(err, access.ErrDenied) {
				return api.OpsExpansion{}, err
			}
			v.Reason = "permission"
		} else {
			t, reason, err := s.Candidate(ctx, tx, a, n.ID)
			pin := t.Binding.Trusted.Fingerprint
			switch {
			case err != nil:
				if reason == "" || !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
					return api.OpsExpansion{}, err
				}
				v.Reason = reason
			case t.Binding.NodeID != n.ID || t.Binding.NodeRevision != n.Revision || pin == "":
				return api.OpsExpansion{}, access.ErrConflict
			default:
				if err = s.Protect(ctx, tx, t, in.Kind); err != nil {
					if !errors.Is(err, access.ErrDenied) {
						return api.OpsExpansion{}, err
					}
					v.Reason = "production"
				} else if first, ok := hosts[pin]; ok {
					v.Reason, v.DuplicateOf = "duplicate", first
				} else {
					hosts[pin] = n.ID
				}
			}
		}
		if v.Reason == "" {
			out.Targets = append(out.Targets, v)
		} else {
			out.Excluded = append(out.Excluded, v)
		}
	}
	out.TooMany = len(out.Targets) > domain.MaxHosts
	return out, nil
}

// Reordering is explicit. Neither an omitted nor an extra host may slip
// into a group-derived plan, including when an exclusion changes.
func (s *Service) exclusions(ctx context.Context, tx *sql.Tx, a access.Subject, d api.OpsDefinition) ([]api.OpsCandidate, error) {
	v, err := s.expand(ctx, tx, a, api.OpsGroupRequest{SnapshotID: d.SnapshotID, Kind: d.Kind, Scheduled: d.Cron != ""})
	if err != nil {
		return nil, err
	}
	if v.TooMany || len(v.Targets) != len(d.Nodes) {
		return nil, access.ErrConflict
	}
	for _, t := range v.Targets {
		if !slices.Contains(d.Nodes, t.Node) {
			return nil, access.ErrConflict
		}
	}
	return v.Excluded, nil
}
