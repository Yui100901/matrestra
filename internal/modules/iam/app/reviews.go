package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// A bounded window for the synthetic, reversible operation. Production
// release deadlines and artifacts belong to the future delivery module.
const ReviewLifetime = 10 * time.Minute

func (s *Service) RequestReview(ctx context.Context, in api.ObjectRef) (api.Review, error) {
	var out api.Review
	err := s.run(ctx, "review.request", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		v := s.objects[in.Module].Reviews
		if v == nil || a.person == "" || a.member.Kind != "person" {
			return ErrDenied
		}
		t, grants, err := s.target(ctx, tx, a, in, v.Request)
		if err != nil {
			return err
		}
		d := module.Decision{Space: a.space.ID, Requester: a.member.ID, Scope: t.Scope, Review: api.Review{
			ReviewRef: api.ReviewRef{Module: in.Module, ID: rand.Text(), Revision: 1}, TargetID: t.ID, TargetRevision: t.Revision,
			State: "pending", ExpiresAt: s.bus.Now().Add(ReviewLifetime).UnixMilli(),
		}}
		if err := remember(ctx, tx, d.ID, t, grants); err != nil {
			return err
		}
		// Execution authority must also exist when the request is frozen.
		if err := s.reviewPoint(ctx, tx, a, d, v.Execute, true); err != nil {
			return err
		}
		if err := v.Create(ctx, tx, d); err != nil {
			return err
		}
		out = d.Review
		return s.bus.Audit(ctx, tx, a.trace(d.ID), v.Request, "ok")
	})
	if err != nil {
		return api.Review{}, err
	}
	return out, nil
}

func (s *Service) reviewPoint(ctx context.Context, tx *sql.Tx, a identity, d module.Decision, point string, capture bool) error {
	t, grants, err := s.target(ctx, tx, a, api.ObjectRef{Module: d.Module, ID: d.TargetID}, point)
	if err != nil {
		return err
	}
	if d.Space != a.space.ID || d.TargetRevision != t.Revision || d.Scope != t.Scope {
		return ErrDenied
	}
	if capture {
		return remember(ctx, tx, d.ID, t, grants)
	}
	return original(ctx, tx, d.ID, t, grants)
}

func (s *Service) ApproveReview(ctx context.Context, in api.ReviewRef) (api.Review, error) {
	return s.advance(ctx, in, false)
}

func (s *Service) ExecuteReview(ctx context.Context, in api.ReviewRef) (api.Review, error) {
	return s.advance(ctx, in, true)
}

// The actor must be the applicant for execution or the independent approver
// for approval. Resolve both people from current space memberships on every
// transition, even when the same person has more than one entry point.
func (s *Service) advance(ctx context.Context, in api.ReviewRef, execute bool) (api.Review, error) {
	action, expected := "review.approve", "pending"
	if execute {
		action, expected = "review.execute", "approved"
	}
	var out api.Review
	err := s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		p := s.objects[in.Module]
		v := p.Reviews
		if v == nil {
			return ErrDenied
		}
		if enabled, err := s.enabled(ctx, tx, v.Request); err != nil {
			return err
		} else if !enabled {
			return ErrDenied
		}
		d, err := v.Load(ctx, tx, a.space.ID, in.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if d.Space != a.space.ID || d.ReviewRef != in || d.State != expected || d.ExpiresAt <= s.bus.Now().UnixMilli() {
			return ErrDenied
		}
		if execute {
			if a.member.ID != d.Requester {
				return ErrDenied
			}
		} else {
			d.Approver = a.member.ID
		}
		requester, err := liveMember(ctx, tx, d.Space, d.Requester)
		if err != nil {
			return err
		}
		reviewer, err := liveMember(ctx, tx, d.Space, d.Approver)
		if err != nil {
			return err
		}
		if !independent(requester, reviewer) {
			return ErrDenied
		}
		for _, point := range []string{v.Request, v.Execute} {
			if err := s.reviewPoint(ctx, tx, requester, d, point, false); err != nil {
				return err
			}
		}
		if err := s.reviewPoint(ctx, tx, reviewer, d, v.Approve, !execute); err != nil {
			return err
		}
		d.Revision++
		d.State = "approved"
		point := v.Approve
		if execute {
			d.State = "consumed"
			point = v.Execute
		}
		if d.ExpiresAt <= s.bus.Now().UnixMilli() {
			return ErrDenied
		}
		if err := v.Advance(ctx, tx, d); errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		} else if err != nil {
			return err
		}
		if execute {
			if err := p.Apply(ctx, tx, d.Space, d.TargetID, v.Execute, d.ID); err != nil {
				return err
			}
		}
		out = d.Review
		return s.bus.Audit(ctx, tx, a.trace(d.ID), point, "ok")
	})
	if err != nil {
		return api.Review{}, err
	}
	return out, nil
}

func independent(applicant, reviewer identity) bool {
	return applicant.person != "" && reviewer.person != "" && applicant.person != reviewer.person &&
		applicant.principal != reviewer.principal && applicant.member.Kind == "person" && reviewer.member.Kind == "person"
}
