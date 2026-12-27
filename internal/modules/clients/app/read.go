package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type scanner interface{ Scan(...any) error }

func scanApp(row scanner, counts bool) (api.ClientApp, error) {
	var v api.ClientApp
	p := &v.Registration
	fields := []any{&v.ID, &p.Name, &p.Kind, &p.RedirectURI, &p.MachineID, &v.Enabled, &v.Revision, &v.CreatedAt, &v.KeyVersion, &v.HasKey}
	if counts {
		fields = append(fields, &v.GrantCount, &v.Unrevoked)
	}
	err := row.Scan(fields...)
	return v, exposed(err)
}

func application(ctx context.Context, tx *sql.Tx, space, id string) (api.ClientApp, error) {
	return scanApp(tx.QueryRowContext(ctx, `SELECT id,name,kind,redirect_uri,coalesce(machine_id,''),enabled,revision,created_at,key_version,secret_hash IS NOT NULL
 FROM client_apps WHERE space_id=? AND id=?`, space, id), false)
}

func scanGrant(row scanner, space string) (record, error) {
	var g record
	var raw []byte
	if err := row.Scan(&g.ID, &g.AppID, &g.CreatedAt, &g.RevokedAt, &g.Used, &raw); err != nil {
		return g, exposed(err)
	}
	if err := json.Unmarshal(raw, &g.grant); err != nil {
		return g, err
	}
	if g.Issuer.Space != space {
		return record{}, access.ErrDenied
	}
	return g, nil
}

func load(ctx context.Context, tx *sql.Tx, space, app, id string) (record, error) {
	return scanGrant(tx.QueryRowContext(ctx, `SELECT id,app_id,created_at,revoked_at,used,body
 FROM client_grants WHERE space_id=? AND app_id=? AND id=?`, space, app, id), space)
}

func (s *Service) List(ctx context.Context, in api.ClientQuery) (api.ClientList, error) {
	out := api.ClientList{Apps: []api.ClientApp{}}
	err := s.Run(ctx, "clients.list", "clients.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		term := strings.TrimSpace(in.Keyword)
		if len(in.After) > 128 || len(in.AppID) > 128 || len(in.Keyword) > 512 || (in.AppID != "" && (in.After != "" || term != "")) {
			return access.ErrInvalid
		}
		if in.AppID != "" {
			v, err := application(ctx, tx, a.Space, in.AppID)
			if err != nil {
				return err
			}
			err = tx.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN revoked_at=0 THEN 1 END)
 FROM client_grants WHERE space_id=? AND app_id=?`, a.Space, v.ID).Scan(&v.GrantCount, &v.Unrevoked)
			if err != nil {
				return err
			}
			out.Apps = append(out.Apps, v)
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,a.kind,a.redirect_uri,coalesce(a.machine_id,''),a.enabled,a.revision,a.created_at,a.key_version,a.secret_hash IS NOT NULL,
 (SELECT count(*) FROM client_grants g WHERE g.space_id=a.space_id AND g.app_id=a.id),
 (SELECT count(*) FROM client_grants g WHERE g.space_id=a.space_id AND g.app_id=a.id AND g.revoked_at=0)
 FROM client_apps a WHERE a.space_id=? AND a.id>? AND
 (?='' OR instr(lower(a.name),lower(?))>0 OR instr(lower(a.id),lower(?))>0)
 ORDER BY a.id LIMIT 51`, a.Space, in.After, term, term, term)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Apps) == 50 {
				out.Next = out.Apps[49].ID
				break
			}
			v, err := scanApp(rows, true)
			if err != nil {
				return err
			}
			out.Apps = append(out.Apps, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ClientList{}, err
	}
	return out, nil
}

func (s *Service) Grants(ctx context.Context, in api.ClientQuery) (api.ClientGrants, error) {
	out := api.ClientGrants{Items: []api.ClientGrant{}}
	err := s.Run(ctx, "clients.grants", "clients.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.AppID == "" || len(in.After) > 128 || in.Keyword != "" {
			return access.ErrInvalid
		}
		app, err := application(ctx, tx, a.Space, in.AppID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,app_id,created_at,revoked_at,used,body
 FROM client_grants WHERE space_id=? AND app_id=? AND id>? ORDER BY id LIMIT 11`, a.Space, in.AppID, in.After)
		if err != nil {
			return err
		}
		defer rows.Close()
		var items []record
		for rows.Next() {
			if len(items) == 10 {
				out.Next = items[9].ID
				break
			}
			v, err := scanGrant(rows, a.Space)
			if err != nil {
				return err
			}
			items = append(items, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, g := range items {
			v := g.view(s.Bus.Now().UnixMilli())
			if v.State == "active" {
				if _, err := s.live(ctx, tx, app, g); err != nil {
					if !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) && !errors.Is(err, access.ErrInvalid) {
						return err
					}
					v.State = "blocked"
				}
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	if err != nil {
		return api.ClientGrants{}, err
	}
	return out, nil
}
