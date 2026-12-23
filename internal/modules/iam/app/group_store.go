package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
)

func readGroups(ctx context.Context, tx *sql.Tx, space string) ([]api.GrantGroup, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM iam_grant_groups WHERE space_id=? ORDER BY name", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []api.GrantGroup{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		group, _, err := readGroup(ctx, tx, space, id)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

// Membership is derived from the non-revoked materialized bindings. There is
// no second mutable list which could re-grant access after an individual revoke.
func readGroup(ctx context.Context, tx *sql.Tx, space, id string) (api.GrantGroup, map[string]string, error) {
	g := api.GrantGroup{ID: id}
	err := tx.QueryRowContext(ctx, `SELECT g.name,g.revision,g.owner_id,g.role_id,r.revision,g.starts_at,g.ends_at
 FROM iam_grant_groups g JOIN roles r ON r.id=g.role_id AND r.space_id=g.space_id
 WHERE g.space_id=? AND g.id=?`, space, id).Scan(&g.Name, &g.Revision, &g.OwnerID, &g.RoleID, &g.RoleRevision, &g.StartsAt, &g.EndsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return g, nil, ErrDenied
	}
	if err != nil {
		return g, nil, err
	}
	scopes, err := tx.QueryContext(ctx, `SELECT project,environment,node,object_id FROM iam_group_scopes
 WHERE group_id=? ORDER BY project,environment,node,object_id`, id)
	if err != nil {
		return g, nil, err
	}
	defer scopes.Close()
	for scopes.Next() {
		var sc api.Scope
		if err := scopes.Scan(&sc.Project, &sc.Environment, &sc.Node, &sc.Object); err != nil {
			return g, nil, err
		}
		g.Scopes = append(g.Scopes, sc)
	}
	if err := scopes.Err(); err != nil {
		return g, nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT member_id,id FROM role_bindings
 WHERE space_id=? AND group_id=? AND revoked_at IS NULL ORDER BY member_id`, space, id)
	if err != nil {
		return g, nil, err
	}
	defer rows.Close()
	g.MemberIDs = []string{}
	links := map[string]string{}
	for rows.Next() {
		var member, binding string
		if err := rows.Scan(&member, &binding); err != nil {
			return g, nil, err
		}
		g.MemberIDs = append(g.MemberIDs, member)
		links[member] = binding
	}
	return g, links, rows.Err()
}

func writeGroupScopes(ctx context.Context, tx *sql.Tx, g api.GrantGroup) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM iam_group_scopes WHERE group_id=?", g.ID); err != nil {
		return err
	}
	for _, sc := range g.Scopes {
		if _, err := tx.ExecContext(ctx, "INSERT INTO iam_group_scopes VALUES(?,?,?,?,?)", g.ID, sc.Project, sc.Environment, sc.Node, sc.Object); err != nil {
			return err
		}
	}
	return nil
}
