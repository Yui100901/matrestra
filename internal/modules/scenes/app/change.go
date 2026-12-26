package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type decision struct {
	Impact api.SceneImpact
	Actor  access.Subject
	Stamp  string
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SceneChange) (decision, error) {
	d, err := s.evaluate(ctx, tx, a, c)
	if err != nil {
		return decision{}, exposed(err)
	}
	x := &d.Impact
	switch c.Action {
	case "template":
		// Immutable versions never move existing instances.
	case "bind":
		if x.Previous != nil {
			old := *x.Previous.Instance
			old.Name = c.Instance.Name
			x.Confirmation = len(x.Affected) > 0 || !reflect.DeepEqual(old, *c.Instance)
		}
	case "publish":
		x.Confirmation = true
		x.Verification = c.Operation.Source == "APP" || c.Operation.Source == "RESOURCE_EVENT"
	default:
		x.Confirmation = true
	}
	return d, nil
}

func (s *Service) evaluate(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SceneChange) (decision, error) {
	d := decision{Actor: a, Impact: api.SceneImpact{Next: c, Added: []api.SceneBinding{}, Removed: []api.SceneBinding{}, Affected: []api.OperationRef{}}}
	x := &d.Impact
	switch c.Action {
	case "template":
		if c.Template == nil || c != (api.SceneChange{Action: c.Action, Template: c.Template}) {
			return d, access.ErrInvalid
		}
		v := *c.Template
		var err error
		d.Stamp, err = s.define(ctx, tx, a, v)
		if err != nil {
			return d, err
		}
		if v.ID != "" {
			var latest int64
			if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM scene_templates WHERE space_id=? AND id=? AND project_id=?", a.Space, v.ID, v.ProjectID).Scan(&latest); err != nil {
				return d, err
			}
			if latest == 0 || v.Version != latest {
				return d, access.ErrConflict
			}
			old, err := template(ctx, tx, a.Space, v.ID, latest)
			if err != nil {
				return d, err
			}
			x.Previous = &api.SceneChange{Action: "template", Template: &old}
		} else if v.Version != 0 {
			return d, access.ErrInvalid
		}
		v.Version++
		x.Next.Template = &v
	case "bind", "retire":
		if c.Instance == nil || c != (api.SceneChange{Action: c.Action, Instance: c.Instance}) {
			return d, access.ErrInvalid
		}
		v := *c.Instance
		var previous api.SceneInstance
		if v.ID != "" {
			old, err := loadInstance(ctx, tx, a.Space, v.ID)
			if err != nil {
				return d, err
			}
			previous = old.View
			if v.ProjectID != previous.ProjectID || v.Environment != previous.Environment || previous.Disabled || previous.Revision != v.Revision {
				return d, access.ErrConflict
			}
			x.Previous = &api.SceneChange{Action: "bind", Instance: &previous}
			x.Affected, err = affected(ctx, tx, a.Space, v.ID, previous.Revision)
			if err != nil {
				return d, err
			}
		} else if v.Revision != 0 || c.Action == "retire" {
			return d, access.ErrInvalid
		}
		if c.Action == "retire" {
			if !reflect.DeepEqual(previous, v) {
				return d, access.ErrConflict
			}
			stamp, err := s.GrantStamp(ctx, tx, a, projectChecks(v.ProjectID, "scenes.bind")...)
			if err != nil {
				return d, err
			}
			d.Stamp = stamp
			v.Disabled = true
			v.Bindings = []api.SceneBinding{}
		} else {
			bound, err := s.bind(ctx, tx, a, v)
			if err != nil {
				return d, err
			}
			d.Stamp = bound.Instance.Stamp
		}
		for _, m := range previous.Bindings {
			if !slices.Contains(v.Bindings, m) {
				x.Removed = append(x.Removed, m)
			}
		}
		for _, m := range v.Bindings {
			if !slices.Contains(previous.Bindings, m) {
				x.Added = append(x.Added, m)
			}
		}
		v.Revision++
		x.Next.Instance = &v
	case "publish":
		if c.Operation == nil || c != (api.SceneChange{Action: c.Action, Operation: c.Operation}) {
			return d, access.ErrInvalid
		}
		o := *c.Operation
		ref := o.Ref
		f, err := s.live(ctx, tx, a.Space, ref.InstanceID)
		if err != nil {
			return d, err
		}
		var latest int64
		if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM scene_operations WHERE space_id=? AND instance_id=? AND name=?", a.Space, ref.InstanceID, ref.Key).Scan(&latest); err != nil {
			return d, err
		}
		if ref.Version != latest+1 {
			return d, access.ErrConflict
		}
		next, err := s.publish(ctx, tx, a, f, o)
		if err != nil {
			return d, err
		}
		d.Stamp = next.Stamp
		if latest > 0 {
			ref.Version = latest
			old, err := loadOperation(ctx, tx, a.Space, ref)
			if err != nil {
				return d, err
			}
			x.Previous = &api.SceneChange{Action: "publish", Operation: &old.View}
		}
	case "disable":
		if c.Ref == nil || c != (api.SceneChange{Action: c.Action, Ref: c.Ref}) {
			return d, access.ErrInvalid
		}
		old, err := loadOperation(ctx, tx, a.Space, *c.Ref)
		if err != nil {
			return d, err
		}
		if old.View.Disabled {
			return d, access.ErrConflict
		}
		v, err := loadInstance(ctx, tx, a.Space, c.Ref.InstanceID)
		if err != nil {
			return d, err
		}
		d.Stamp, err = s.GrantStamp(ctx, tx, a, check("scenes.publish", contract.Scope(v.View)), check("projects.read", projects.Scope(v.View.ProjectID)))
		if err != nil {
			return d, err
		}
		x.Previous = &api.SceneChange{Action: "publish", Operation: &old.View}
		x.Affected = append(x.Affected, *c.Ref)
	default:
		return d, access.ErrInvalid
	}
	return d, nil
}

