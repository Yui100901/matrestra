package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type transition struct {
	Change api.ReleaseCommand
	Before release
	Actor  access.Subject
	Grant  string
}

func (s *Service) inspectRelease(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ReleaseCommand) (transition, error) {
	var item transition
	if _, err := s.authorize(ctx, tx, a, c.ProjectID, "delivery.artifacts"); err != nil {
		return item, err
	}
	r, err := readRelease(ctx, tx, a.Space, c.ID)
	if err != nil {
		return item, err
	}
	if r.ReleaseRef != c.ReleaseRef || r.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return item, access.ErrConflict
	}
	item = transition{Before: r, Actor: a, Change: c}
	if c.Action == "approve" || c.Action == "reject" {
		if !validExplanation(c.Comment) {
			return item, access.ErrInvalid
		}
		if r.State != "pending" || !distinct(a, r.Requester) {
			return item, access.ErrDenied
		}
		item.Grant, err = s.releaseGrant(ctx, tx, a, r, true)
		if err != nil {
			return item, err
		}
		if c.Action == "reject" {
			return item, nil
		}
	} else {
		if a != r.Requester || c.Comment != "" {
			return item, access.ErrDenied
		}
		switch c.Action {
		case "request":
			if r.State != "preview" {
				return item, access.ErrConflict
			}
		case "execute":
			if r.State != "approved" {
				return item, access.ErrConflict
			}
			if err := confirmDecision(ctx, tx, r); err != nil {
				return item, err
			}
		case "withdraw":
			if r.State != "approved" && r.State != "pending" {
				return item, access.ErrConflict
			}
			_, err = s.authorize(ctx, tx, a, c.ProjectID, "delivery.request")
			return item, err
		default:
			return item, access.ErrInvalid
		}
	}
	return item, s.checkRelease(ctx, tx, r, c.Action == "execute")
}

// CheckRelease validates the exact version, role and proposed decision
// without requesting credentials, issuing a ticket, or contacting a host.
func (s *Service) CheckRelease(ctx context.Context, c api.ReleaseCommand) error {
	return s.Run(ctx, "delivery.release_check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := s.inspectRelease(ctx, tx, a, c)
		return err
	})
}

func (s *Service) ReviewRelease(ctx context.Context, in api.ReleaseReview) (api.Ticket, error) {
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectRelease(ctx, tx, a, in.Change)
	}
	if in.Change.Action == "approve" || in.Change.Action == "execute" {
		// Only approval and execution grant or exercise production write access.
		if err := s.CheckRelease(ctx, in.Change); err != nil {
			return api.Ticket{}, err
		}
		return s.Confirm(ctx, in.Proof, "delivery.release", "", inspect)
	}
	return s.Acknowledge(ctx, "delivery.release", "", inspect)
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, a access.Subject, id, action, detail string) error {
	index := rand.Text()
	_, err := tx.ExecContext(ctx, "INSERT INTO delivery_release_log(space_id,release_id,id,actor,at,action,detail) VALUES(?,?,?,?,?,?,?)", a.Space, id, index, a.Member, s.Bus.Now().UnixMilli(), action, detail)
	if err != nil {
		return err
	}
	return s.Audit(ctx, tx, a, "delivery."+action, id+"."+index)
}

func storeRelease(ctx context.Context, tx *sql.Tx, r *release) error {
	r.Revision++
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE delivery_releases SET revision=?,state=?,snapshot=? WHERE space_id=? AND id=? AND revision=?", r.Revision, r.State, raw, r.Requester.Space, r.ID, r.Revision-1)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return access.ErrConflict
	}
	return nil
}

// Observe without holding the writer. The final transaction below rechecks
// the exact decision, reserves every physical target and consumes once.
// Each activation subsequently rechecks its actual baseline under flock.
func (s *Service) verifyReleaseTargets(ctx context.Context, c api.ReleaseCommand) error {
	var r release
	err := s.Run(ctx, "delivery.release_check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		item, err := s.inspectRelease(ctx, tx, a, c)
		r = item.Before
		return err
	})
	if err != nil {
		return err
	}
	for _, d := range r.Steps {
		reply, err := s.exchange(ctx, d, "inspect", domain.Content{}, func(ctx context.Context, tx *sql.Tx) error {
			current, err := readRelease(ctx, tx, r.Requester.Space, r.ID)
			if err != nil {
				return err
			}
			if current.Revision != r.Revision || current.State != "approved" {
				return access.ErrConflict
			}
			if err = s.people(ctx, tx, current, true); err != nil {
				return err
			}
			_, err = s.validatePlan(ctx, tx, d)
			return err
		})
		if err != nil {
			return err
		}
		if reply.State != "observed" || reply.Actual != d.Before {
			return access.ErrConflict
		}
	}
	return nil
}

