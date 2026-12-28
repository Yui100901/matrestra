package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type composeClient interface {
	Compose(context.Context, engine.ComposePlan, bool) (engine.ComposeReceipt, error)
}

type composeEnvironment interface {
	ResolveComposeEnvironment(context.Context, *sql.Tx, access.Subject, api.ContainerTarget, api.GraphRef, []api.GraphPort, []api.GraphEnvironmentSource) (map[string]string, string, error)
}

func currentStack(ctx context.Context, tx *sql.Tx, b binding, name string) (string, []engine.ComposeInstance, error) {
	var raw []byte
	var prior, target, stage string
	err := tx.QueryRowContext(ctx, "SELECT operation_id,instances,target_id,stage FROM containers_stacks WHERE space_id=? AND project_id=? AND engine=? AND name=?", b.Actor.Space, b.Host.ProjectID, b.Host.Engine, name).Scan(&prior, &raw, &target, &stage)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	// A second target on the same engine must never adopt a live stack,
	// especially when that alias has weaker release permissions.
	if target != b.Host.TargetID || stage != b.Host.Stage {
		return "", nil, access.ErrDenied
	}
	var instances []engine.ComposeInstance
	if json.Unmarshal(raw, &instances) != nil || len(instances) == 0 || prior == "" {
		return "", nil, access.ErrConflict
	}
	for _, v := range instances {
		if v.Operation != prior {
			return "", nil, access.ErrConflict
		}
	}
	return prior, instances, nil
}

func (s *Service) stackPlan(ctx context.Context, tx *sql.Tx, t contract.Task, b binding, args map[string]string) (engine.ComposePlan, string, string, error) {
	var none engine.ComposePlan
	source, ok := s.Delivery.(composeEnvironment)
	if !ok || !b.Compose || b.ControlStamp == "" {
		return none, "", "", access.ErrDenied
	}
	m, err := getManifest(ctx, tx, b.Actor.Space, api.ComposeRef{ProjectID: b.Host.ProjectID, ID: args["definition"]})
	if err != nil {
		return none, "", "", err
	}
	prior, instances, err := currentStack(ctx, tx, b, m.Name)
	if err != nil {
		return none, "", "", err
	}
	env, revision, err := source.ResolveComposeEnvironment(ctx, tx, t.Actor, b.Host.ContainerTarget, b.Graph, t.Ports, t.Environment)
	if err != nil {
		return none, "", "", err
	}
	plan, err := resolveCompose(m, args, env, t.Job.ID, b.RuntimeUser, instances)
	return plan, prior, revision, err
}

func (s *Service) prepareCompose(ctx context.Context, tx *sql.Tx, t contract.Task, o *operation, args map[string]string) error {
	if err := s.withControl(ctx, tx, &o.Binding); err != nil {
		return err
	}
	plan, prior, revision, err := s.stackPlan(ctx, tx, t, o.Binding, args)
	if err != nil {
		return err
	}
	o.Name, o.Digest = plan.Stack, plan.Digest()
	o.Compose = &api.ComposeRelease{ManifestID: args["definition"], Previous: prior, Services: []api.ComposeStatus{}}
	for _, v := range plan.Services {
		name := v.Container
		if name == "" {
			name = plan.Stack + "-" + v.Name + "-1"
		}
		o.Compose.Services = append(o.Compose.Services, api.ComposeStatus{Service: v.Name, Name: name, Image: v.Image})
	}
	o.ComposeRevision = revision
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	defer clear(raw)
	o.Options = s.box.Seal(nil, nil, raw, contextData(*o))
	return nil
}

