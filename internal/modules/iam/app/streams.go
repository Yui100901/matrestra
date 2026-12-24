package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"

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
	scope, err := s.grantState(ctx, tx, a, checks, false)
	if err != nil {
		return "", err
	}
	// Unrelated membership edits change the space revision. A peer losing
	// access must not interrupt a still-authorized reader.
	mac := hmac.New(sha256.New, s.impactKey)
	err = json.NewEncoder(mac).Encode([]any{"streams-v1", a.session, a.epoch, a.subject(), scope})
	return string(mac.Sum(nil)), err
}

// GrantStamp is session independent. Revoking and restoring an equivalent
// permission cannot resurrect a decision made against an older binding.
func (s *Service) GrantStamp(ctx context.Context, tx *sql.Tx, record access.Subject, checks ...access.ObjectCheck) (string, error) {
	if len(checks) == 0 || record.Person == "" || record.MemberRevision < 1 {
		return "", ErrDenied
	}
	a, err := liveMember(ctx, tx, record.Space, record.Member)
	if err != nil {
		return "", err
	}
	if a.member.Kind != "person" || a.person != record.Person || a.principal != record.Principal {
		return "", ErrDenied
	}
	a.member.Revision = record.MemberRevision
	for _, c := range checks {
		if s.catalog.byID[c.Point].Policy != "ordinary" {
			return "", ErrDenied
		}
	}
	scope, err := s.grantState(ctx, tx, a, checks, true)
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
}

func (s *Service) grantState(ctx context.Context, tx *sql.Tx, a identity, checks []access.ObjectCheck, allowSpace bool) (any, error) {
	type authorization struct {
		Check      access.ObjectCheck
		Generation int64
		Grants     []api.Source
	}
	var authorizations []authorization
	for _, check := range checks {
		scope := "object"
		if allowSpace && check.Target == (api.Scope{}) {
			scope = "space"
		} else if !domain.Valid(check.Target, false) {
			return nil, ErrDenied
		}
		grants, err := s.grantCandidates(ctx, tx, a, check.Point, scope)
		if err != nil {
			return nil, err
		}
		module, _, _ := strings.Cut(check.Point, ".")
		rev, err := s.bus.Generation(ctx, tx, module)
		if err != nil {
			return nil, ErrDenied
		}
		v := authorization{Check: check, Generation: rev}
		for _, g := range grants {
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
