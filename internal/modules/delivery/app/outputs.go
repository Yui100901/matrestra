package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func productUse(port string) bool {
	_, named := api.PortProduct(port)
	return named || port == "artifact" || port == "secondary"
}

func missingOutputs(p api.BuildProfile, uses []contract.OutputUse) []api.GraphIssue {
	if len(uses) == 0 {
		return nil
	}
	ports := domain.OutputPorts(p)
	aliases := domain.OutputAliases(p)
	var issues []api.GraphIssue
	for _, use := range uses {
		if !productUse(use.Port) || ports[use.Port] != "" {
			continue
		}
		// Old build-only templates included an optional alias even when
		// the profile never exported that slot.
		if use.Optional && (use.Port == "artifact" && aliases.Artifact == "" || use.Port == "secondary" && aliases.Secondary == "") {
			continue
		}
		issues = append(issues, api.GraphIssue{Node: use.Node, Field: "inputs." + use.Input, Reason: "构建配置不再提供产物 " + use.Port + "，请在此输入重新选择具名产物"})
	}
	return issues
}

// Validate only visible, constant pins here. Entry parameters are resolved
// at dispatch and receive the same binding check before the script runs.
func (s *Service) CheckBuildOutputs(ctx context.Context, tx *sql.Tx, a access.Subject, n api.GraphNode, uses []contract.OutputUse) []api.GraphIssue {
	products := false
	for _, u := range uses {
		products = products || productUse(u.Port)
	}
	if !products {
		return nil
	}
	var ref string
	for _, in := range n.Inputs {
		if in.Name == "profile" && in.Value != nil {
			ref = *in.Value
		}
	}
	if ref == "" {
		return nil
	}
	unavailable := []api.GraphIssue{{Node: n.ID, Field: "inputs.profile", Reason: "构建配置版本不可用，请重新选择有权查看的配置并核对下游产物"}}
	p, ok := s.visibleBuild(ctx, tx, a, ref)
	if !ok {
		return unavailable
	}
	return missingOutputs(p, uses)
}

func (s *Service) visibleBuild(ctx context.Context, tx *sql.Tx, a access.Subject, ref string) (api.BuildProfile, bool) {
	id, rev, ok := domain.Version(ref)
	if !ok {
		return api.BuildProfile{}, false
	}
	saved, err := currentProfile(ctx, tx, a.Space, id)
	if err != nil || saved.Definition.Revision != rev {
		return api.BuildProfile{}, false
	}
	p := saved.Definition
	if _, err := s.authorize(ctx, tx, a, p.ProjectID, ""); err != nil {
		return api.BuildProfile{}, false
	}
	scope := projects.Scope(p.ProjectID)
	if s.Demand(ctx, tx, "delivery.build", scope) != nil && s.Demand(ctx, tx, "delivery.configure", scope) != nil {
		return api.BuildProfile{}, false
	}
	if s.Use == nil || s.Use(ctx, tx, a, p.Machine) != nil {
		return api.BuildProfile{}, false
	}
	return p, true
}

// One request for the pins in a single draft. Never include scripts, SSH
// bindings, run data or a distinction between missing and invisible pins.
func (s *Service) BuildProducts(ctx context.Context, q api.BuildProductQuery) ([]api.BuildProductSet, error) {
	out := []api.BuildProductSet{}
	err := s.LocalRead(ctx, "delivery.builds", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(q.Profiles) > 256 {
			return access.ErrInvalid
		}
		seen := map[string]bool{}
		for _, ref := range q.Profiles {
			if seen[ref] {
				continue
			}
			seen[ref] = true
			p, ok := s.visibleBuild(ctx, tx, a, ref)
			if !ok {
				continue
			}
			out = append(out, api.BuildProductSet{Profile: ref, Aliases: domain.OutputAliases(p), Products: append([]api.BuildProduct{}, p.Products...)})
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