// Guard both the actual graph attempt and the current project settings on
// every remote change. The old record cannot be swapped while streaming.
func (s *Service) guardCompose(ctx context.Context, tx *sql.Tx, t contract.Task, o operation) error {
	if o.Compose == nil || o.Job != t.Job.ID || o.ID != t.Job.ID {
		return access.ErrDenied
	}
	args := map[string]string{}
	for _, item := range t.Inputs {
		args[item.Name] = item.Value
	}
	p, prior, rev, err := s.stackPlan(ctx, tx, t, o.Binding, args)
	if err != nil {
		return err
	}
	if p.Digest() != o.Digest || o.Name != p.Stack || o.Compose.Previous != prior || o.ComposeRevision != rev || o.Compose.ManifestID != args["definition"] {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) openCompose(o operation) (engine.ComposePlan, error) {
	var p engine.ComposePlan
	if o.Kind != "compose" || o.Compose == nil || o.Binding.ControlStamp == "" || !o.Binding.Compose || o.Binding.Permission != "containers.image" {
		return p, access.ErrDenied
	}
	raw, err := s.box.Open(nil, nil, o.Options, contextData(o))
	if err != nil {
		return p, access.ErrDenied
	}
	defer clear(raw)
	if json.Unmarshal(raw, &p) != nil || !p.Valid() || p.Digest() != o.Digest || p.Operation != o.ID || p.Project != o.ProjectID || p.Stack != o.Name || p.RuntimeUser != o.Binding.RuntimeUser || len(o.Compose.Services) != len(p.Services) {
		return engine.ComposePlan{}, access.ErrConflict
	}
	return p, nil
}

func (s *Service) dispatchCompose(ctx context.Context, c Engine, o *operation, lookup bool) error {
	client, ok := c.(composeClient)
	if !ok {
		return access.ErrDenied
	}
	p, err := s.openCompose(*o)
	if err != nil {
		return err
	}
	receipt, err := client.Compose(ctx, p, lookup)
	if err != nil {
		if !lookup && errors.Is(err, engine.ErrRestored) && (len(p.Previous) > 0 || len(receipt.Instances) > 0) {
			if !restoredInstances(p.Previous, receipt.Instances) {
				return engine.ErrComposeUncertain
			}
			o.ComposeInstances = receipt.Instances
		}
		return err
	}
	if !stackReceipt(p, receipt) {
		return engine.ErrComposeUncertain
	}
	o.ComposeInstances = receipt.Instances
	o.Configuration = receipt.Configuration
	o.Health = "running"
	for i, v := range receipt.Instances {
		o.Compose.Services[i] = api.ComposeStatus{Service: v.Service, Name: v.Name, Image: v.Image, ContainerID: v.ID, Health: v.Health}
	}
	return nil
}

func stackReceipt(plan engine.ComposePlan, r engine.ComposeReceipt) bool {
	if len(r.Instances) != len(plan.Services) || r.Configuration != plan.Digest() {
		return false
	}
	for i, v := range r.Instances {
		svc := plan.Services[i]
		if v.Operation != plan.Operation || v.Service != svc.Name || v.Image != svc.Image {
			return false
		}
	}
	plan.Previous = r.Instances
	return plan.Valid()
}

// On rollback the old IDs and owners remain fixed. A verified restart can
// legitimately change the process generation and health measurement.
func restoredInstances(old, fresh []engine.ComposeInstance) bool {
	if len(old) == 0 || len(old) != len(fresh) {
		return false
	}
	for i, v := range old {
		n := fresh[i]
		if !domain.Digest(n.Configuration) || (n.Health != "healthy" && n.Health != "running") {
			return false
		}
		v.Configuration, v.Health = n.Configuration, n.Health
		if v != n {
			return false
		}
	}
	return true
}

func (s *Service) recordStack(ctx context.Context, tx *sql.Tx, o operation, restored bool) error {
	plan, err := s.openCompose(o)
	if err != nil {
		return err
	}
	prior, old, err := currentStack(ctx, tx, o.Binding, o.Name)
	if err != nil {
		return err
	}
	if prior != o.Compose.Previous || !slices.Equal(old, plan.Previous) {
		return access.ErrConflict
	}
	next := o.ID
	if restored {
		if !restoredInstances(old, o.ComposeInstances) {
			return access.ErrConflict
		}
		next = prior
	} else if !stackReceipt(plan, engine.ComposeReceipt{Configuration: o.Configuration, Instances: o.ComposeInstances}) {
		return access.ErrConflict
	}
	raw, err := json.Marshal(o.ComposeInstances)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO containers_stacks(space_id,project_id,engine,name,operation_id,instances,target_id,stage) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,project_id,engine,name) DO UPDATE SET operation_id=excluded.operation_id,instances=excluded.instances`, o.Binding.Actor.Space, o.ProjectID, o.Host.Engine, o.Name, next, raw, o.Host.TargetID, o.Host.Stage)
	return err
}
