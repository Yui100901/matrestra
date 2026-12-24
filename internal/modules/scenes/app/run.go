package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	actions "github.com/Yui100901/matrestra/internal/modules/actions/contract"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Actions interface {
	Inspect(context.Context, *sql.Tx, access.Subject, api.ActionIntent) (actions.Plan, string, error)
	Available(context.Context, *sql.Tx, string, string) (bool, error)
	SubmitReserved(context.Context, *sql.Tx, actions.Plan, actions.Origin, string, string) (api.DeviceAction, error)
	Status(context.Context, *sql.Tx, string, string, actions.Origin) (api.DeviceAction, error)
	Withdraw(context.Context, *sql.Tx, string, string, actions.Origin) error
}

type caller struct {
	FreshUntil int64
	Member     access.Subject
	Client     contract.Client
	Grant      string
	Event      string
}

type step struct {
	Actor        access.Subject
	Parent, Edge int
	Inputs       string
	Selected     []string
	Plans        map[string]string
}

type invocation struct {
	Space  string
	Caller caller
	View   api.SceneInvocation
	Steps  []step
}

func (r *invocation) trace(target string) work.Trace {
	v := r.View
	actor := r.Caller.Member.Principal
	if v.Source == "APP" {
		actor = v.AppID
	}
	return work.Trace{Actor: actor, Space: r.Space, Subject: v.Subject, Target: target, Cause: v.ID}
}

func (r *invocation) origin() actions.Origin {
	return actions.Origin{Source: "scene", Parent: r.View.ID}
}

func (r *invocation) pinned(i int, o api.SceneOperation) engine.Pinned {
	v := r.View.Calls[i]
	var parent string
	if i != 0 {
		parent = r.View.Calls[r.Steps[i].Parent].RunID
	}
	return engine.Pinned{Invocation: v.ID, Cause: r.View.ID, Parent: parent, Source: o.Source, Entry: o.Entry, Graph: api.GraphRef{ID: o.GraphID, Version: o.GraphVersion}}
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func loadRun(ctx context.Context, tx *sql.Tx, space, id string) (invocation, error) {
	var r invocation
	err := decode(tx.QueryRowContext(ctx, "SELECT body FROM scene_invocations WHERE space_id=? AND id=?", space, id), &r)
	if err == nil && (r.View.ID != id || r.Space != space || len(r.Steps) == 0 || len(r.Steps) != len(r.View.Calls)) {
		return invocation{}, access.ErrDenied
	}
	return r, err
}

func previous(ctx context.Context, tx *sql.Tx, r *invocation, in api.SceneInvoke, digest string) (bool, error) {
	v, o := r.View, in.Operation
	var id, stored string
	err := tx.QueryRowContext(ctx, `SELECT id,digest FROM scene_invocations
 WHERE space_id=? AND source=? AND app_id=? AND subject=? AND instance_id=? AND name=? AND version=? AND request_key=?`, r.Space, v.Source, v.AppID, v.Subject, o.InstanceID, o.Key, o.Version, in.Key).Scan(&id, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stored != digest {
		return false, access.ErrConflict
	}
	prior, err := loadRun(ctx, tx, r.Space, id)
	if err != nil {
		return false, err
	}
	if v.Source == "APP" && !prior.belongs(r.Caller.Client) {
		return false, access.ErrDenied
	}
	*r = prior
	return true, nil
}

func reserve(ctx context.Context, tx *sql.Tx, r *invocation, in api.SceneInvoke, digest string, live []bound) error {
	v, o := r.View, in.Operation
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO scene_invocations(id,space_id,instance_id,name,version,source,app_id,subject,request_key,digest,state,due_at,body)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.ID, r.Space, o.InstanceID, o.Key, o.Version, v.Source, v.AppID, v.Subject, in.Key, digest, v.State, v.AcceptedAt, raw); err != nil {
		return err
	}
	for i, c := range v.Calls {
		ref := c.Operation
		var count int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM scene_slots WHERE space_id=? AND instance_id=? AND name=? AND version=?", r.Space, ref.InstanceID, ref.Key, ref.Version).Scan(&count); err != nil {
			return err
		}
		if count >= live[i].Op.View.Concurrency {
			return access.ErrConflict
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO scene_slots(call_id,invocation,space_id,instance_id,name,version) VALUES(?,?,?,?,?,?)`, c.ID, v.ID, r.Space, ref.InstanceID, ref.Key, ref.Version); err != nil {
			return err
		}
		for _, t := range c.Targets {
			result, err := tx.ExecContext(ctx, `INSERT INTO scene_locks(space_id,node_id,invocation) VALUES(?,?,?) ON CONFLICT(space_id,node_id) DO NOTHING`, r.Space, t.NodeID, v.ID)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return access.ErrConflict
			}
		}
	}
	return nil
}

func save(ctx context.Context, tx *sql.Tx, r *invocation, due int64) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if r.View.State != "running" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM scene_slots WHERE invocation=?", r.View.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM scene_locks WHERE invocation=?", r.View.ID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE scene_invocations SET state=?,due_at=?,body=? WHERE id=? AND space_id=?", r.View.State, due, raw, r.View.ID, r.Space)
	return err
}
