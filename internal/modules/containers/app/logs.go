package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func ServerLogTarget(ctx context.Context, tx *sql.Tx, space, target string) (api.DeployConfig, error) {
	id, ok := strings.CutPrefix(target, serverPrefix)
	if !ok || !object.MatchString(id) {
		return api.DeployConfig{}, access.ErrInvalid
	}
	v, err := serverSetting(ctx, tx, space, id)
	if err != nil || !v.Config.Enabled {
		return api.DeployConfig{}, access.ErrDenied
	}
	return api.DeployConfig{ID: target, Revision: v.Config.Revision, Machine: api.ProjectUse{Target: id}}, nil
}

// LogChecks is the viewer's read scope. The collector separately needs the
// current SSH, vault and project reference grants checked by bind.
func LogChecks(v api.DeployConfig) []access.ObjectCheck {
	node := nodes.Scope(api.Node{ID: v.Machine.Target, Kind: "server"})
	if v.ProjectID == "" {
		return []access.ObjectCheck{{Point: "nodes.read", Target: node}, {Point: "ssh.read", Target: node}, {Point: "containers.read", Target: node}}
	}
	return append(projectChecks(v.ProjectID), access.ObjectCheck{Point: "nodes.read", Target: node})
}

type LogReader struct {
	service *Service
	b       binding
	policy  Policy
	id      string
	stamp   string
}

// FreezeLogs is transaction-local. Registration and discovery never connect
// to a daemon or reveal whether it contains a particular container.
func (s *Service) FreezeLogs(ctx context.Context, tx *sql.Tx, a access.Subject, v api.DeployConfig, id string) (LogReader, error) {
	if !engine.ValidLogSelector(id) {
		return LogReader{}, access.ErrInvalid
	}
	ref := api.ContainerTarget{ProjectID: v.ProjectID, TargetID: v.ID, Revision: v.Revision}
	b, p, err := s.bind(ctx, tx, a, ref, "containers.read", api.GraphRef{}, false)
	if err != nil || b.Machine.Binding.NodeID != v.Machine.Target {
		return LogReader{}, access.ErrDenied
	}
	raw, err := json.Marshal([]any{"container-logs-v1", b, id})
	if err != nil {
		return LogReader{}, err
	}
	return LogReader{service: s, b: b, policy: p, id: id, stamp: domain.Sum(raw)}, nil
}

func (r LogReader) Identity() string { return r.stamp }

// The host guard re-freezes this binding and the source in the same
// transaction on every check, including before and after the engine read.
func (r LogReader) Read(ctx context.Context, pos engine.LogPosition, guard Guard) (engine.LogPage, error) {
	if r.service == nil || guard == nil {
		return engine.LogPage{}, access.ErrDenied
	}
	var page engine.LogPage
	err := r.service.Connect(ctx, r.b.Actor, r.b.Machine, r.policy, guard, func(c Engine) error {
		var err error
		page, err = c.Logs(ctx, r.id, pos)
		return err
	})
	if err != nil {
		return engine.LogPage{}, err
	}
	return page, nil
}
