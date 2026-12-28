package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-oauth2/oauth2/v4"
	"github.com/go-oauth2/oauth2/v4/manage"
	"github.com/go-oauth2/oauth2/v4/models"
)

const (
	codeLife    = time.Minute
	tokenLife   = 15 * time.Minute
	consentLife = 5 * time.Minute
)

func digest(text string) []byte { d := sha256.Sum256([]byte(text)); return d[:] }

type principal struct {
	app   api.ClientApp
	space string
	hash  []byte
}

func (p *principal) GetID() string     { return p.app.ID }
func (p *principal) GetDomain() string { return p.app.Registration.RedirectURI }
func (p *principal) GetSecret() string { return "" }
func (p *principal) IsPublic() bool    { return p.app.Registration.Kind == "public" }
func (p *principal) GetUserID() string { return p.app.Registration.MachineID }
func (p *principal) VerifyPassword(secret string) bool {
	if p.IsPublic() {
		return secret == ""
	}
	return secret != "" && p.app.HasKey && subtle.ConstantTimeCompare(p.hash, digest(secret)) == 1
}

var _ oauth2.ClientPasswordVerifier = (*principal)(nil)

func (s *Service) client(ctx context.Context, tx *sql.Tx, id string) (principal, error) {
	var p principal
	if err := s.Bus.Require(ctx, tx, "clients"); err != nil {
		return p, exposed(err)
	}
	err := tx.QueryRowContext(ctx, "SELECT space_id,secret_hash FROM client_apps WHERE id=? AND enabled=1", id).Scan(&p.space, &p.hash)
	if err != nil {
		return p, exposed(err)
	}
	if err := s.Bus.RequireSpace(ctx, tx, p.space); err != nil {
		return principal{}, access.ErrDenied
	}
	p.app, err = application(ctx, tx, p.space, id)
	return p, err
}

type codes struct{}
type tokens struct{}

func (codes) Token(context.Context, *oauth2.GenerateBasic) (string, error) {
	return "code_" + rand.Text() + rand.Text(), nil
}

func (tokens) Token(_ context.Context, _ *oauth2.GenerateBasic, refresh bool) (string, string, error) {
	if refresh {
		return "", "", access.ErrDenied
	}
	return "ctrl_" + rand.Text() + rand.Text(), "", nil
}

// One manager per transaction, restricted to one prevalidated client. The
// library owns PKCE, code exchange and grant-type checks. Only token hashes,
// expiry and server identifiers cross the database boundary.
type oauthStore struct {
	service *Service
	tx      *sql.Tx
	principal
	grant    record
	expires  int64
	consumed bool
}

var _ oauth2.AtomicTokenStore = (*oauthStore)(nil)

func (o *oauthStore) manager() *manage.Manager {
	m := manage.NewManager()
	m.MapClientStorage(o)
	m.MapTokenStorage(o)
	m.MapAuthorizeGenerate(codes{})
	m.MapAccessGenerate(tokens{})
	m.SetAuthorizeCodeExp(codeLife)
	m.SetAuthorizeCodeTokenCfg(&manage.Config{AccessTokenExp: tokenLife})
	m.SetClientTokenCfg(&manage.Config{AccessTokenExp: tokenLife})
	m.SetValidateURIHandler(func(registered, uri string) error {
		if uri == "" || registered != uri {
			return access.ErrDenied
		}
		return nil
	})
	return m
}

func (o *oauthStore) GetByID(_ context.Context, id string) (oauth2.ClientInfo, error) {
	if id != o.app.ID {
		return nil, access.ErrDenied
	}
	return &o.principal, nil
}

func (o *oauthStore) audit(ctx context.Context, cause, action, result string) error {
	t := work.Trace{Space: o.space, Actor: o.app.ID, Subject: o.grant.Scope.MemberID, Target: o.grant.ID, Cause: cause}
	return o.service.Bus.Audit(ctx, o.tx, t, action, result)
}

