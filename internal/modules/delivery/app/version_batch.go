package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type versionRead struct {
	ref      api.ServiceVersionTarget
	scope    versionScope
	deploy   deployment
	observed *api.DeployBaseline
	images   imagePlan
	row      versionEvidence
}

type checkKey struct {
	owner *Service
	space string
	api.VersionScope
}

// A check does not reserve a deployment. It discards observations if the
// target, SSH binding, actor or activated slot changes across the remote read.
var activeChecks sync.Map
var versionSlots = make(chan struct{}, 6)

func (s *Service) versionAccess(ctx context.Context, tx *sql.Tx, a access.Subject, key api.VersionScope) error {
	if key.ProjectID == "" || !domain.Alias(key.Service) || key.Environment == "" || len(key.Environment) > 128 {
		return access.ErrInvalid
	}
	if _, err := s.authorize(ctx, tx, a, key.ProjectID, "delivery.artifacts"); err != nil {
		return err
	}
	if s.CheckEnvironment != nil {
		if err := s.CheckEnvironment(ctx, tx, a.Space, key.ProjectID, key.Environment); err != nil {
			return err
		}
	}
	// A bound deployment can predate explicit service registration.
	var removed bool
	err := tx.QueryRowContext(ctx, "SELECT removed FROM delivery_services WHERE space_id=? AND project_id=? AND service=?", a.Space, key.ProjectID, key.Service).Scan(&removed)
	if removed {
		return access.ErrDenied
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (s *Service) prepareVersions(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ServiceVersionBatch) ([]versionRead, int, error) {
	if len(in.Targets) == 0 || len(in.Targets) > 100 {
		return nil, 0, access.ErrInvalid
	}
	settings, err := runtimeSettings(ctx, tx, a.Space, in.ProjectID)
	if err != nil {
		return nil, 0, err
	}
	seen := map[string]bool{}
	reads := make([]versionRead, len(in.Targets))
	for i, pin := range in.Targets {
		if pin.ServerID == "" || seen[pin.ServerID] {
			return nil, 0, access.ErrInvalid
		}
		seen[pin.ServerID] = true
		r := &reads[i]
		r.ref = api.ServiceVersionTarget{ProjectID: in.ProjectID, TargetID: pin.TargetID, Revision: pin.Revision}
		r.scope, r.deploy, err = s.versionScope(ctx, tx, a, r.ref)
		if err != nil {
			return nil, 0, err
		}
		t := r.deploy.Target
		if t.Service != in.Service || t.Machine.Environment != in.Environment || t.Machine.Target != pin.ServerID {
			return nil, 0, access.ErrConflict
		}
		r.deploy.ID = rand.Text()
		r.row.VersionSelection = pin
		r.images = s.versionPlan(ctx, tx, a, t)
	}
	return reads, min(len(reads), cap(versionSlots), max(1, settings.Effective.Parallel)), nil
}

func (s *Service) inspectVersion(ctx context.Context, r *versionRead) {
	select {
	case versionSlots <- struct{}{}:
		defer func() { <-versionSlots }()
	case <-ctx.Done():
		return
	}
	if len(r.images.expected) > 0 && r.scope.expected.Slot == "" {
		r.row.File.State = "not_checked"
		r.row.File.CheckedAt = s.Bus.Now().UnixMilli()
	} else {
		s.inspectFile(ctx, r)
	}
	if len(r.images.expected) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		s.inspectImages(ctx, r)
	}
}

func (s *Service) inspectFile(ctx context.Context, r *versionRead) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	defer func() { r.row.File.CheckedAt = s.Bus.Now().UnixMilli() }()
	guard := func(ctx context.Context, tx *sql.Tx) error {
		fresh, current, err := s.versionScope(ctx, tx, r.deploy.Actor, r.ref)
		if err != nil {
			return err
		}
		if fresh != r.scope || current.Machine != r.deploy.Machine {
			return access.ErrConflict
		}
		return nil
	}
	reply, err := s.exchange(ctx, r.deploy, "inspect", original{}, guard)
	switch {
	case errors.Is(err, access.ErrDenied), errors.Is(err, access.ErrConflict):
		r.row.File.State = "unknown"
	case err != nil:
		r.row.File.State = "unreachable"
	case reply.State != "observed" || !domain.Platform(reply.Actual.Platform):
		r.row.File.State = "unknown"
	default:
		r.observed = &reply.Actual
	}
}

