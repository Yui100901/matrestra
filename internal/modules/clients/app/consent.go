package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"net/url"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-oauth2/oauth2/v4"
)

type Authorization struct {
	ClientID, RedirectURI, Scope, State, Challenge, Method, ResponseType string
}

// Begin is the only unauthenticated hop. The browser receives a local request
// handle, not a credential and never a client-supplied destination on error.
func (s *Service) Begin(ctx context.Context, in Authorization) (string, error) {
	if !domain.Identifier(in.ClientID) || !domain.Identifier(in.Scope) || in.Method != "S256" || in.ResponseType != "code" || !domain.Challenge(in.Challenge, in.State) {
		return "", access.ErrInvalid
	}
	id := rand.Text() + rand.Text()
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		p, err := s.client(ctx, tx, in.ClientID)
		if err != nil {
			return err
		}
		if !p.IsPublic() || p.GetDomain() != in.RedirectURI {
			return access.ErrDenied
		}
		g, err := load(ctx, tx, p.space, p.app.ID, in.Scope)
		if err != nil {
			return err
		}
		now := s.Bus.Now()
		if g.view(now.UnixMilli()).State != "active" {
			return access.ErrDenied
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_consents WHERE expires_at<=?", now.UnixMilli()); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM client_consents WHERE space_id=? AND app_id=? AND grant_id=?", p.space, p.app.ID, g.ID).Scan(&n); err != nil {
			return err
		}
		if n >= 32 {
			return access.ErrLimit
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO client_consents(digest,space_id,app_id,revision,grant_id,challenge,state,expires_at)
 VALUES(?,?,?,?,?,?,?,?)`, digest(id), p.space, p.app.ID, p.app.Revision, g.ID, in.Challenge, in.State, min(now.Add(consentLife).UnixMilli(), g.Scope.ExpiresAt))
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

type prompt struct {
	oauthStore
	grantView        api.ClientConsent
	state, challenge string
	viewer, session  []byte
}

func (s *Service) prompt(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (prompt, error) {
	var q prompt
	if !domain.Identifier(id) {
		return q, access.ErrDenied
	}
	var app, grantID string
	var revision, expiry int64
	err := tx.QueryRowContext(ctx, `SELECT app_id,revision,grant_id,challenge,state,expires_at,viewer FROM client_consents
 WHERE digest=? AND space_id=? AND expires_at>?`, digest(id), a.Space, s.Bus.Now().UnixMilli()).Scan(&app, &revision, &grantID, &q.challenge, &q.state, &expiry, &q.viewer)
	if err != nil {
		return q, exposed(err)
	}
	p, err := s.client(ctx, tx, app)
	if err != nil {
		return q, err
	}
	if p.space != a.Space || !p.IsPublic() || p.app.Revision != revision {
		return q, access.ErrDenied
	}
	g, err := load(ctx, tx, a.Space, app, grantID)
	if err != nil {
		return q, err
	}
	if g.Scope.MemberID != a.Member {
		return q, access.ErrDenied
	}
	x, err := s.live(ctx, tx, p.app, g)
	if err != nil {
		return q, err
	}
	stamp, err := s.StreamStamp(ctx, tx, x.Required...)
	if err != nil {
		return q, err
	}
	q.session = digest(stamp)
	q.oauthStore = oauthStore{service: s, tx: tx, principal: p, grant: g}
	q.grantView = api.ClientConsent{Name: p.app.Registration.Name, AppID: app, GrantID: g.ID, RedirectURI: p.GetDomain(), InstanceName: x.Instance.Name, Scope: g.Scope, ExpiresAt: expiry}
	return q, nil
}

func (s *Service) Consent(ctx context.Context, in api.ClientPrompt) (api.ClientConsent, error) {
	var out api.ClientConsent
	err := s.Run(ctx, "clients.consent", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		q, err := s.prompt(ctx, tx, a, in.RequestID)
		if err != nil {
			return err
		}
		if q.viewer != nil && subtle.ConstantTimeCompare(q.viewer, q.session) != 1 {
			return access.ErrDenied
		}
		if _, err := tx.ExecContext(ctx, "UPDATE client_consents SET viewer=? WHERE digest=?", q.session, digest(in.RequestID)); err != nil {
			return err
		}
		out = q.grantView
		return nil
	})
	if err != nil {
		return api.ClientConsent{}, err
	}
	return out, nil
}

func (s *Service) Decide(ctx context.Context, in api.ClientDecision) (api.ClientRedirect, error) {
	var out api.ClientRedirect
	err := s.Run(ctx, "clients.decision", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		q, err := s.prompt(ctx, tx, a, in.RequestID)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(q.viewer, q.session) != 1 {
			return access.ErrDenied
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_consents WHERE digest=?", digest(in.RequestID)); err != nil {
			return err
		}
		params := url.Values{"state": {q.state}}
		if in.Allow {
			info, err := q.manager().GenerateAuthToken(ctx, oauth2.Code, &oauth2.TokenGenerateRequest{
				ClientID: q.GetID(), RedirectURI: q.GetDomain(), Scope: q.grant.ID, UserID: a.Member, CodeChallenge: q.challenge, CodeChallengeMethod: oauth2.CodeChallengeS256,
			})
			if err != nil {
				return err
			}
			params.Set("code", info.GetCode())
		} else {
			if err := q.audit(ctx, rand.Text(), "clients.consent", "denied"); err != nil {
				return err
			}
			params.Set("error", "access_denied")
		}
		out.Location = q.GetDomain() + "?" + params.Encode()
		return nil
	})
	if err != nil {
		return api.ClientRedirect{}, err
	}
	return out, nil
}
