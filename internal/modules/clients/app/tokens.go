package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-oauth2/oauth2/v4"
	oautherr "github.com/go-oauth2/oauth2/v4/errors"
)

type Exchange struct {
	GrantType, ClientID, ClientSecret, RedirectURI, Scope, Code, Verifier string
}

type Token struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
	Scope       string `json:"scope"`
}

func (s *Service) Token(ctx context.Context, in Exchange) (Token, error) {
	var out Token
	mode := oauth2.GrantType(in.GrantType)
	if !domain.Identifier(in.ClientID) {
		return out, access.ErrSession
	}
	switch mode {
	case oauth2.ClientCredentials:
		if in.Code != "" || in.RedirectURI != "" || in.Verifier != "" || in.ClientSecret == "" || !domain.Identifier(in.Scope) {
			return out, access.ErrInvalid
		}
	case oauth2.AuthorizationCode:
		if in.Scope != "" || in.ClientSecret != "" || in.RedirectURI == "" || !strings.HasPrefix(in.Code, "code_") || !domain.Identifier(in.Code) || !domain.Verifier(in.Verifier) {
			return out, access.ErrInvalid
		}
	default:
		return out, access.ErrInvalid
	}
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		p, err := s.client(ctx, tx, in.ClientID)
		if errors.Is(err, access.ErrDenied) {
			return access.ErrSession
		}
		if err != nil {
			return err
		}
		if p.IsPublic() != (mode == oauth2.AuthorizationCode) || !p.VerifyPassword(in.ClientSecret) {
			return access.ErrSession
		}
		o := oauthStore{service: s, tx: tx, principal: p}
		req := &oauth2.TokenGenerateRequest{ClientID: p.GetID(), ClientSecret: in.ClientSecret, Code: in.Code, CodeVerifier: in.Verifier, RedirectURI: in.RedirectURI}
		if p.IsPublic() {
			if in.RedirectURI != p.GetDomain() {
				return access.ErrDenied
			}
		} else {
			o.grant, err = load(ctx, tx, p.space, p.GetID(), in.Scope)
			if err != nil {
				return err
			}
			if _, err = s.live(ctx, tx, p.app, o.grant); err != nil {
				return err
			}
			req.Scope, req.UserID = in.Scope, p.GetUserID()
		}
		info, err := o.manager().GenerateAccessToken(ctx, mode, req)
		if err != nil {
			if o.consumed && errors.Is(err, oautherr.ErrInvalidCodeChallenge) {
				// Commit the one-time claim even on a bad proof. An infrastructure
				// error still rolls back the entire transaction.
				return o.audit(ctx, rand.Text(), "clients.exchange", "denied")
			}
			if errors.Is(err, oautherr.ErrInvalidAuthorizeCode) || errors.Is(err, oautherr.ErrMissingCodeVerifier) || errors.Is(err, oautherr.ErrInvalidCodeChallenge) {
				return access.ErrDenied
			}
			return err
		}
		out = Token{AccessToken: info.GetAccess(), TokenType: "Bearer", Scope: info.GetScope(), ExpiresIn: (o.expires - s.Bus.Now().UnixMilli()) / 1000}
		if out.ExpiresIn < 1 {
			return access.ErrDenied
		}
		return nil
	})
	if err != nil {
		return Token{}, exposed(err)
	}
	if out.AccessToken == "" {
		return Token{}, access.ErrDenied
	}
	return out, nil
}

type Revocation struct{ ClientID, ClientSecret, Token string }

// Revoke deliberately returns the same success for absent, unrelated and
// already expired tokens. Only a matching authenticated client can erase one.
func (s *Service) Revoke(ctx context.Context, in Revocation) error {
	if in.Token == "" || len(in.Token) > 512 {
		return access.ErrInvalid
	}
	return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		p, err := s.client(ctx, tx, in.ClientID)
		if errors.Is(err, access.ErrDenied) {
			return access.ErrSession
		}
		if err != nil {
			return err
		}
		if !p.VerifyPassword(in.ClientSecret) {
			return access.ErrSession
		}
		var g, member, sid string
		err = tx.QueryRowContext(ctx, `SELECT grant_id,member_id,id FROM client_sessions
 WHERE digest=? AND space_id=? AND app_id=? AND kind='access'`, digest(in.Token), p.space, p.app.ID).Scan(&g, &member, &sid)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_sessions WHERE id=?", sid); err != nil {
			return err
		}
		return s.Bus.Audit(ctx, tx, work.Trace{Space: p.space, Actor: p.app.ID, Subject: member, Target: g, Cause: sid}, "clients.logout", "ok")
	})
}