func (s *Service) collectVersions(ctx context.Context, reads []versionRead, parallel int) error {
	queue := make(chan *versionRead, len(reads))
	for i := range reads {
		queue <- &reads[i]
	}
	close(queue)
	var wg sync.WaitGroup
	for range parallel {
		wg.Go(func() {
			for r := range queue {
				if ctx.Err() != nil {
					return
				}
				s.inspectVersion(ctx, r)
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}

func (s *Service) persistVersions(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.VersionReportRef, started int64, reads []versionRead) error {
	if err := s.versionAccess(ctx, tx, a, ref.VersionScope); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO delivery_version_reports(space_id,id,project_id,service,environment,started_at,finished_at) VALUES(?,?,?,?,?,?,?)`, a.Space, ref.ID, ref.ProjectID, ref.Service, ref.Environment, started, s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	for i := range reads {
		r := &reads[i]
		if r.deploy.Actor != a {
			return access.ErrDenied
		}
		fresh, d, err := s.versionScope(ctx, tx, a, r.ref)
		if err != nil {
			return err
		}
		if fresh.target != r.scope.target || d.Machine != r.deploy.Machine {
			return access.ErrConflict
		}
		if len(r.images.expected) > 0 {
			plan := s.versionPlan(ctx, tx, a, d.Target)
			if plan.host != r.images.host || !slices.Equal(plan.expected, r.images.expected) {
				return access.ErrConflict
			}
		}
		if fresh.expected != r.scope.expected {
			r.observed = nil
			r.row.File.State = "stale"
		}
		if err := s.compareVersion(ctx, tx, d, r.scope.expected, r.observed, &r.row.File); err != nil {
			return err
		}
		raw, err := json.Marshal(r.row)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_version_evidence(space_id,report_id,target_id,revision,checked_at,observed,snapshot)
   VALUES(?,?,?,?,?,?,?)`, a.Space, ref.ID, r.ref.TargetID, r.ref.Revision, r.row.File.CheckedAt, r.row.observed(), raw)
		if err != nil {
			return err
		}
	}
	return s.Audit(ctx, tx, a, "delivery.version_check", ref.ID)
}

func (s *Service) ServiceVersionCheckBatch(ctx context.Context, in api.ServiceVersionBatch) (api.ServiceVersionReport, error) {
	var reads []versionRead
	var parallel int
	var key checkKey
	var locked bool
	started := s.Bus.Now().UnixMilli()
	err := s.Run(ctx, "delivery.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.versionAccess(ctx, tx, a, in.VersionScope); err != nil {
			return err
		}
		key = checkKey{owner: s, space: a.Space, VersionScope: in.VersionScope}
		if _, exists := activeChecks.LoadOrStore(key, true); exists {
			return access.ErrConflict
		}
		locked = true
		var err error
		reads, parallel, err = s.prepareVersions(ctx, tx, a, in)
		return err
	})
	if locked {
		defer activeChecks.Delete(key)
	}
	if err != nil {
		return api.ServiceVersionReport{}, err
	}
	if err = s.collectVersions(ctx, reads, parallel); err != nil {
		return api.ServiceVersionReport{}, err
	}
	ref := api.VersionReportRef{ID: rand.Text(), VersionScope: in.VersionScope}
	var out api.ServiceVersionReport
	err = s.Run(ctx, "delivery.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.persistVersions(ctx, tx, a, ref, started, reads); err != nil {
			return err
		}
		var err error
		out, err = s.versionReport(ctx, tx, a, ref)
		if err == nil && len(out.Rows) != len(reads) {
			return access.ErrDenied
		}
		return err
	})
	if err != nil {
		return api.ServiceVersionReport{}, err
	}
	return out, nil
}