func (s *Service) ApplyRelease(ctx context.Context, in api.ReleaseApply) (api.ProductionRelease, error) {
	c := in.Change
	if c.Action == "execute" {
		if in.Token == "" {
			return api.ProductionRelease{}, access.ErrDenied
		}
		if err := s.verifyReleaseTargets(ctx, c); err != nil {
			return api.ProductionRelease{}, err
		}
	}
	var out api.ProductionRelease
	err := s.Run(ctx, "delivery.release", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		item, err := s.inspectRelease(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if c.Action == "approve" || c.Action == "execute" {
			err = s.Consume(ctx, tx, in.Token, "delivery.release", item)
		} else if c.Action != "request" || in.Token != "" {
			err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.release", item)
		}
		if err != nil {
			return err
		}
		r := item.Before
		now := s.Bus.Now().UnixMilli()
		switch c.Action {
		case "request":
			r.State, r.RequestedAt = "pending", now
			if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_holds(space_id,artifact_id,consumer) VALUES(?,?,?)", a.Space, r.ArtifactID, "release."+r.ID); err != nil {
				return err
			}
		case "withdraw":
			r.State, r.FinishedAt = "withdrawn", now
		case "approve", "reject":
			r.State = "approved"
			if c.Action == "reject" {
				r.State, r.FinishedAt = "rejected", now
			}
			r.Reviewer, r.ReviewGrant, r.Approver, r.DecidedAt, r.Decision, r.Comment = a, item.Grant, a.Member, now, c.Action, c.Comment
			raw, err := json.Marshal(item)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_decisions(space_id,release_id,id,actor,at,decision,detail,snapshot) VALUES(?,?,?,?,?,?,?,?)", a.Space, r.ID, rand.Text(), a.Member, now, c.Action, c.Comment, raw); err != nil {
				return err
			}
		case "execute":
			r.JobID, err = s.Bus.Enqueue(ctx, tx, work.Trace{Space: a.Space, Actor: a.Principal, Subject: a.Member, Target: r.ID, Cause: r.ID}, work.Spec{Module: "delivery", Kind: "release", Recovery: work.Retry}, s.Bus.Now())
			if err != nil {
				return err
			}
			r.State, r.StartedAt, r.Executor = "running", now, a.Member
			for i := range r.Steps {
				d := &r.Steps[i]
				d.JobID = r.JobID
				if err = s.reserve(ctx, tx, d); err != nil {
					return err
				}
			}
		default:
			return access.ErrDenied
		}
		if err = storeRelease(ctx, tx, &r); err != nil {
			return err
		}
		if err = s.event(ctx, tx, a, r.ID, c.Action, c.Comment); err != nil {
			return err
		}
		out = r.ProductionRelease
		return nil
	})
	if err != nil {
		return api.ProductionRelease{}, err
	}
	return out, nil
}

// Compare the signed-off snapshot, excluding only evolving runtime fields.
func confirmDecision(ctx context.Context, tx *sql.Tx, r release) error {
	var raw []byte
	var decision transition
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_decisions WHERE space_id=? AND release_id=? AND decision='approve'", r.Requester.Space, r.ID).Scan(&raw)
	if err != nil || json.Unmarshal(raw, &decision) != nil {
		return access.ErrDenied
	}
	original := decision.Before
	if decision.Change.Action != "approve" || decision.Change.ReleaseRef != original.ReleaseRef ||
		decision.Change.Comment != r.Comment || decision.Actor != r.Reviewer || decision.Grant != r.ReviewGrant {
		return access.ErrDenied
	}
	if original.State != "pending" || original.ID != r.ID || original.ProjectID != r.ProjectID ||
		original.Requester != r.Requester || original.RequestGrant != r.RequestGrant ||
		original.Applicant != r.Applicant || r.Applicant != r.Requester.Member ||
		original.CreatedAt != r.CreatedAt || original.RequestedAt != r.RequestedAt || original.ExpiresAt != r.ExpiresAt ||
		original.Reason != r.Reason || original.Risk != r.Risk || original.DataChange != r.DataChange ||
		original.ArtifactID != r.ArtifactID || original.RestoreID != r.RestoreID || len(original.Steps) != len(r.Steps) {
		return access.ErrDenied
	}
	for i, step := range original.Steps {
		d := r.Steps[i]
		if !samePlan(step, d) {
			return access.ErrDenied
		}
	}
	return nil
}