func (o *oauthStore) Create(ctx context.Context, info oauth2.TokenInfo) error {
	g := o.grant
	if g.ID == "" || g.AppID != o.app.ID || info.GetClientID() != g.AppID || info.GetUserID() != g.Scope.MemberID || info.GetScope() != g.ID || info.GetRefresh() != "" {
		return access.ErrDenied
	}
	kind, value, challenge, life := "access", info.GetAccess(), "", info.GetAccessExpiresIn()
	if info.GetCode() != "" {
		if !o.IsPublic() || info.GetCodeChallengeMethod() != oauth2.CodeChallengeS256 || info.GetRedirectURI() != o.GetDomain() {
			return access.ErrDenied
		}
		kind, value, challenge, life = "code", info.GetCode(), info.GetCodeChallenge(), info.GetCodeExpiresIn()
	} else if o.IsPublic() != o.consumed {
		return access.ErrDenied
	}
	now := o.service.Bus.Now()
	o.expires = min(now.Add(life).UnixMilli(), g.Scope.ExpiresAt)
	if value == "" || o.expires-now.UnixMilli() < 1000 {
		return access.ErrDenied
	}
	if _, err := o.tx.ExecContext(ctx, "DELETE FROM client_sessions WHERE expires_at<=?", now.UnixMilli()); err != nil {
		return err
	}
	var count int
	if err := o.tx.QueryRowContext(ctx, "SELECT count(*) FROM client_sessions WHERE space_id=? AND app_id=? AND grant_id=? AND kind=?", o.space, g.AppID, g.ID, kind).Scan(&count); err != nil {
		return err
	}
	if count >= 64 {
		return access.ErrLimit
	}
	sid := rand.Text()
	if _, err := o.tx.ExecContext(ctx, `INSERT INTO client_sessions(id,digest,kind,space_id,app_id,revision,grant_id,member_id,issued_at,expires_at,challenge)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, sid, digest(value), kind, o.space, g.AppID, o.app.Revision, g.ID, g.Scope.MemberID, now.UnixMilli(), o.expires, challenge); err != nil {
		return err
	}
	return o.audit(ctx, sid, "clients."+kind, "ok")
}

func (o *oauthStore) ConsumeByCode(ctx context.Context, code string) (oauth2.TokenInfo, error) {
	if !o.IsPublic() || o.consumed {
		return nil, access.ErrDenied
	}
	now := o.service.Bus.Now().UnixMilli()
	var grantID, member, challenge, id string
	var expires int64
	err := o.tx.QueryRowContext(ctx, `SELECT id,grant_id,member_id,challenge,expires_at FROM client_sessions
 WHERE digest=? AND kind='code' AND space_id=? AND app_id=? AND revision=? AND expires_at>?`, digest(code), o.space, o.app.ID, o.app.Revision, now).Scan(&id, &grantID, &member, &challenge, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g, err := load(ctx, o.tx, o.space, o.app.ID, grantID)
	if err != nil {
		return nil, err
	}
	if g.Scope.MemberID != member {
		return nil, access.ErrDenied
	}
	if _, err := o.service.live(ctx, o.tx, o.app, g); err != nil {
		return nil, err
	}
	res, err := o.tx.ExecContext(ctx, "DELETE FROM client_sessions WHERE id=? AND kind='code'", id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return nil, access.ErrDenied
	}
	o.grant, o.consumed = g, true
	return &models.Token{ClientID: g.AppID, UserID: member, Scope: g.ID, Code: code, RedirectURI: o.GetDomain(),
		CodeCreateAt: time.Now(), CodeExpiresIn: time.Duration(expires-now) * time.Millisecond, CodeChallenge: challenge, CodeChallengeMethod: string(oauth2.CodeChallengeS256)}, nil
}

// No fallback to non-atomic code lookup. An access token is checked by the
// service together with current object policy, never as a standalone record.
func (*oauthStore) RemoveByCode(context.Context, string) error    { return access.ErrDenied }
func (*oauthStore) RemoveByAccess(context.Context, string) error  { return access.ErrDenied }
func (*oauthStore) RemoveByRefresh(context.Context, string) error { return access.ErrDenied }
func (*oauthStore) GetByCode(context.Context, string) (oauth2.TokenInfo, error) {
	return nil, access.ErrDenied
}

func (*oauthStore) GetByAccess(context.Context, string) (oauth2.TokenInfo, error) {
	return nil, access.ErrDenied
}

func (*oauthStore) GetByRefresh(context.Context, string) (oauth2.TokenInfo, error) {
	return nil, access.ErrDenied
}

func (*oauthStore) ConsumeByRefresh(context.Context, string) (oauth2.TokenInfo, error) {
	return nil, access.ErrDenied
}
