package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type decision struct {
	Change            api.ClientChange
	Actor             access.Subject
	Permission, Stamp string
	Affected          []string
	SessionRevision   string
}

func permission(action string) string {
	switch action {
	case "register":
		return "clients.create"
	case "enable", "disable":
		return "clients.manage"
	case "rotate":
		return "clients.keys"
	case "grant", "revoke":
		return "clients.grant"
	}
	return ""
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ClientChange) (decision, api.ClientImpact, error) {
	d := decision{Actor: a, Change: c}
	var out api.ClientImpact
	p := permission(c.Action)
	if p == "" {
		return d, out, access.ErrInvalid
	}
	var err error
	d.Permission, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: p})
	if err != nil {
		return d, out, err
	}
	if c.Action == "register" {
		if c.Registration == nil || c != (api.ClientChange{Action: c.Action, Registration: c.Registration}) || !domain.Registration(*c.Registration) {
			return d, out, access.ErrInvalid
		}
		// The writer serializes this check with insertion. Public clients may
		// share a callback, but an exact retry must not create a second app.
		r := c.Registration
		var used bool
		if id := r.MachineID; id != "" {
			d.Stamp, err = s.ObjectStamp(ctx, tx, a.Space, id, "application")
			if err != nil {
				return d, out, err
			}
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM client_apps WHERE space_id=? AND machine_id=?)", a.Space, id).Scan(&used)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM client_apps WHERE space_id=? AND kind='public' AND name=? AND redirect_uri=?)", a.Space, r.Name, r.RedirectURI).Scan(&used)
		}
		if err != nil {
			return d, out, err
		}
		if used {
			return d, out, access.ErrConflict
		}
		out.Application = api.ClientApp{Registration: *c.Registration, Revision: 1}
		return d, out, nil
	}
	if c.Registration != nil || c.AppID == "" || c.Revision < 1 || (c.Scope != nil) != (c.Action == "grant") || (c.GrantID != "") != (c.Action == "revoke") {
		return d, out, access.ErrInvalid
	}
	app, err := application(ctx, tx, a.Space, c.AppID)
	if err != nil {
		return d, out, err
	}
	if app.Revision != c.Revision {
		return d, out, access.ErrConflict
	}
	now := s.Bus.Now().UnixMilli()
	switch c.Action {
	case "enable":
		if app.Enabled || app.Registration.Kind == "machine" && !app.HasKey {
			return d, out, access.ErrConflict
		}
		if id := app.Registration.MachineID; id != "" {
			d.Stamp, err = s.ObjectStamp(ctx, tx, a.Space, id, "application")
			if err != nil {
				return d, out, err
			}
		}
		app.Enabled = true
		app.Revision++
	case "disable":
		if !app.Enabled {
			return d, out, access.ErrConflict
		}
		app.Enabled = false
		app.HasKey = false
		app.Revision++
		rows, err := tx.QueryContext(ctx, "SELECT id FROM client_grants WHERE space_id=? AND app_id=? AND revoked_at=0 ORDER BY id", a.Space, app.ID)
		if err != nil {
			return d, out, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return d, out, err
			}
			d.Affected = append(d.Affected, id)
		}
		if err := rows.Err(); err != nil {
			return d, out, err
		}
	case "rotate":
		if app.Registration.Kind != "machine" {
			return d, out, access.ErrDenied
		}
		d.Stamp, err = s.ObjectStamp(ctx, tx, a.Space, app.Registration.MachineID, "application")
		if err != nil {
			return d, out, err
		}
		app.HasKey = true
		app.KeyVersion++
		app.Revision++
	case "grant":
		g := *c.Scope
		if !app.Enabled {
			return d, out, access.ErrDenied
		}
		if g.ExpiresAt <= now {
			return d, out, access.ErrInvalid
		}
		_, d.Stamp, err = s.rights(ctx, tx, a, app, g)
		if err != nil {
			return d, out, exposed(err)
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM client_grants
 WHERE space_id=? AND app_id=? AND member_id=? AND instance_id=? AND revoked_at=0 AND expires_at>?)`, a.Space, app.ID, g.MemberID, g.InstanceID, now).Scan(&exists); err != nil {
			return d, out, err
		}
		if exists {
			return d, out, access.ErrConflict
		}
		v := record{AppID: app.ID, grant: grant{Issuer: a, Scope: g}}.view(now)
		out.Grant = &v
	case "revoke":
		g, err := load(ctx, tx, a.Space, c.AppID, c.GrantID)
		if err != nil {
			return d, out, err
		}
		if g.RevokedAt != 0 {
			return d, out, access.ErrConflict
		}
		d.Affected = []string{g.ID}
		d.Stamp = g.Stamp
		v := g.view(now)
		v.State = "revoked"
		out.Grant = &v
	}
	if c.Action == "rotate" || c.Action == "disable" || c.Action == "revoke" {
		if err := sessionImpact(ctx, tx, a.Space, c, now, &out); err != nil {
			return d, out, err
		}
		d.SessionRevision = out.SessionRevision
	}
	out.Application = app
	out.AffectedGrantIDs = d.Affected
	out.AffectedGrants = int64(len(d.Affected))
	return d, out, nil
}

// Replacing a session with another can leave the count unchanged. Bind
// approval to the live set, exposing only counts and an opaque revision.
func sessionImpact(ctx context.Context, tx *sql.Tx, space string, c api.ClientChange, now int64, out *api.ClientImpact) error {
	rows, err := tx.QueryContext(ctx, `SELECT kind,id FROM client_sessions
 WHERE space_id=?1 AND app_id=?2 AND (?3='' OR grant_id=?3) AND expires_at>?4
 UNION ALL SELECT 'consent',hex(digest) FROM client_consents
 WHERE space_id=?1 AND app_id=?2 AND (?3='' OR grant_id=?3) AND expires_at>?4 ORDER BY 1,2`, space, c.AppID, c.GrantID, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			return err
		}
		fmt.Fprintf(h, "%s:%s\n", kind, id)
		switch kind {
		case "access":
			out.AffectedSessions++
		case "code":
			out.AffectedCodes++
		case "consent":
			out.AffectedConsents++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	out.SessionRevision = hex.EncodeToString(h.Sum(nil))
	return nil
}

func (s *Service) Preview(ctx context.Context, c api.ClientChange) (api.ClientImpact, error) {
	var out api.ClientImpact
	err := s.Run(ctx, "clients.preview", "clients.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		_, out, err = s.inspect(ctx, tx, a, c)
		return err
	})
	if err != nil {
		return api.ClientImpact{}, err
	}
	return out, nil
}

func impactOnly(action string) bool {
	return action == "enable" || action == "disable" || action == "revoke"
}

func (s *Service) Review(ctx context.Context, in api.ClientReview) (api.Ticket, error) {
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		d, _, err := s.inspect(ctx, tx, a, in.Change)
		return d, err
	}
	if impactOnly(in.Change.Action) {
		return s.Acknowledge(ctx, "clients.apply", "clients.read", inspect)
	}
	// Grant and rotation require identity proof. Keep the original register
	// review available to clients that still explicitly request a ticket.
	if _, err := s.Preview(ctx, in.Change); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, "clients.apply", "clients.read", inspect)
}
