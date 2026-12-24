package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"regexp"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// An operation is delegated by its publisher, within a binding independently
// authorized by the person who placed the resources in this instance.
type bound struct {
	Op    operation
	Facts facts
}

func (s *Service) resolve(ctx context.Context, tx *sql.Tx, space string, ref api.OperationRef) (bound, error) {
	if v := selected(ctx, tx, ref); v != nil && v.space == space && v.resolved.Op.View.Source == "APP" && v.resolved.Op.View.Ref == ref {
		return v.resolved, nil
	}
	o, err := loadOperation(ctx, tx, space, ref)
	if err != nil {
		return bound{}, err
	}
	if o.View.Disabled {
		return bound{}, access.ErrDenied
	}
	f, err := s.live(ctx, tx, space, ref.InstanceID)
	if err != nil {
		return bound{}, err
	}
	return s.boundOperation(ctx, tx, o, f)
}

func (s *Service) boundOperation(ctx context.Context, tx *sql.Tx, o operation, f facts) (bound, error) {
	if o.View.Disabled || f.Instance.View.ID != o.View.Ref.InstanceID || f.Instance.View.Revision != o.View.BindingRevision {
		return bound{}, access.ErrConflict
	}
	fresh, err := s.publish(ctx, tx, o.Actor, f, o.View)
	if err != nil {
		return bound{}, err
	}
	if fresh.Stamp != o.Stamp {
		return bound{}, access.ErrDenied
	}
	return bound{Op: o, Facts: f}, nil
}

func (s *Service) callerGrant(ctx context.Context, tx *sql.Tx, r *invocation, b bound) (string, error) {
	v, a, o := b.Facts.Instance.View, r.Caller, b.Op.View
	if r.View.Source != o.Source {
		return "", access.ErrDenied
	}
	switch o.Source {
	case "API":
		sc := contract.Scope(v)
		if a.Member.Space != r.Space || r.View.Subject != a.Member.Member {
			return "", access.ErrDenied
		}
		return s.GrantStamp(ctx, tx, a.Member, check("projects.read", projects.Scope(v.ProjectID)), check("scenes.read", sc), check("scenes.run", sc))
	case "APP":
		c := a.Client
		if s.CheckClient == nil || c.Space != r.Space || c.AppID == "" || c.Subject == "" || c.Stamp == "" || c.AppID != r.View.AppID || c.Subject != r.View.Subject {
			return "", access.ErrDenied
		}
		return c.Stamp, s.CheckClient(ctx, tx, c, o)
	case "RESOURCE_EVENT":
		if a.Event == "" || a.Event != r.View.EventID || a.Member != b.Op.Actor {
			return "", access.ErrDenied
		}
		return b.Op.Stamp, nil
	}
	return "", access.ErrDenied
}

type expansion struct {
	r       *invocation
	live    []bound
	path    map[api.OperationRef]bool
	targets map[string]bool
}

// Reserve against every possible branch before starting any of them. Count
// both child calls and physical effects, including those below a child.
func (s *Service) expand(ctx context.Context, tx *sql.Tx, x *expansion, b bound, parent, edge int) (int64, error) {
	o, v := b.Op.View, b.Facts.Instance.View
	name := o.Ref
	name.Version = 0 // revisiting a logical operation through an older version is recursion too.
	if x.path[name] || len(x.path) >= 8 || len(x.live)+len(x.targets) > 128 {
		return 0, access.ErrConflict
	}
	x.path[name] = true
	defer delete(x.path, name)
	i := len(x.live)
	c := api.SceneCall{ID: rand.Text(), Operation: o.Ref, ProjectID: v.ProjectID, Environment: v.Environment, BindingRevision: v.Revision, Source: o.Source, Kind: o.Kind, State: "pending", Targets: []api.SceneTarget{}}
	if parent < 0 {
		c.ID = x.r.View.ID
		timeout := o.TimeoutSeconds
		if o.Source == "APP" {
			timeout = min(timeout, x.r.Caller.Client.TimeoutSeconds)
			if timeout < 1 {
				return 0, access.ErrDenied
			}
		}
		c.Deadline = x.r.View.AcceptedAt + timeout*1000
		if o.Trigger != nil {
			c.Deadline = min(c.Deadline, x.r.Caller.FreshUntil)
		}
	} else {
		p := x.r.View.Calls[parent]
		if o.Source != "FLOW_CALL" || o.CallerProject != p.ProjectID {
			return 0, access.ErrDenied
		}
		c.Parent = p.ID
		c.Deadline = p.Deadline
	}
	for _, e := range o.Effects {
		if s.Actions == nil {
			return 0, work.ErrUnavailable
		}
		var ordinal int64
		for _, link := range v.Bindings {
			if e.Role != link.Role {
				continue
			}
			n := b.Facts.Resources[link.Target]
			if x.targets[n.ID] {
				return 0, access.ErrConflict
			}
			free, err := s.Actions.Available(ctx, tx, x.r.Space, n.ID)
			if err != nil {
				return 0, err
			}
			if !free {
				return 0, access.ErrConflict
			}
			x.targets[n.ID] = true
			ordinal++
			c.Targets = append(c.Targets, api.SceneTarget{ID: rand.Text(), NodeID: n.ID, Name: n.Name, Role: e.Role, Ordinal: ordinal, Action: e.Action, State: "pending"})
		}
	}
	x.live = append(x.live, b)
	x.r.View.Calls = append(x.r.View.Calls, c)
	x.r.Steps = append(x.r.Steps, step{Actor: b.Op.Actor, Parent: parent, Edge: edge})
	count := int64(len(c.Targets))
	for j, child := range o.Children {
		sub, err := s.resolve(ctx, tx, x.r.Space, child.Operation)
		if err != nil {
			return 0, err
		}
		n, err := s.expand(ctx, tx, x, sub, i, j)
		if err != nil {
			return 0, err
		}
		count += 1 + n
		if count > o.MaxExpanded {
			return 0, access.ErrConflict
		}
	}
	return count, nil
}