func (s *Service) Preview(ctx context.Context, c api.SceneChange) (api.SceneImpact, error) {
	var out api.SceneImpact
	err := s.Run(ctx, "scenes.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, c)
		if err == nil {
			out = d.Impact
		}
		return err
	})
	return out, err
}
func (s *Service) Review(ctx context.Context, in api.SceneReview) (api.Ticket, error) {
	preview, err := s.Preview(ctx, in.Change)
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		d, err := s.inspect(ctx, tx, a, in.Change)
		if err == nil && !reflect.DeepEqual(preview, d.Impact) {
			return nil, access.ErrConflict
		}
		return d, err
	}
	if preview.Verification {
		return s.Confirm(ctx, in.Proof, "scenes.apply", "", inspect)
	}
	// Older clients also review definitions. Bind their ticket to the
	// same proposal without asking for login credentials.
	return s.Acknowledge(ctx, "scenes.apply", "", inspect)
}

func (s *Service) Apply(ctx context.Context, in api.SceneApply) (api.SceneChange, error) {
	var out api.SceneChange
	err := s.Run(ctx, "scenes.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		out = d.Impact.Next
		create := d.Impact.Previous == nil && (out.Action == "template" || out.Action == "bind")
		if !create && in.RequestID != "" {
			return access.ErrInvalid
		}
		if d.Impact.Verification {
			err = s.Consume(ctx, tx, in.Token, "scenes.apply", d)
		} else if d.Impact.Confirmation || in.Token != "" {
			err = s.ConsumeImpact(ctx, tx, in.Token, "scenes.apply", d)
		}
		if err != nil {
			return err
		}
		var target string
		switch out.Action {
		case "template":
			v := out.Template
			if v.ID == "" {
				v.ID, err = access.CreationID(a, "scenes."+out.Action, in.RequestID)
				if err != nil {
					return err
				}
			}
			target = v.ID
			raw, err := json.Marshal(v)
			if err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx, "INSERT INTO scene_templates(space_id,project_id,id,version,body) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING", a.Space, v.ProjectID, v.ID, v.Version, raw)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				return access.ErrConflict
			}
		case "bind", "retire":
			v := out.Instance
			if v.ID == "" {
				v.ID, err = access.CreationID(a, "scenes."+out.Action, in.RequestID)
				if err != nil {
					return err
				}
			}
			target = v.ID
			if err := writeInstance(ctx, tx, instance{View: *v, Actor: a, Stamp: d.Stamp}); err != nil {
				return err
			}
		case "publish":
			v := out.Operation
			target = label(v.Ref)
			op := operation{View: *v, Actor: a, Stamp: d.Stamp}
			if v.Trigger != nil {
				inst, err := loadInstance(ctx, tx, a.Space, v.Ref.InstanceID)
				if err != nil {
					return err
				}
				for _, b := range inst.View.Bindings {
					if b.Role == v.Trigger.Role {
						op.After, err = s.EventCursor(ctx, tx, a.Space, b.Target)
						if err != nil {
							return err
						}
					}
				}
			}
			raw, err := json.Marshal(op)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO scene_operations(space_id,instance_id,name,version,source,disabled,body) VALUES(?,?,?,?,?,0,?)`, a.Space, v.Ref.InstanceID, v.Ref.Key, v.Ref.Version, v.Source, raw); err != nil {
				return err
			}
		case "disable":
			ref := *out.Ref
			target = label(ref)
			op, err := loadOperation(ctx, tx, a.Space, ref)
			if err != nil {
				return err
			}
			op.View.Disabled = true
			raw, err := json.Marshal(op)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE scene_operations SET disabled=1,body=? WHERE space_id=? AND instance_id=? AND name=? AND version=?", raw, a.Space, ref.InstanceID, ref.Key, ref.Version); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, "scenes."+out.Action, target)
	})
	if err != nil {
		return api.SceneChange{}, err
	}
	return out, nil
}

func writeInstance(ctx context.Context, tx *sql.Tx, x instance) error {
	v, space := x.View, x.Actor.Space
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO scene_instances(space_id,project_id,environment,id,revision,disabled,body) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET revision=excluded.revision,disabled=excluded.disabled,body=excluded.body
 WHERE excluded.revision>1 AND scene_instances.revision=excluded.revision-1`, space, v.ProjectID, v.Environment, v.ID, v.Revision, v.Disabled, raw)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return access.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM scene_references WHERE space_id=? AND instance_id=?", space, v.ID); err != nil {
		return err
	}
	for _, b := range v.Bindings {
		if _, err = tx.ExecContext(ctx, "INSERT INTO scene_references(space_id,instance_id,reference,target) VALUES(?,?,?,?)", space, v.ID, b.Reference, b.Target); err != nil {
			return err
		}
	}
	return nil
}
