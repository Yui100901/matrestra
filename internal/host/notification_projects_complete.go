//go:build complete

package host

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (p *featurePorts) attachProjectNotifications(s *mail.Service) {
	if p.delivery == nil {
		return
	}
	s.ProjectChoices = p.projectChoices
	s.ProjectTask = p.projectTask
	p.delivery.NotifyProtection = s.ProjectResult
	if p.engine != nil {
		p.engine.NotifyAttempt = func(ctx context.Context, tx *sql.Tx, space, project, provider, id string) error {
			if !projectProvider(provider, "build") && !projectProvider(provider, "deploy") {
				return nil
			}
			return s.ProjectResult(ctx, tx, space, project, provider, id)
		}
	}
}

func projectProvider(provider, stage string) bool {
	switch stage {
	case "build":
		return provider == "delivery.shell" || provider == "containers.build" || provider == "containers.dockerfile"
	case "deploy":
		return provider == "delivery.deploy" || provider == "containers.deploy" || provider == "containers.compose"
	case "rollback":
		return provider == "delivery.deploy" || provider == "containers.compose"
	case "protection":
		return provider == "delivery.protection"
	}
	return false
}

// No event query or graph enumeration is needed to show the authorized
// project directory. The concrete graph and target are checked at delivery.
func (p *featurePorts) projectChoices(ctx context.Context, tx *sql.Tx, a access.Subject) ([]api.NotificationProject, error) {
	rt := p.delivery.Runtime
	for _, module := range []string{"projects", "delivery"} {
		if err := rt.Bus.Require(ctx, tx, module); err != nil {
			return nil, err
		}
	}
	names, err := (&projects.Service{Runtime: rt}).ProjectNames(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	enabled := func(id string) (bool, error) {
		err := rt.Bus.Require(ctx, tx, id)
		if errors.Is(err, work.ErrUnavailable) {
			return false, nil
		}
		return err == nil, err
	}
	engine, err := enabled("engine")
	if err != nil {
		return nil, err
	}
	containers, err := enabled("containers")
	if err != nil {
		return nil, err
	}
	flow := engine && p.engine != nil
	image := flow && containers && p.containers != nil
	filters := map[string]access.Filter{}
	points := []string{"delivery.read", "delivery.build", "delivery.artifacts", "delivery.protect"}
	if image {
		points = append(points, "containers.read")
	}
	for _, point := range points {
		allow, err := rt.ScopeFilter(ctx, tx, point)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable) {
			continue
		}
		if err != nil {
			return nil, err
		}
		filters[point] = allow
	}
	var out []api.NotificationProject
	for id, name := range names {
		sc := contract.Scope(id)
		can := func(point string) bool { return filters[point] != nil && filters[point](sc) }
		if !can("delivery.read") {
			continue
		}
		v := api.NotificationProject{ID: id, Name: sanitize.Redact(name)}
		images := image && can("delivery.artifacts") && can("containers.read")
		if flow && (can("delivery.build") || images) {
			v.Stages = append(v.Stages, "build")
		}
		if flow && can("delivery.artifacts") {
			v.Stages = append(v.Stages, "deploy", "rollback")
		}
		if can("delivery.protect") {
			v.Stages = append(v.Stages, "protection")
		}
		if len(v.Stages) > 0 {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b api.NotificationProject) int {
		if order := cmp.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (p *featurePorts) projectTask(ctx context.Context, tx *sql.Tx, a access.Subject, project, stage, provider, id string) (api.NotificationItem, string, error) {
	var empty api.NotificationItem
	if project == "" || id == "" || !projectProvider(provider, stage) {
		return empty, "", access.ErrDenied
	}
	v := api.NotificationItem{ProjectID: project, Target: id}
	var stamp, grant string
	var err error
	if stage != "protection" {
		if p.engine == nil {
			return empty, "", access.ErrDenied
		}
		v, stamp, err = p.engine.AutomaticAttempt(ctx, tx, a, project, provider, id)
		if err != nil {
			return empty, "", err
		}
	}
	v.Stage = stage
	if strings.HasPrefix(provider, "containers.") {
		if p.containers == nil {
			return empty, "", access.ErrDenied
		}
		v, grant, err = p.containers.ProjectTaskResult(ctx, tx, a, v, provider)
	} else {
		v, grant, err = p.delivery.ProjectTaskResult(ctx, tx, a, v, provider)
	}
	if err != nil {
		return empty, "", err
	}
	if grant == "" {
		return empty, "", access.ErrDenied
	}
	switch v.Kind {
	case "succeeded", "success":
		v.Kind, v.Level = "success", "normal"
	case "restored", "version_restored", "review":
		v.Level = "warning"
	case "failed":
		v.Level = "failure"
	default:
		return empty, "", access.ErrDenied
	}
	return v, stamp + "." + grant, nil
}