var requestKey = regexp.MustCompile(`^[A-Za-z0-9_:.~-]{1,128}$`)

func (s *Service) accept(ctx context.Context, tx *sql.Tx, in api.SceneInvoke, r *invocation) (bool, error) {
	s = s.checking(tx)
	if !requestKey.MatchString(in.Key) || len(in.InputsJSON) > 16384 {
		return false, access.ErrInvalid
	}
	b, err := s.resolve(ctx, tx, r.Space, in.Operation)
	if err != nil {
		return false, err
	}
	grant, err := s.callerGrant(ctx, tx, r, b)
	if err != nil {
		return false, err
	}
	r.Caller.Grant = grant
	if in.BindingRevision != b.Op.View.BindingRevision {
		return false, access.ErrConflict
	}
	if !fields.Values(b.Op.View.Inputs, []byte(in.InputsJSON)) {
		return false, access.ErrInvalid
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(in.InputsJSON), &values); err != nil {
		return false, access.ErrInvalid
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return false, err
	}
	digest := sum(raw)
	if ok, err := previous(ctx, tx, r, in, digest); ok || err != nil {
		return false, err
	}
	// Only new invocations spend quota. Billing, reservation and the first
	// durable action share a transaction. Failed reservations roll back all three.
	if r.View.Source == "APP" {
		if s.ChargeClient == nil {
			return false, access.ErrDenied
		}
		if err := s.ChargeClient(ctx, tx, r.Caller.Client); err != nil {
			return false, err
		}
	}
	r.View.ID = rand.Text()
	r.View.State = "running"
	r.View.AcceptedAt = s.Bus.Now().UnixMilli()
	x := expansion{r: r, path: map[api.OperationRef]bool{}, targets: map[string]bool{}}
	if _, err = s.expand(ctx, tx, &x, b, -1, -1); err != nil {
		return false, err
	}
	r.Steps[0].Inputs = string(raw)
	if err := reserve(ctx, tx, r, in, digest, x.live); err != nil {
		return false, err
	}
	if err := s.Bus.Audit(ctx, tx, r.trace(label(in.Operation)), "scenes.accept", "ok"); err != nil {
		return false, err
	}
	return true, s.advance(ctx, tx, r, x.live)
}

func (s *Service) Invoke(ctx context.Context, in api.SceneInvoke) (api.SceneInvocation, error) {
	var out api.SceneInvocation
	err := s.Run(ctx, "scenes.invoke", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r := invocation{Space: a.Space, Caller: caller{Member: a}, View: api.SceneInvocation{Source: "API", Subject: a.Member}}
		if _, err := s.accept(ctx, tx, in, &r); err != nil {
			return exposed(err)
		}
		var err error
		out, err = s.visible(ctx, tx, &r)
		return err
	})
	if err != nil {
		return api.SceneInvocation{}, err
	}
	return out, nil
}

// InvokeApp only accepts a verified client supplied by the control-plane
// adapter. Authorization is checked again both here and at device dispatch.
func (s *Service) InvokeApp(ctx context.Context, tx *sql.Tx, c contract.Client, in api.SceneInvoke) (api.SceneInvocation, bool, error) {
	r := invocation{Space: c.Space, Caller: caller{Client: c}, View: api.SceneInvocation{Source: "APP", AppID: c.AppID, Subject: c.Subject}}
	fresh, err := s.accept(ctx, tx, in, &r)
	if err != nil {
		return api.SceneInvocation{}, false, err
	}
	return r.View, fresh, nil
}
