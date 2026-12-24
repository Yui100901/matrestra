package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

type release struct {
	api.ProductionRelease
	Requester, Reviewer       access.Subject
	RequestGrant, ReviewGrant string
	Steps                     []deployment
}

func readRelease(ctx context.Context, tx *sql.Tx, space, id string) (release, error) {
	var r release
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_releases WHERE space_id=? AND id=?", space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, access.ErrConflict
	}
	if err != nil {
		return r, err
	}
	if json.Unmarshal(raw, &r) != nil || r.Requester.Space != space || r.ID != id || len(r.Steps) == 0 {
		return release{}, access.ErrConflict
	}
	return r, nil
}

func validExplanation(v string) bool {
	return strings.TrimSpace(v) != "" && utf8.ValidString(v) && utf8.RuneCountInString(v) <= 500 && sanitize.Redact(v) == v
}
func distinct(a, b access.Subject) bool {
	return a.Space == b.Space && a.Person != "" && b.Person != "" && a.Person != b.Person && a.Principal != b.Principal && a.Member != b.Member
}

func (s *Service) releaseGrant(ctx context.Context, tx *sql.Tx, a access.Subject, r release, review bool) (string, error) {
	if a.Person == "" || r.Requester.Space != a.Space {
		return "", access.ErrDenied
	}
	points := []string{"projects.read", "delivery.read", "delivery.artifacts"}
	var checks []access.ObjectCheck
	if review {
		if !distinct(a, r.Requester) {
			return "", access.ErrDenied
		}
		points = append(points, "delivery.approve")
	} else {
		if a != r.Requester {
			return "", access.ErrDenied
		}
		points = append(points, "delivery.request", "delivery.execute")
		if r.RestoreID != "" {
			points = append(points, "delivery.rollback")
		}
		checks = append(checks, access.ObjectCheck{Point: "vault.use"})
		for _, d := range r.Steps {
			// Freeze has already verified the node kind and identity with SSH.
			node := nodes.Scope(api.Node{Kind: "server", ID: d.Machine.Binding.NodeID})
			for _, point := range []string{"nodes.read", "ssh.read", "ssh.use"} {
				checks = append(checks, access.ObjectCheck{Point: point, Target: node})
			}
			m := d.Target.Machine
			checks = append(checks, access.ObjectCheck{Point: "projects.automate", Target: projects.Reference(m.ProjectID, m.Environment, m.Target, m.Reference)})
		}
	}
	for _, point := range points {
		checks = append(checks, access.ObjectCheck{Point: point, Target: projects.Scope(r.ProjectID)})
	}
	return s.GrantStamp(ctx, tx, a, checks...)
}
func (s *Service) people(ctx context.Context, tx *sql.Tx, r release, decision bool) error {
	if s.Bus.Now().UnixMilli() >= r.ExpiresAt {
		return access.ErrConflict
	}
	stamp, err := s.releaseGrant(ctx, tx, r.Requester, r, false)
	if err != nil {
		return err
	}
	if stamp != r.RequestGrant {
		return access.ErrDenied
	}
	if decision {
		if r.Decision != "approve" || r.Reviewer.Member != r.Approver {
			return access.ErrDenied
		}
		stamp, err = s.releaseGrant(ctx, tx, r.Reviewer, r, true)
		if err != nil {
			return err
		}
		if stamp != r.ReviewGrant {
			return access.ErrDenied
		}
	}
	return nil
}

