// Package app publishes versioned project operations over fixed scene roles.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Graphs interface {
	PinnedPlan(context.Context, *sql.Tx, access.Subject, api.GraphRef) (api.GraphPlan, string, error)
	StartPinned(context.Context, *sql.Tx, access.Subject, contract.Pinned, []api.GraphValue) (api.GraphRun, error)
	PinnedStatus(context.Context, *sql.Tx, access.Subject, contract.Pinned, string) (contract.PinnedResult, error)
}
type Service struct {
	access.Runtime
	Workspace    func(context.Context, *sql.Tx, string, string) (api.Project, error)
	Environment  func(context.Context, *sql.Tx, string, string, string) error
	Use          func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error
	Type         func(context.Context, *sql.Tx, string, api.TypeRef) (api.NodeType, error)
	Node         func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Graphs       Graphs
	Actions      Actions
	EventCursor  func(context.Context, *sql.Tx, string, string) (int64, error)
	CheckClient  func(context.Context, *sql.Tx, scenes.Client, api.SceneOperation) error
	ChargeClient func(context.Context, *sql.Tx, scenes.Client) error
}

type instance struct {
	View  api.SceneInstance
	Actor access.Subject
	Stamp string
}
type operation struct {
	After int64
	View  api.SceneOperation
	Actor access.Subject
	Stamp string
}

func decode(row *sql.Row, dst any) error {
	var raw []byte
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
func template(ctx context.Context, tx *sql.Tx, space, id string, version int64) (api.SceneTemplate, error) {
	var t api.SceneTemplate
	err := decode(tx.QueryRowContext(ctx, "SELECT body FROM scene_templates WHERE space_id=? AND id=? AND version=?", space, id, version), &t)
	return t, err
}
func loadInstance(ctx context.Context, tx *sql.Tx, space, id string) (instance, error) {
	var v instance
	err := decode(tx.QueryRowContext(ctx, "SELECT body FROM scene_instances WHERE space_id=? AND id=?", space, id), &v)
	if err == nil && (v.View.ID != id || v.Actor.Space != space) {
		return instance{}, access.ErrDenied
	}
	return v, err
}
func loadOperation(ctx context.Context, tx *sql.Tx, space string, id api.OperationRef) (operation, error) {
	var v operation
	err := decode(tx.QueryRowContext(ctx, "SELECT body FROM scene_operations WHERE space_id=? AND instance_id=? AND name=? AND version=?", space, id.InstanceID, id.Key, id.Version), &v)
	if err == nil && (v.View.Ref != id || v.Actor.Space != space) {
		return operation{}, access.ErrDenied
	}
	return v, err
}
func (s *Service) workspace(ctx context.Context, tx *sql.Tx, space, id string) error {
	for _, module := range []string{"scenes", "projects"} {
		if err := s.Bus.Require(ctx, tx, module); err != nil {
			return exposed(err)
		}
	}
	_, err := s.Workspace(ctx, tx, space, id)
	return err
}
func exposed(err error) error {
	if errors.Is(err, work.ErrUnavailable) {
		return access.ErrDenied
	}
	return err
}

func expected(err error) bool {
	return errors.Is(err, access.ErrInvalid) || errors.Is(err, access.ErrConflict) || errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable)
}
