package engine

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type composeRun struct {
	client  *Client
	plan    ComposePlan
	digest  string
	network string
	volumes map[string]string
	steps   []*composeSwitch
}

type composeSwitch struct {
	spec                            ComposeService
	target                          Target
	request                         composeLaunch
	runtime                         domain.Runtime
	name, next, backup, user, stamp string
	previous                        ComposeInstance
	old                             composeView
	stopped                         string
	id, fixed, active               string
	touched                         bool
}

func (r *composeRun) check(ctx context.Context) error {
	if r.client.guard == nil {
		return ErrEndpoint
	}
	if err := r.client.guard(ctx); err != nil {
		return err
	}
	return r.client.check(ctx)
}

func (r *composeRun) prepare(ctx context.Context) error {
	if err := r.check(ctx); err != nil {
		return err
	}
	prior := make(map[string]ComposeInstance)
	for _, v := range r.plan.Previous {
		prior[v.Service] = v
	}
	health := make(map[string]bool)
	for i, svc := range r.plan.Services {
		name := svc.name(r.plan.Stack)
		prefix := "matrestra-compose-" + strings.ToLower(r.plan.Operation) + "-" + strconv.Itoa(i)
		t := Target{Operation: r.plan.Operation, Name: name, Digest: svc.Image, RuntimeUser: r.plan.RuntimeUser}
		img, err := r.client.InspectImage(ctx, svc.Image)
		if err != nil {
			return err
		}
		if len(img.Config.Entrypoint)+len(img.Config.Cmd) == 0 {
			return ErrUnsafe
		}
		_, mounts, _ := svc.launch().parse()
		for path := range img.Config.Volumes {
			if !slices.ContainsFunc(mounts, func(m domain.Mount) bool { return m.Destination == path }) {
				return ErrUnsafe
			}
		}
		for k := range img.Config.Labels {
			if strings.HasPrefix(k, "io.matrestra.") || strings.HasPrefix(k, "com.docker.compose.") {
				return ErrUnsafe
			}
		}
		for dep, condition := range svc.Depends {
			if condition == "service_healthy" && !health[dep] {
				return ErrUnsafe
			}
		}
		if h := img.Config.Healthcheck; h != nil && len(h.Test) > 0 && h.Test[0] != "NONE" {
			if len(h.Test) < 2 || h.Test[0] != "CMD" && h.Test[0] != "CMD-SHELL" {
				return ErrUnsafe
			}
			health[svc.Name] = true
		}
		user := t.RuntimeUser
		if user == "" {
			user = img.Config.User
		}
		r.steps = append(r.steps, &composeSwitch{spec: svc, target: t, runtime: img.Config.Runtime, name: name,
			next: prefix + "-next", backup: prefix + "-old", user: user, previous: prior[svc.Name]})
	}
	return nil
}

// Resolve all names before creating any candidate. Seeing even one member of
// this operation forces a read-only reconciliation of the entire stack.
func (r *composeRun) inspectStack(ctx context.Context, lookup bool) (bool, error) {
	seen := 0
	old := map[string]bool{}
	for _, s := range r.steps {
		if !r.client.available(ctx, s.next) || !r.client.available(ctx, s.backup) {
			return true, ErrConflict
		}
		v, err := r.observe(ctx, s, s.name)
		if errors.Is(err, ErrMissing) && s.previous.ID == "" {
			continue
		}
		if err != nil || v.Name != s.name {
			return lookup || seen > 0, ErrConflict
		}
		if v.Config.Labels[ownerKey] == r.plan.Operation {
			s.id = v.ID
			seen++
			continue
		}
		if s.previous.ID == "" || v.instance() != s.previous {
			return lookup || seen > 0, ErrConflict
		}
		s.old = v
		old[v.ID] = true
	}
	if lookup || seen > 0 {
		if seen != len(r.steps) {
			return true, ErrConflict
		}
		return true, nil
	}
	return false, r.members(ctx, old)
}

func (r *composeRun) create(ctx context.Context, s *composeSwitch) error {
	if !r.client.available(ctx, s.next) || !r.client.available(ctx, s.backup) {
		return ErrConflict
	}
	_, stamp, err := r.client.launchSpec(ctx, s.target, s.spec.launch())
	if err != nil || stamp != s.stamp {
		return ErrConflict
	}
	var reply struct{ ID string }
	route := "/containers/create?name=" + url.QueryEscape(s.next) + "&platform=" + url.QueryEscape(r.client.host.Platform)
	if r.client.change(ctx, "POST", route, s.request, &reply) != nil || !domain.ContainerID.MatchString(reply.ID) {
		// A lost create response gives us no trustworthy ID to compensate.
		return ErrComposeUncertain
	}
	s.id = reply.ID
	v, err := r.candidate(ctx, s)
	if err != nil || v.Name != s.next || v.State.Status != "created" {
		return ErrComposeUncertain
	}
	s.fixed = v.fixed
	return nil
}

func (r *composeRun) running(ctx context.Context, s *composeSwitch) (ComposeInstance, error) {
	v, err := r.candidate(ctx, s)
	if err != nil || v.Name != s.name || v.health() == "" || s.active != "" && s.active != v.revision {
		return ComposeInstance{}, ErrHealth
	}
	if s.previous.Operation == r.plan.Operation && v.instance() != s.previous {
		return ComposeInstance{}, ErrConflict
	}
	return v.instance(), nil
}