// A known historical payload may only return through an explicit rollback.
// Exact prior successful original, project and physical service must agree.
func historical(ctx context.Context, tx *sql.Tx, r release, d deployment) error {
	var found bool
	if r.RestoreID == "" {
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_verified WHERE physical=? AND digest=?)", domain.Physical(d.Target), d.Artifact.Digest).Scan(&found)
		if err != nil {
			return err
		}
		if found {
			return access.ErrConflict
		}
		return nil
	}
	if d.Before.Slot == "" || d.Before.Digest == d.Artifact.Digest {
		return access.ErrConflict
	}
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_verified
 WHERE physical=? AND space_id=? AND project_id=? AND release_id=? AND artifact_id=? AND digest=?)`, domain.Physical(d.Target), r.Requester.Space, r.ProjectID, r.RestoreID, d.Artifact.ID, d.Artifact.Digest).Scan(&found)
	if err != nil {
		return err
	}
	if !found {
		return access.ErrConflict
	}
	return nil
}
func (s *Service) checkRelease(ctx context.Context, tx *sql.Tx, r release, approved bool) error {
	if err := s.people(ctx, tx, r, approved); err != nil {
		return err
	}
	for _, d := range r.Steps {
		if d.Permission != "delivery.request" || d.Target.Stage != "production" || d.ReleaseID != r.ID || d.Actor != r.Requester || d.Artifact.ID != r.ArtifactID {
			return access.ErrDenied
		}
		if _, err := s.validatePlan(ctx, tx, d); err != nil {
			return err
		}
		if err := baseline(ctx, tx, d); err != nil {
			return err
		}
		if err := free(ctx, tx, d); err != nil {
			return err
		}
		if err := historical(ctx, tx, r, d); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) PreviewRelease(ctx context.Context, in api.ReleaseInput) (api.ReleaseDetail, error) {
	var r release
	err := s.Run(ctx, "delivery.release_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !validExplanation(in.Reason) || !validExplanation(in.Risk) || len(in.Targets) == 0 || len(in.Targets) > 10 {
			return access.ErrInvalid
		}
		now := s.Bus.Now()
		r.Requester = a
		r.ProductionRelease = api.ProductionRelease{ReleaseRef: api.ReleaseRef{ID: rand.Text(), Revision: 1, ProjectID: in.ProjectID}, ArtifactID: in.ArtifactID, Applicant: a.Member, State: "preview", Reason: in.Reason, Risk: in.Risk, RestoreID: in.RestoreID, DataChange: in.DataChange, CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(30 * time.Minute).UnixMilli()}
		seen := map[string]bool{}
		for _, target := range in.Targets {
			d, _, err := s.resolvePlan(ctx, tx, a, api.DeployInput{ProjectID: in.ProjectID, ArtifactID: in.ArtifactID, TargetID: target.ID, Revision: target.Revision}, "delivery.request")
			if err != nil {
				return err
			}
			k := domain.Physical(d.Target)
			if seen[k] {
				return access.ErrConflict
			}
			seen[k] = true
			d.ReleaseID = r.ID
			r.Steps = append(r.Steps, d)
		}
		var err error
		r.RequestGrant, err = s.releaseGrant(ctx, tx, a, r, false)
		return err
	})
	if err != nil {
		return api.ReleaseDetail{}, err
	}
	for i := range r.Steps {
		if err := s.observeBaseline(ctx, &r.Steps[i], nil); err != nil {
			return api.ReleaseDetail{}, err
		}
		r.Steps[i].ExpiresAt = r.ExpiresAt
		r.Steps[i].Phase = "planned"
		r.Steps[i].Status = "pending"
	}
	err = s.Run(ctx, "delivery.release_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if r.Requester != a {
			return access.ErrDenied
		}
		if err := s.checkRelease(ctx, tx, r, false); err != nil {
			return err
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM delivery_releases WHERE state='preview' AND expires_at<=?", s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_releases(space_id,project_id,id,revision,state,created_at,expires_at,applicant,artifact_id,snapshot) VALUES(?,?,?,?,?,?,?,?,?,?)", a.Space, r.ProjectID, r.ID, r.Revision, r.State, r.CreatedAt, r.ExpiresAt, r.Applicant, r.ArtifactID, raw); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.release_preview", r.ID)
	})
	if err != nil {
		return api.ReleaseDetail{}, err
	}
	return s.ReleaseDetail(ctx, r.ReleaseRef)
}
