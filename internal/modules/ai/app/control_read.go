package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) canReadControl(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget) bool {
	_, err := s.GrantStamp(ctx, tx, a, objectChecks(t, false)...)
	return err == nil
}

func (s *Service) AssistantControls(ctx context.Context) (api.AssistantControls, error) {
	out := api.AssistantControls{Tools: []api.AssistantTool{}, Members: []api.Recipient{}, Grants: []api.ControlGrant{}}
	err := s.Run(ctx, "ai.control.list", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		manager := s.Authority.Check(ctx, tx, controlManage) == nil
		owner := s.Authority.Check(ctx, tx, request) == nil
		if !manager && !owner {
			return nil
		}
		if manager {
			for _, tool := range controlTools {
				if _, err := s.provider(ctx, tx, tool.ID); err == nil {
					out.Tools = append(out.Tools, tool)
				}
			}
			members, err := s.Holders(ctx, tx, request)
			if err != nil {
				return err
			}
			for _, m := range members {
				if m.ID != a.Member {
					out.Members = append(out.Members, m)
				}
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot,revision,enabled FROM ai_control_policies
 WHERE space_id=? AND (? OR (member_id=? AND enabled=1)) ORDER BY tool,target,option,member_id`, a.Space, manager, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanControlPolicy(rows)
			if err != nil {
				return err
			}
			p := c.Policy
			if !validPolicy(p) || !s.canReadControl(ctx, tx, a, p.Target) {
				continue
			}
			g := api.ControlGrant{Policy: p, Impact: c.Impact}
			if p.Enabled {
				fresh, err := s.bindPolicy(ctx, tx, c.Manager, p)
				g.Active = err == nil && fresh == c
			}
			if p.MemberID == a.Member {
				if !owner || !g.Active || !separate(a, c.Manager) || p.MemberRevision != a.MemberRevision {
					continue
				}
				if _, err = s.controlStamp(ctx, tx, a, p.Target, request); err != nil {
					continue
				}
			} else if !manager {
				continue
			}
			out.Grants = append(out.Grants, g)
		}
		return rows.Err()
	})
	if err != nil {
		return api.AssistantControls{}, err
	}
	return out, nil
}

type controlEvidence struct {
	Owner, Manager, Reviewer access.Subject
	Policy                   api.ControlPolicy
	Impact                   api.ControlImpact
	Basis, Session, Approval string
	CreatedAt                int64
}

type controlRecord struct {
	api.ControlRecord
	evidence controlEvidence
}

func readControl(ctx context.Context, tx *sql.Tx, space, id string) (controlRecord, error) {
	var r controlRecord
	if !nonce.MatchString(id) {
		return r, access.ErrInvalid
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT id,revision,state,expires_at,updated_at,snapshot,run_id,result
 FROM ai_controls WHERE space_id=? AND id=?`, space, id).Scan(&r.ID, &r.Revision, &r.State, &r.ExpiresAt, &r.UpdatedAt, &raw, &r.RunID, &r.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return r, access.ErrDenied
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(raw, &r.evidence); err != nil {
		return r, err
	}
	e := r.evidence
	if e.Owner.Space != space || e.Owner.Member != e.Policy.MemberID || !validPolicy(e.Policy) {
		return r, access.ErrDenied
	}
	r.Policy, r.CreatedAt, r.Impact, r.Reviewer = e.Policy, e.CreatedAt, e.Impact, e.Reviewer.Member
	return r, nil
}

func (s *Service) visibleControl(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (controlRecord, error) {
	r, err := readControl(ctx, tx, a.Space, id)
	if err != nil {
		return controlRecord{}, err
	}
	e := r.evidence
	r.Own = a == e.Owner && s.Authority.Check(ctx, tx, request) == nil
	reviewer := s.Authority.Check(ctx, tx, review) == nil && separate(a, e.Owner) && separate(a, e.Manager)
	if (!r.Own && !reviewer) || !s.canReadControl(ctx, tx, a, r.Policy.Target) {
		return controlRecord{}, access.ErrDenied
	}
	if (r.State == "pending" || r.State == "approved") && r.ExpiresAt <= s.Bus.Now().UnixMilli() {
		r.State = "expired"
	}
	r.CanReview = reviewer && r.State == "pending"
	return r, nil
}

// Paginate before running object checks, bounding the cost of a single
// history read even for a reviewer with access to a small part of a space.
func (s *Service) ControlHistory(ctx context.Context, in api.ControlQuery) (api.ControlHistory, error) {
	out := api.ControlHistory{Items: []api.ControlRecord{}}
	err := s.LocalRead(ctx, "ai.control.history", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		canReview := s.Authority.Check(ctx, tx, review) == nil
		if !canReview && s.Authority.Check(ctx, tx, request) != nil {
			return access.ErrDenied
		}
		if in.Before < 0 || in.ID != "" && in.Before != 0 {
			return access.ErrInvalid
		}
		if in.ID != "" {
			r, err := s.visibleControl(ctx, tx, a, in.ID)
			if err != nil {
				return err
			}
			s.controlActions(ctx, tx, a, &r)
			out.Items = append(out.Items, r.ControlRecord)
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT seq,id FROM ai_controls WHERE space_id=? AND (? OR member_id=?) AND (?=0 OR seq<?) ORDER BY seq DESC LIMIT 51`, a.Space, canReview, a.Member, in.Before, in.Before)
		if err != nil {
			return err
		}
		defer rows.Close()
		var seq int64
		var n int
		for rows.Next() {
			if n == 50 {
				out.Next = seq
				break
			}
			var id string
			if err = rows.Scan(&seq, &id); err != nil {
				return err
			}
			n++
			r, err := s.visibleControl(ctx, tx, a, id)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			s.controlActions(ctx, tx, a, &r)
			out.Items = append(out.Items, r.ControlRecord)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ControlHistory{}, err
	}
	return out, nil
}
