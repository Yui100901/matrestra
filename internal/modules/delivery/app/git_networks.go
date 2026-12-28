package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const gitNetworkAction = "delivery.git_networks_apply"

func (s *Service) gitNetworks(ctx context.Context, tx *sql.Tx, space string) (api.GitNetworks, error) {
	p := api.GitNetworks{Networks: []string{}, Installed: []string{}}
	if s.GitSSH != nil {
		for _, n := range s.GitSSH.Installed {
			p.Installed = append(p.Installed, n.String())
		}
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT revision,networks FROM delivery_git_networks WHERE space_id=?", space).Scan(&p.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p.Networks); err != nil {
		return p, err
	}
	if _, err = gitstore.PrivateNetworks(p.Networks); err != nil {
		return p, access.ErrDenied
	}
	return p, nil
}

func (s *Service) gitPolicy(ctx context.Context, tx *sql.Tx, space string) (gitstore.SSHPolicy, error) {
	p, err := s.gitNetworks(ctx, tx, space)
	return gitstore.SSHPolicy{Revision: p.Revision, Networks: strings.Join(p.Networks, ",")}, err
}

func (s *Service) GitNetworks(ctx context.Context) (api.GitNetworks, error) {
	var out api.GitNetworks
	err := s.Run(ctx, "delivery.git_networks", "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return access.ErrDenied
		}
		var err error
		out, err = s.gitNetworks(ctx, tx, a.Space)
		return err
	})
	if err != nil {
		return api.GitNetworks{}, err
	}
	return out, nil
}

type gitNetworkPlan struct {
	Current         api.GitNetworks
	SourcesRevision int64
	Stamp           string
	Impact          api.GitNetworkImpact
}

func (s *Service) planGitNetworks(ctx context.Context, tx *sql.Tx, a access.Subject, in api.GitNetworkChange) (gitNetworkPlan, error) {
	var plan gitNetworkPlan
	if s.Bus.Require(ctx, tx, "delivery") != nil || s.GitSSH == nil {
		return plan, access.ErrDenied
	}
	current, err := s.gitNetworks(ctx, tx, a.Space)
	if err != nil {
		return plan, err
	}
	if current.Revision != in.Revision {
		return plan, access.ErrConflict
	}
	old, err := gitstore.PrivateNetworks(current.Networks)
	if err != nil {
		return plan, access.ErrInvalid
	}
	next, err := gitstore.PrivateNetworks(in.Networks)
	if err != nil {
		return plan, access.ErrInvalid
	}
	plan.Current = current
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM delivery_settings WHERE space_id=?),0)", a.Space).Scan(&plan.SourcesRevision); err != nil {
		return plan, err
	}
	plan.Stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "platform.modules"})
	if err != nil {
		return plan, err
	}
	impact := api.GitNetworkImpact{Networks: []string{}, Added: []string{}, Removed: []string{}, Overlaps: []string{}, Sources: []api.GitNetworkSource{}}
	installed := s.GitSSH.Installed
	for _, n := range next {
		impact.Networks = append(impact.Networks, n.String())
		if !slices.Contains(old, n) {
			impact.Added = append(impact.Added, n.String())
		}
		if slices.ContainsFunc(installed, n.Overlaps) {
			impact.Overlaps = append(impact.Overlaps, n.String())
		}
	}
	for _, n := range old {
		if !slices.Contains(next, n) {
			impact.Removed = append(impact.Removed, n.String())
		}
	}
	if len(impact.Added)+len(impact.Removed) == 0 {
		return plan, access.ErrInvalid
	}
	// Use the recorded address only, without network calls inside the writer.
	// Preview only names and addresses visible to the project source manager.
	rows, err := tx.QueryContext(ctx, "SELECT project_id,name,address FROM delivery_origins WHERE space_id=? AND enabled=1 AND fingerprint<>'' ORDER BY name", a.Space)
	if err != nil {
		return plan, err
	}
	defer rows.Close()
	for rows.Next() {
		var project string
		var effect api.GitNetworkSource
		if err = rows.Scan(&project, &effect.Name, &effect.Address); err != nil {
			return plan, err
		}
		ip, err := netip.ParseAddr(effect.Address)
		if err != nil {
			return plan, access.ErrInvalid
		}
		before, after := gitstore.Covers(old, ip), gitstore.Covers(next, ip)
		if before == after {
			continue
		}
		p, err := s.authorize(ctx, tx, a, project, "delivery.sources")
		if errors.Is(err, access.ErrDenied) || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return plan, err
		}
		effect.Project = p.Name
		switch {
		case gitstore.Covers(installed, ip):
			effect.Effect = "preset"
		case after:
			effect.Effect = "allow"
		default:
			effect.Effect = "deny"
		}
		impact.Sources = append(impact.Sources, effect)
	}
	plan.Impact = impact
	return plan, rows.Err()
}

func (s *Service) PreviewGitNetworks(ctx context.Context, in api.GitNetworkChange) (api.GitNetworkImpact, error) {
	var out api.GitNetworkImpact
	ticket, err := s.Acknowledge(ctx, gitNetworkAction, "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		plan, err := s.planGitNetworks(ctx, tx, a, in)
		if err != nil {
			return nil, err
		}
		out = plan.Impact
		return plan, nil
	})
	if err != nil {
		return api.GitNetworkImpact{}, err
	}
	out.Token = ticket.Token
	return out, nil
}

func (s *Service) ApplyGitNetworks(ctx context.Context, in api.GitNetworkChange) (api.GitNetworks, error) {
	var out api.GitNetworks
	err := s.Run(ctx, gitNetworkAction, "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		plan, err := s.planGitNetworks(ctx, tx, a, in)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, gitNetworkAction, plan); err != nil {
			return err
		}
		out = plan.Current
		out.Revision++
		out.Networks = plan.Impact.Networks
		raw, err := json.Marshal(out.Networks)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delivery_git_networks(space_id,revision,networks) VALUES(?,?,?)
 ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,networks=excluded.networks`, a.Space, out.Revision, raw); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, gitNetworkAction, strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.GitNetworks{}, err
	}
	return out, nil
}
