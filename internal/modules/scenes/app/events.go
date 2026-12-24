package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Dispatch receives only current observations from the event outbox. A
// later version supersedes its predecessor for automatic trigger selection.
// Disabling it must not silently reactivate the older version.
func (s *Service) Dispatch(ctx context.Context, tx *sql.Tx, space string, n api.Node, e api.DeviceEvent) error {
	if e.ID == "" || e.NodeID != n.ID || e.NodeRevision != n.Revision || e.Capability != n.Version || e.FreshUntil <= s.Bus.Now().UnixMilli() {
		return nil
	}
	if err := s.Bus.Require(ctx, tx, "scenes"); err != nil {
		if errors.Is(err, work.ErrUnavailable) {
			return nil
		}
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT o.body FROM scene_references r JOIN scene_operations o
 ON o.space_id=r.space_id AND o.instance_id=r.instance_id
 WHERE r.space_id=? AND r.target=? AND o.disabled=0 AND o.source='RESOURCE_EVENT'
 AND NOT EXISTS(SELECT 1 FROM scene_operations v WHERE v.space_id=o.space_id AND v.instance_id=o.instance_id AND v.name=o.name AND v.version>o.version)
 ORDER BY o.instance_id,o.name`, space, n.ID)
	if err != nil {
		return err
	}
	var ops []operation
	if err = each(rows, func(o operation) {
		t := o.View.Trigger
		if t != nil && t.Kind == e.Kind && t.Field == e.Field && e.Cursor > o.After {
			ops = append(ops, o)
		}
	}); err != nil {
		return err
	}
	for _, o := range ops {
		v, err := loadInstance(ctx, tx, space, o.View.Ref.InstanceID)
		if err != nil {
			return err
		}
		if v.View.Disabled || v.View.Revision != o.View.BindingRevision {
			continue
		}
		for _, b := range v.View.Bindings {
			if b.Role == o.View.Trigger.Role && b.Target == n.ID && b.TargetRevision == n.Revision {
				if err := s.event(ctx, tx, o, e); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Expected policy denials and target conflicts are isolated from both
// notifications and other rooms. Failures in storage abort the outbox.
func (s *Service) event(ctx context.Context, tx *sql.Tx, o operation, e api.DeviceEvent) error {
	r := invocation{Space: o.Actor.Space, Caller: caller{Member: o.Actor, Event: e.ID, FreshUntil: e.FreshUntil}, View: api.SceneInvocation{Subject: o.Actor.Member, Source: "RESOURCE_EVENT", EventID: e.ID}}
	in := api.SceneInvoke{Operation: o.View.Ref, BindingRevision: o.View.BindingRevision, Key: e.ID, InputsJSON: "{}"}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT scene_event"); err != nil {
		return err
	}
	_, err := s.accept(ctx, tx, in, &r)
	if err != nil {
		if !expected(err) {
			return err
		}
		if _, e := tx.ExecContext(ctx, "ROLLBACK TO scene_event"); e != nil {
			return e
		}
		r.View.ID = e.ID
		if err := s.Bus.Audit(ctx, tx, r.trace(label(in.Operation)), "scenes.event", "denied"); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "RELEASE scene_event")
	return err
}
