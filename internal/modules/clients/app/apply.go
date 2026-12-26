package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only a successful rotation response contains the new credential. Secrets
// never enter a preview, confirmation, grant record, audit target or retry.
func (s *Service) Apply(ctx context.Context, in api.ClientApply) (api.ClientResult, error) {
	var out api.ClientResult
	err := s.Run(ctx, "clients.apply", "clients.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, v, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if impactOnly(d.Change.Action) {
			err = s.ConsumeImpact(ctx, tx, in.Token, "clients.apply", d)
		} else if d.Change.Action != "register" || in.Token != "" {
			err = s.Consume(ctx, tx, in.Token, "clients.apply", d)
		}
		if err != nil {
			return err
		}
		now := s.Bus.Now().UnixMilli()
		out = api.ClientResult{Application: v.Application, Grant: v.Grant}
		app := &out.Application
		target := app.ID
		switch d.Change.Action {
		case "register":
			app.ID, app.CreatedAt = rand.Text(), now
			target = app.ID
			p := app.Registration
			_, err = tx.ExecContext(ctx, `INSERT INTO client_apps(id,space_id,name,kind,redirect_uri,machine_id,enabled,revision,created_at)
 VALUES(?,?,?,?,?,nullif(?,''),0,1,?)`, app.ID, a.Space, p.Name, p.Kind, p.RedirectURI, p.MachineID, now)
		case "enable":
			_, err = tx.ExecContext(ctx, "UPDATE client_apps SET enabled=1,revision=? WHERE space_id=? AND id=?", app.Revision, a.Space, app.ID)
		case "disable":
			if _, err = tx.ExecContext(ctx, "UPDATE client_apps SET enabled=0,secret_hash=NULL,revision=? WHERE space_id=? AND id=?", app.Revision, a.Space, app.ID); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "UPDATE client_grants SET revoked_at=? WHERE space_id=? AND app_id=? AND revoked_at=0", now, a.Space, app.ID)
		case "rotate":
			out.Secret = rand.Text() + rand.Text()
			digest := sha256.Sum256([]byte(out.Secret))
			_, err = tx.ExecContext(ctx, "UPDATE client_apps SET secret_hash=?,key_version=?,revision=? WHERE space_id=? AND id=?", digest[:], app.KeyVersion, app.Revision, a.Space, app.ID)
		case "grant":
			g := out.Grant
			g.ID, g.CreatedAt = rand.Text(), now
			target = g.ID
			data, e := json.Marshal(grant{Issuer: a, Scope: g.Scope, Stamp: d.Stamp})
			if e != nil {
				return e
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO client_grants(id,space_id,app_id,member_id,instance_id,created_at,expires_at,body)
 VALUES(?,?,?,?,?,?,?,?)`, g.ID, a.Space, app.ID, g.Scope.MemberID, g.Scope.InstanceID, now, g.Scope.ExpiresAt, data)
		case "revoke":
			out.Grant.RevokedAt = now
			target = out.Grant.ID
			_, err = tx.ExecContext(ctx, "UPDATE client_grants SET revoked_at=? WHERE space_id=? AND app_id=? AND id=?", now, a.Space, app.ID, target)
		}
		if err != nil {
			return err
		}
		if c := d.Change; c.Action == "rotate" || c.Action == "disable" || c.Action == "revoke" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM client_sessions WHERE space_id=? AND app_id=? AND (?='' OR grant_id=?)`, a.Space, app.ID, c.GrantID, c.GrantID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM client_consents WHERE space_id=? AND app_id=? AND (?='' OR grant_id=?)`, a.Space, app.ID, c.GrantID, c.GrantID); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, "clients."+d.Change.Action, target)
	})
	if err != nil {
		return api.ClientResult{}, err
	}
	return out, nil
}
