package notes

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var objects = module.ObjectProvider{
	Read: "notes.logs", Deploy: "notes.deploy", Operate: "notes.operate",
	List: fixtures, Apply: record, Reviews: &reviews,
}

// These records exist only in the optional lab module. IDs are space-local
// and cannot be resolved by a different space's provider invocation.
func fixtures(_ context.Context, _ *sql.Tx, space string) ([]module.Target, error) {
	target := func(project, environment, node, name string, trigger, licensed bool) module.Target {
		scope := api.Scope{Project: project, Environment: environment, Node: node, Object: name}
		return module.Target{Object: api.Object{ID: space + "." + name, Scope: scope, Revision: 1}, Space: space, TriggerAllowed: trigger, Licensed: licensed}
	}
	return []module.Target{
		target("A", "test", "A1", "alpha", true, true),
		target("B", "test", "B1", "beta", true, false),
		target("A", "production", "P1", "gamma", true, true),
		target("A", "test", "A2", "blocked", false, true),
		target("B", "production", "P2", "unlicensed", true, false),
		target("B", "production", "P3", "frozen", false, true),
	}, nil
}

func record(ctx context.Context, tx *sql.Tx, space, id, permission, operation string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sample_actions(space_id,operation,object_id,permission) VALUES(?,?,?,?)`,
		space, operation, id, permission)
	return err
}