func (r *composeRun) activate(ctx context.Context, s *composeSwitch) error {
	for _, dep := range r.steps {
		if condition, ok := s.spec.Depends[dep.spec.Name]; ok {
			instance, err := r.running(ctx, dep)
			if err != nil || condition == "service_healthy" && instance.Health != "healthy" {
				return ErrHealth
			}
		}
	}
	candidate, err := r.candidate(ctx, s)
	if err != nil || candidate.Name != s.next || candidate.State.Status != "created" {
		return ErrConflict
	}
	if s.old.ID != "" {
		old, err := r.observe(ctx, s, s.old.ID)
		if err != nil || old.instance() != s.previous || !r.client.available(ctx, s.backup) {
			return ErrProcessChanged
		}
		s.touched = true
		if err = r.client.ensureStopped(ctx, old.container); err != nil {
			return err
		}
		v, err := r.before(ctx, s, s.name)
		if err != nil {
			return err
		}
		if err = r.client.rename(ctx, v.ID, s.backup); err != nil {
			return err
		}
		v, err = r.before(ctx, s, s.backup)
		if err != nil {
			return err
		}
		s.stopped = v.revision
	}
	if err = r.client.rename(ctx, s.id, s.name); err != nil {
		return err
	}
	candidate, err = r.candidate(ctx, s)
	if err != nil || candidate.Name != s.name || candidate.State.Status != "created" {
		return ErrConflict
	}
	if err = r.start(ctx, candidate); err != nil {
		return err
	}
	live, err := r.running(ctx, s)
	if err != nil {
		return err
	}
	s.active = live.Configuration
	return nil
}

// confirm checks the exact active set twice: before removing any stopped
// predecessor, then again after every removal has been independently proven.
func (r *composeRun) confirm(ctx context.Context, backups bool) (ComposeReceipt, error) {
	if err := r.resources(ctx, false); err != nil {
		return ComposeReceipt{}, err
	}
	out := ComposeReceipt{Configuration: r.digest}
	ids := map[string]bool{}
	for _, s := range r.steps {
		v, err := r.running(ctx, s)
		if err != nil || ids[v.ID] || !r.client.available(ctx, s.next) {
			return ComposeReceipt{}, ErrConflict
		}
		if _, err = r.client.InspectImage(ctx, s.spec.Image); err != nil {
			return ComposeReceipt{}, err
		}
		out.Instances = append(out.Instances, v)
		ids[v.ID] = true
		if backups && s.old.ID != "" {
			if _, err = r.before(ctx, s, s.backup); err != nil {
				return ComposeReceipt{}, err
			}
			ids[s.old.ID] = true
		} else {
			if !r.client.available(ctx, s.backup) {
				return ComposeReceipt{}, ErrConflict
			}
			if old := s.previous.ID; old != "" && old != v.ID && !r.client.available(ctx, old) {
				return ComposeReceipt{}, ErrConflict
			}
		}
	}
	if err := r.members(ctx, ids); err != nil {
		return ComposeReceipt{}, err
	}
	if err := r.check(ctx); err != nil {
		return ComposeReceipt{}, err
	}
	return out, nil
}

// Compose uses only the authenticated Engine API behind this client. A lookup
// never starts, creates, removes or renames a container. All changes, including
// rollback, pass through Client.change and its per-request lease and daemon guard.
func (c *Client) Compose(ctx context.Context, p ComposePlan, lookup bool) (ComposeReceipt, error) {
	if !p.Valid() {
		return ComposeReceipt{}, ErrUnsafe
	}
	r := composeRun{client: c, plan: p, digest: p.Digest(), volumes: map[string]string{}}
	if err := r.prepare(ctx); err != nil {
		if lookup {
			return ComposeReceipt{}, ErrComposeUncertain
		}
		return ComposeReceipt{}, err
	}
	verify, err := r.inspectStack(ctx, lookup)
	if err == nil {
		err = r.resources(ctx, !verify)
	}
	if err == nil {
		err = r.requests(ctx)
	}
	if verify {
		if err == nil {
			if v, e := r.confirm(ctx, false); e == nil {
				return v, nil
			}
		}
		return ComposeReceipt{}, ErrComposeUncertain
	}
	if err != nil {
		return ComposeReceipt{}, err
	}
	for _, s := range r.steps {
		if err = r.create(ctx, s); err != nil {
			return r.rollback(ctx, err)
		}
	}
	if err = r.resources(ctx, false); err != nil {
		return r.rollback(ctx, err)
	}
	if err = r.members(ctx, r.ids()); err != nil {
		return r.rollback(ctx, err)
	}
	for _, s := range r.steps {
		if err = r.activate(ctx, s); err != nil {
			return r.rollback(ctx, err)
		}
	}
	receipt, err := r.confirm(ctx, true)
	if err != nil {
		return r.rollback(ctx, err)
	}
	if len(p.Previous) == 0 {
		return receipt, nil
	}
	// No rollback after the first irreversible cleanup. Leave any outstanding
	// predecessor intact for reconciliation on lost authority or uncertain I/O.
	for _, s := range slices.Backward(r.steps) {
		if s.old.ID == "" {
			continue
		}
		if _, err = r.running(ctx, s); err != nil {
			return ComposeReceipt{}, ErrComposeUncertain
		}
		old, e := r.before(ctx, s, s.backup)
		if e != nil || r.remove(ctx, s, old) != nil {
			return ComposeReceipt{}, ErrComposeUncertain
		}
	}
	if receipt, err = r.confirm(ctx, false); err != nil {
		return ComposeReceipt{}, ErrComposeUncertain
	}
	return receipt, nil
}
