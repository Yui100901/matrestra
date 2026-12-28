// Package app owns authentication and authorization. Public callers pass an
// opaque session via WithSession, never a client-selected principal or tenant.
package app

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/argon2"
)

var (
	ErrDenied    = access.ErrDenied
	ErrSession   = access.ErrSession
	ErrInvalid   = access.ErrInvalid
	ErrConflict  = access.ErrConflict
	ErrClosed    = access.ErrClosed
	ErrLimit     = access.ErrLimit
	ErrLastAdmin = access.ErrLastAdmin
)

const (
	SessionLifetime = 12 * time.Hour
	CodeLifetime    = 10 * time.Minute
)

type Service struct {
	authenticator cipher.AEAD
	impactKey     []byte
	catalog       catalog
	objects       map[string]module.ObjectProvider
	spaceHooks    []module.SpaceHooks
	bus           *work.Bus
	hashing       chan struct{}
}

// Limit memory consumed by password verification independently of the DB
// writer. Hashing must never run inside a transaction.
func New(b *work.Bus, bundles []module.Bundle) (*Service, error) {
	var defs []module.Definition
	for _, bundle := range bundles {
		def, err := module.Parse(bundle.Manifest)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	c, err := compile(defs)
	if err != nil {
		return nil, err
	}
	s := &Service{impactKey: []byte(rand.Text()), bus: b, catalog: c, hashing: make(chan struct{}, 2), objects: map[string]module.ObjectProvider{}}
	for i, b := range bundles {
		if b.Space != nil {
			s.spaceHooks = append(s.spaceHooks, *b.Space)
		}
		if b.Objects != nil {
			provider := *b.Objects
			if provider.Source != "" {
				if !provider.ScopeOnly || provider.List != nil || !slices.Contains(defs[i].Requires, provider.Source) {
					return nil, ErrInvalid
				}
				for j, dep := range defs {
					if dep.ID == provider.Source && bundles[j].Objects != nil && bundles[j].Objects.ScopeOnly {
						provider.List = bundles[j].Objects.List
					}
				}
			}
			if err := s.registerObjects(defs[i].ID, provider); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

type spaceKey struct{}

// WithExpectedSpace is an additional stale-tab fence. The session alone
// selects the space. A supplied ID may restrict that selection, never change it.
func WithExpectedSpace(ctx context.Context, space string) context.Context {
	if space == "" {
		return ctx
	}
	return context.WithValue(ctx, spaceKey{}, space)
}

type sessionKey struct{}
type digest [sha256.Size]byte

func WithSession(ctx context.Context, token string) context.Context {
	if token == "" || len(token) > 128 {
		return ctx
	}
	return context.WithValue(ctx, sessionKey{}, digest(sha256.Sum256([]byte(token))))
}

func (s *Service) hash(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, ErrLimit
	}
	return argon2.IDKey([]byte(password), salt, 2, 64*1024, 2, 32), nil
}

func validPassword(password string) bool {
	return len(password) <= 256 && utf8.ValidString(password) && utf8.RuneCountInString(strings.TrimSpace(password)) >= 12
}

func (s *Service) password(ctx context.Context, password string) ([]byte, []byte, error) {
	if !validPassword(password) {
		return nil, nil, ErrInvalid
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	value, err := s.hash(ctx, password, salt)
	return salt, value, err
}

var handle = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,47}$`)

func name(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= 64 && strings.IndexFunc(value, unicode.IsControl) < 0
}

type identity struct {
	member                     api.Member
	space                      api.Space
	principal, person, session string
	expiry, epoch, revision    int64
	mustChange                 bool
	rootPrompt                 bool
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) current(ctx context.Context, q queryer) (identity, error) {
	var a identity
	key, ok := ctx.Value(sessionKey{}).(digest)
	if !ok {
		return a, ErrSession
	}
	err := q.QueryRowContext(ctx, `SELECT m.id,m.handle,m.display_name,p.kind,m.enabled,m.revision,
  z.id,z.slug,z.name,z.revision,p.id,coalesce(p.person_id,''),p.must_change,p.epoch,t.id,t.expires_at,
  p.id IS i.root_principal,p.id IS i.root_principal AND i.root_prompt=1
 FROM sessions t JOIN memberships m ON m.id=t.member_id JOIN principals p ON p.id=m.principal_id
 JOIN iam_setup i ON i.singleton=1
 JOIN spaces z ON z.id=m.space_id WHERE t.token_hash=? AND t.epoch=p.epoch AND t.expires_at>?
 AND m.enabled=1 AND p.enabled=1 AND p.kind='person'`, key[:], s.bus.Now().UnixMilli()).Scan(
		&a.member.ID, &a.member.Handle, &a.member.DisplayName, &a.member.Kind, &a.member.Enabled, &a.member.Revision,
		&a.space.ID, &a.space.Slug, &a.space.Name, &a.revision, &a.principal, &a.person, &a.mustChange, &a.epoch, &a.session, &a.expiry,
		&a.member.InstallationRoot, &a.rootPrompt)
	if errors.Is(err, sql.ErrNoRows) {
		return identity{}, ErrSession
	}
	if expected, _ := ctx.Value(spaceKey{}).(string); err == nil && expected != "" && expected != a.space.ID {
		return identity{}, ErrSession
	}
	return a, err
}

func (s *Service) RecordRejection(ctx context.Context, action string) {
	a, _ := s.current(ctx, s.bus.DB.Read())
	_ = s.reject(ctx, a, action, ErrDenied)
}

// SessionVersion stays server-side. Module transitions require a fresh
// capability check without invalidating unrelated editors in the same session.
type SessionVersion struct {
	Identity string
	Modules  int64
	Spaces   string
}

// Read only the caller's enabled memberships. The last two parameters
// select a single target (id, "") or all other spaces (nil, current).
// The same complete administrator predicate governs both management
// operations and the change notifications that invalidate open details.
const visibleMemberships = `SELECT m.id,z.id,z.name,z.slug,EXISTS(
 SELECT 1 FROM role_bindings b JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN binding_scopes c ON c.binding_id=b.id
 WHERE b.space_id=m.space_id AND b.member_id=m.id AND r.builtin IN ('space_admin','installation_root')
 AND r.state='active' AND b.revoked_at IS NULL AND b.starts_at<=? AND (b.ends_at=0 OR b.ends_at>?)
 AND c.project='*' AND c.environment='*' AND c.node='*' AND c.object_id='*')
 FROM memberships m JOIN spaces z ON z.id=m.space_id
 WHERE m.principal_id=? AND m.enabled=1 AND m.space_id=coalesce(?,m.space_id) AND m.space_id<>?
 ORDER BY m.id`

func (s *Service) spaceMembership(ctx context.Context, tx *sql.Tx, principal, id string) (api.Space, string, bool, error) {
	var space api.Space
	var member string
	var admin bool
	now := s.bus.Now().UnixMilli()
	err := tx.QueryRowContext(ctx, visibleMemberships, now, now, principal, id, "").
		Scan(&member, &space.ID, &space.Name, &space.Slug, &admin)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Space{}, "", false, ErrDenied
	}
	return space, member, admin, err
}

// Only the viewer's own other active memberships can affect the space
// selector or an open management target. Never observe another tenant's
// global revision, roster, count, or other users' role changes.
func (s *Service) otherSpaces(ctx context.Context, a identity, now int64) (string, error) {
	if a.mustChange {
		return "", nil
	}
	rows, err := s.bus.DB.Read().QueryContext(ctx, visibleMemberships, now, now, a.principal, nil, a.space.ID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var state strings.Builder
	for rows.Next() {
		var member string
		var space api.Space
		var admin bool
		if err := rows.Scan(&member, &space.ID, &space.Name, &space.Slug, &admin); err != nil {
			return "", err
		}
		state.WriteString(strconv.Quote(member))
		state.WriteString(strconv.Quote(space.Name))
		state.WriteString(strconv.FormatBool(admin))
	}
	return state.String(), rows.Err()
}

func (s *Service) SessionState(ctx context.Context) (SessionVersion, error) {
	a, err := s.current(ctx, s.bus.DB.Read())
	if err != nil {
		return SessionVersion{}, err
	}
	// Include the last crossed boundary, even when there has been no
	// mutation since the previous probe.
	var start, end int64
	now := s.bus.Now().UnixMilli()
	if err := s.bus.DB.Read().QueryRowContext(ctx, `SELECT coalesce(max(CASE WHEN starts_at<=? THEN starts_at ELSE 0 END),0),
  coalesce(max(CASE WHEN ends_at<=? THEN ends_at ELSE 0 END),0)
  FROM role_bindings WHERE space_id=? AND member_id=? AND revoked_at IS NULL`, now, now, a.space.ID, a.member.ID).Scan(&start, &end); err != nil {
		return SessionVersion{}, err
	}
	spaces, err := s.otherSpaces(ctx, a, now)
	if err != nil {
		return SessionVersion{}, err
	}
	modules, err := s.bus.ModuleRevision(ctx)
	if err != nil {
		return SessionVersion{}, err
	}
	return SessionVersion{
		Identity: a.version() + "." + strconv.FormatInt(start, 10) + "." + strconv.FormatInt(end, 10),
		Modules:  modules,
		Spaces:   spaces,
	}, nil
}

func (a identity) version() string {
	return a.session + "." + strconv.FormatInt(a.epoch, 10) + "." + strconv.FormatInt(a.revision, 10) + "." + strconv.FormatInt(a.member.Revision, 10)
}

func (a identity) trace(target string) work.Trace {
	if a.space.ID == "" {
		return work.Trace{Space: "platform", Actor: "anonymous", Subject: "anonymous", Target: target, Cause: rand.Text()}
	}
	return work.Trace{Space: a.space.ID, Actor: a.principal, Subject: a.member.ID, Target: target, Cause: rand.Text()}
}

// A denied transaction must not commit its partial mutation. Record the
// rejection separately, using only trusted identifiers.
func (s *Service) reject(ctx context.Context, a identity, action string, reason error) error {
	if reason == nil {
		return nil
	}
	if !errors.Is(reason, ErrSession) && !errors.Is(reason, ErrDenied) && !errors.Is(reason, ErrLastAdmin) && !errors.Is(reason, ErrConflict) && !errors.Is(reason, ErrClosed) && !errors.Is(reason, work.ErrUnavailable) {
		return reason
	}
	if err := s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return s.bus.Audit(ctx, tx, a.trace("iam"), action, "denied")
	}); err != nil {
		return err
	}
	return reason
}

type operation func(context.Context, *sql.Tx, identity) error

func (s *Service) run(ctx context.Context, action, permission string, do operation) error {
	return s.transact(ctx, action, permission, func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !spaceControl(action) {
			if err := s.bus.RequireSpace(ctx, tx, a.space.ID); err != nil {
				return err
			}
		}
		return do(ctx, tx, a)
	}, s.bus.DB.Write)
}

func (s *Service) view(ctx context.Context, action, permission string, do operation) error {
	return s.transact(ctx, action, permission, do, s.bus.DB.View)
}

func (s *Service) transact(ctx context.Context, action, permission string, do operation, transact func(context.Context, func(context.Context, *sql.Tx) error) error) error {
	var a identity
	err := transact(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		a, err = s.current(ctx, tx)
		if err != nil {
			return err
		}
		if a.mustChange && action != "account.read" && action != "account.password" && action != "account.logout" {
			return ErrDenied
		}
		if permission != "" {
			if err := s.authorize(ctx, tx, a, permission); err != nil {
				return err
			}
		}
		return do(ctx, tx, a)
	})
	return s.reject(ctx, a, action, err)
}

func (s *Service) issue(ctx context.Context, tx *sql.Tx, member string, epoch int64, expires int64) (string, error) {
	token := rand.Text()
	key := sha256.Sum256([]byte(token))
	now := s.bus.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=?", now); err != nil {
		return "", err
	}
	source, _ := ctx.Value(sourceKey{}).(sessionSource)
	id := rand.Text()
	// Separate random draws for the cookie, revocation ID and display marker.
	for {
		marker := rand.Text()[:8]
		res, err := tx.ExecContext(ctx, `INSERT INTO sessions(token_hash,id,member_id,epoch,created_at,expires_at,client_system,client_browser,marker)
 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(member_id,marker) DO NOTHING`,
			key[:], id, member, epoch, now, expires, source.system, source.browser, marker)
		if err != nil {
			return "", err
		}
		if n, err := res.RowsAffected(); err != nil {
			return "", err
		} else if n == 1 {
			return token, nil
		}
	}
}

// Verify compares against the current password outside the writer. The
// caller must also check the session and epoch again in its write transaction.
func (s *Service) Verify(ctx context.Context, password string) error {
	a, err := s.current(ctx, s.bus.DB.Read())
	if err != nil {
		return err
	}
	if len(password) > 256 {
		return ErrInvalid
	}
	key := sha256.Sum256([]byte("reauth\x00" + a.principal))
	if err := s.limited(ctx, s.bus.DB.Read(), key[:]); err != nil {
		return err
	}
	var salt, want []byte
	if err := s.bus.DB.Read().QueryRowContext(ctx, "SELECT password_salt,password_hash FROM principals WHERE id=? AND epoch=?", a.principal, a.epoch).Scan(&salt, &want); err != nil {
		return ErrSession
	}
	got, err := s.hash(ctx, password, salt)
	if err != nil {
		return err
	}
	match := subtle.ConstantTimeCompare(want, got) == 1
	err = s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		current, err := s.current(ctx, tx)
		if err != nil {
			return err
		}
		if current.session != a.session || current.epoch != a.epoch {
			return ErrSession
		}
		if err := s.limited(ctx, tx, key[:]); err != nil {
			return err
		}
		if match {
			_, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE key_hash=?", key[:])
			return err
		}
		now := s.bus.Now()
		if _, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE retry_at<=?", now.UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sign_in_limits VALUES(?,1,?)
   ON CONFLICT(key_hash) DO UPDATE SET failures=failures+1`, key[:], now.Add(time.Minute).UnixMilli()); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace("iam"), "account.verify", "denied")
	})
	if err != nil {
		return err
	}
	if !match {
		return ErrDenied
	}
	return nil
}
