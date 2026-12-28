package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// StreamStamp binds an ephemeral cursor to the current login, module
// generations and effective object grants. Call again before every delivery.
func (s *Service) StreamStamp(ctx context.Context, tx *sql.Tx, checks ...access.ObjectCheck) (string, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return "", err
	}
	if a.mustChange || len(checks) == 0 {
		return "", ErrDenied
	}
	state, changed, err := s.bus.SpaceState(ctx, tx, a.space.ID)
	if err != nil {
		return "", err
	}
	if state != "active" {
		return "", ErrDenied
	}
	scope, err := s.grantState(ctx, tx, a, checks, nil)
	if err != nil {
		return "", err
	}
	// Unrelated membership edits change the space revision. A peer losing
	// access must not interrupt a still-authorized reader.
	mac := hmac.New(sha256.New, s.impactKey)
	err = json.NewEncoder(mac).Encode([]any{"streams-v1", a.session, a.epoch, a.subject(), changed, scope})
	return string(mac.Sum(nil)), err
}

// GrantStamp is session independent. Revoking and restoring an equivalent
// permission cannot resurrect a decision made against an older binding.
func (s *Service) GrantStamp(ctx context.Context, tx *sql.Tx, record access.Subject, checks ...access.ObjectCheck) (string, error) {
	lookup, err := s.GrantLookup(ctx, tx, record)
	if err != nil {
		return "", err
	}
	return lookup(tx, checks...)
}

// ObjectStamp identifies the principal itself. The person who registered a
// machine does not become its actor. Approval, execution under review and
// space-wide management rights are deliberately outside this contract.
func (s *Service) ObjectStamp(ctx context.Context, tx *sql.Tx, space, member, kind string, checks ...access.ObjectCheck) (string, error) {
	if tx == nil || (kind != "person" && kind != "application") {
		return "", ErrDenied
	}
	if err := s.requireDispatchSpace(ctx, tx, space); err != nil {
		return "", err
	}
	a, err := liveMember(ctx, tx, space, member)
	if err != nil {
		return "", err
	}
	if kind != a.member.Kind {
		return "", ErrDenied
	}
	for _, check := range checks {
		p := s.catalog.byID[check.Point]
		if p.Policy != "ordinary" || p.Scope != "object" {
			return "", ErrDenied
		}
	}
	scope, err := s.grantState(ctx, tx, a, checks, make(map[pointKey]sources))
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal([]any{"objects-v1", space, member, kind, a.principal, a.member.Revision, a.epoch, scope})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type pointKey struct{ point, scope string }
type sources struct {
	grants     []api.Source
	generation int64
}

type readsKey struct{}

// Private to IAM. A caller can request reuse but cannot supply candidates.
// Bind to the exact service, transaction and subject (including revision).
type grantReads struct {
	service *Service
	tx      *sql.Tx
	mu      sync.Mutex
	actors  map[access.Subject]map[pointKey]sources
}

// WithGrantReads scopes repeated lookups to one part of a writer that
// cannot change grants or module state. Each check still resolves the member,
// checks the current time and matches the concrete scope independently.
func (s *Service) WithGrantReads(ctx context.Context, tx *sql.Tx) context.Context {
	if s.grantReadsFor(ctx, tx) != nil {
		return ctx
	}
	return context.WithValue(ctx, readsKey{}, &grantReads{
		service: s, tx: tx, actors: make(map[access.Subject]map[pointKey]sources),
	})
}

func (s *Service) grantReadsFor(ctx context.Context, tx *sql.Tx) *grantReads {
	reads, _ := ctx.Value(readsKey{}).(*grantReads)
	if reads == nil || reads.service != s || reads.tx != tx {
		return nil
	}
	return reads
}

// GrantLookup amortizes binding and module reads across a single preflight.
// Callers must not mutate policy in this transaction. Dispatch obtains a fresh
// lookup, including when a command was admitted in an earlier transaction.
func (s *Service) GrantLookup(ctx context.Context, tx *sql.Tx, record access.Subject) (access.GrantLookup, error) {
	if tx == nil || record.Person == "" || record.MemberRevision < 1 {
		return nil, ErrDenied
	}
	if err := s.requireDispatchSpace(ctx, tx, record.Space); err != nil {
		return nil, err
	}
	a, err := liveMember(ctx, tx, record.Space, record.Member)
	if err != nil {
		return nil, err
	}
	if a.member.Kind != "person" || a.person != record.Person || a.principal != record.Principal {
		return nil, ErrDenied
	}
	if a.member.Revision != record.MemberRevision {
		return nil, ErrDenied
	}
	reads := s.grantReadsFor(ctx, tx)
	var candidates map[pointKey]sources
	if reads != nil {
		reads.mu.Lock()
		candidates = reads.actors[record]
		if candidates == nil {
			candidates = make(map[pointKey]sources)
			reads.actors[record] = candidates
		}
		reads.mu.Unlock()
	} else {
		candidates = make(map[pointKey]sources)
	}
	return func(current *sql.Tx, checks ...access.ObjectCheck) (string, error) {
		if current != tx || len(checks) == 0 {
			return "", ErrDenied
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		for _, c := range checks {
			if s.catalog.byID[c.Point].Policy != "ordinary" {
				return "", ErrDenied
			}
		}
		if reads != nil {
			reads.mu.Lock()
			defer reads.mu.Unlock()
		}
		scope, err := s.grantState(ctx, tx, a, checks, candidates)
		if err != nil {
			return "", err
		}
		// The stored value is an internal comparison digest, never an
		// authorization token. It must survive a controller restart.
		raw, err := json.Marshal([]any{"grants-v1", record, scope})
		if err != nil {
			return "", err
		}
		hash := sha256.Sum256(raw)
		return hex.EncodeToString(hash[:]), nil
	}, nil
}

func (s *Service) grantState(ctx context.Context, tx *sql.Tx, a identity, checks []access.ObjectCheck, cache map[pointKey]sources) (any, error) {
	type authorization struct {
		Check      access.ObjectCheck
		Generation int64
		Grants     []api.Source
	}
	// StreamStamp accepts objects only. Share candidate reads within this
	// evaluation, but still check each scope and time window separately.
	allowSpace := cache != nil
	if cache == nil {
		cache = make(map[pointKey]sources)
	}
	var authorizations []authorization
	for _, check := range checks {
		scope := "object"
		if allowSpace && check.Target == (api.Scope{}) {
			scope = "space"
		} else if !domain.Valid(check.Target, false) {
			return nil, ErrDenied
		}
		key := pointKey{check.Point, scope}
		source, ok := cache[key]
		if !ok {
			grants, err := s.grantCandidates(ctx, tx, a, check.Point, scope, true)
			if err != nil {
				return nil, err
			}
			module, _, _ := strings.Cut(check.Point, ".")
			rev, err := s.bus.Generation(ctx, tx, module)
			if err != nil {
				return nil, ErrDenied
			}
			source = sources{grants: grants, generation: rev}
			cache[key] = source
		}
		v := authorization{Check: check, Generation: source.generation}
		now := s.bus.Now().UnixMilli()
		for _, g := range source.grants {
			if !domain.Active(now, g.StartsAt, g.EndsAt) {
				continue
			}
			matches := scope == "space" && g.Scope == domain.Whole || scope == "object" && domain.Covers(g.Scope, check.Target)
			if g.MemberRevision == a.member.Revision && matches {
				v.Grants = append(v.Grants, g)
			}
		}
		if len(v.Grants) == 0 {
			return nil, ErrDenied
		}
		authorizations = append(authorizations, v)
	}
	return authorizations, nil
}
