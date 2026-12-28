package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Access is internal to the current transaction. Only Client is durable.
// SessionID is an unrelated random identifier, never a bearer credential.
type Access struct {
	Client    contract.Client
	Scope     api.ClientScope
	Exposure  contract.Exposure
	ExpiresAt int64
}

func (s *Service) Access(ctx context.Context, tx *sql.Tx, bearer string) (Access, error) {
	if !strings.HasPrefix(bearer, "ctrl_") || !domain.Identifier(bearer) {
		return Access{}, access.ErrSession
	}
	return s.session(ctx, tx, "", digest(bearer))
}

func (s *Service) session(ctx context.Context, tx *sql.Tx, id string, hash []byte) (Access, error) {
	var v Access
	if err := s.Bus.Require(ctx, tx, "clients"); err != nil {
		return v, exposed(err)
	}
	c := &v.Client
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT id,space_id,app_id,revision,grant_id,member_id,expires_at FROM client_sessions
 WHERE (id=? OR digest=?) AND kind='access' AND expires_at>?`, id, hash, s.Bus.Now().UnixMilli()).Scan(&c.SessionID, &c.Space, &c.AppID, &revision, &c.GrantID, &c.Subject, &v.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Access{}, access.ErrSession
	}
	if err != nil {
		return Access{}, err
	}
	if err := s.Bus.RequireSpace(ctx, tx, c.Space); err != nil {
		return Access{}, access.ErrSession
	}
	app, err := application(ctx, tx, c.Space, c.AppID)
	if err != nil {
		return Access{}, err
	}
	if app.Revision != revision {
		return Access{}, access.ErrSession
	}
	g, err := load(ctx, tx, c.Space, c.AppID, c.GrantID)
	if err != nil {
		return Access{}, err
	}
	if g.Scope.MemberID != c.Subject {
		return Access{}, access.ErrDenied
	}
	v.Exposure, err = s.live(ctx, tx, app, g)
	if errors.Is(err, access.ErrConflict) || errors.Is(err, access.ErrInvalid) {
		return Access{}, access.ErrDenied
	}
	if err != nil {
		return Access{}, err
	}
	c.Stamp = g.Stamp
	c.TimeoutSeconds = g.Scope.TimeoutSeconds
	v.Scope = g.Scope
	return v, nil
}

type accessKey struct{}
type admission struct {
	tx     *sql.Tx
	access Access
}

// Only Submit and Result pass this proof across a synchronous call made
// directly after Access. It cannot survive a new transaction or a wake.
func verified(ctx context.Context, tx *sql.Tx, v Access) context.Context {
	return context.WithValue(ctx, accessKey{}, admission{tx: tx, access: v})
}

// CheckClient re-evaluates a saved caller, including at the transport's final
// delivery gate. It cannot be used to mint a new client or authenticate HTTP.
func (s *Service) CheckClient(ctx context.Context, tx *sql.Tx, c contract.Client, op api.SceneOperation) error {
	if c.SessionID == "" || op.Source != "APP" {
		return access.ErrDenied
	}
	proof, ok := ctx.Value(accessKey{}).(admission)
	v := proof.access
	if !ok || tx == nil || proof.tx != tx || v.Client != c {
		var err error
		v, err = s.session(ctx, tx, c.SessionID, nil)
		if errors.Is(err, access.ErrSession) {
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
	}
	if v.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return access.ErrDenied
	}
	if v.Client != c || v.Scope.InstanceID != op.Ref.InstanceID || v.Scope.BindingRevision != op.BindingRevision || !slices.ContainsFunc(v.Scope.Operations, func(o api.ClientOperation) bool { return o.Key == op.Ref.Key && o.Version == op.Ref.Version }) {
		return access.ErrDenied
	}
	return nil
}
