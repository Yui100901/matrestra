package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type migrationUpdate struct {
	Actor           access.Subject
	ProjectRevision int64
	Change          api.MigrationChange
	Next            api.JobMigration
	Gates           []handoverGate
	Clears          *api.JobComparison
	Witness         *api.MigrationWitness
}

func (s *Service) inspectMigration(ctx context.Context, tx *sql.Tx, a access.Subject, c api.MigrationChange) (migrationUpdate, error) {
	var u migrationUpdate
	point := "delivery.migrate"
	if c.Action != "save" && c.Action != "compare" {
		point = "delivery.handover"
	}
	p, err := s.authorize(ctx, tx, a, c.ProjectID, point)
	if err != nil {
		return u, err
	}
	if _, err = s.authorize(ctx, tx, a, c.ProjectID, "delivery.artifacts"); err != nil {
		return u, err
	}
	u = migrationUpdate{Actor: a, Change: c, ProjectRevision: p.Revision}
	j := api.JobMigration{MigrationRef: c.MigrationRef}
	if c.ID != "" {
		j, err = loadMigration(ctx, tx, a.Space, api.MigrationRef{ProjectID: c.ProjectID, ID: c.ID})
		if err != nil {
			return u, err
		}
		if j.Revision != c.Revision {
			return u, access.ErrConflict
		}
	} else if c.Action != "save" || c.Revision != 0 {
		return u, access.ErrInvalid
	}
	editable := j.State == "" || j.State == "inventory" || j.State == "blocked" || j.State == "ready"
	switch c.Action {
	case "save":
		if !editable {
			return u, access.ErrConflict
		}
		if c.Inventory == nil || c.Comparison != nil || c.Check != nil || !domain.ValidInventory(*c.Inventory) {
			return u, access.ErrInvalid
		}
		var duplicate bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_migrations m WHERE space_id=? AND project_id=? AND name=? AND id<>?
 AND revision=(SELECT MAX(revision) FROM delivery_migrations WHERE space_id=m.space_id AND id=m.id))`, a.Space, c.ProjectID, c.Inventory.Name, c.ID).Scan(&duplicate)
		if err != nil {
			return u, err
		}
		if duplicate {
			return u, access.ErrConflict
		}
		j.Inventory = *c.Inventory
		j.Inventory.Estimate = domain.StoredEstimate(c.Inventory.Estimate)
		if j.Inventory.Parameters == nil {
			j.Inventory.Parameters = []api.JobParameter{}
		}
		j.Capacity = domain.InventoryCapacity(j.Inventory)
		j.State = "inventory"
		j.Blockers = append(domain.InventoryBlockers(j.Inventory), "comparison")
		u.Clears, u.Witness = j.Comparison, j.Witness
		j.Comparison, j.Witness = nil, nil
	case "compare":
		if !editable {
			return u, access.ErrConflict
		}
		if c.Comparison == nil || c.Inventory != nil || c.Check != nil {
			return u, access.ErrInvalid
		}
		w, issues, err := s.compareJob(ctx, tx, a, j, *c.Comparison)
		if err != nil {
			return u, err
		}
		// Refresh an old threshold-based report when recording new evidence.
		j.Capacity = domain.InventoryCapacity(j.Inventory)
		j.Comparison, j.Witness = c.Comparison, &w
		if j.Comparison.Parameters == nil {
			j.Comparison.Parameters = []api.GraphValue{}
		}
		j.State = "ready"
		j.Blockers = issues
		if len(issues) > 0 {
			j.State = "blocked"
		}
	default:
		if c.Inventory != nil || c.Comparison != nil {
			return u, access.ErrInvalid
		}
		state := domain.NextHandover(j.State, c.Action)
		if state == "" {
			return u, access.ErrConflict
		}
		u.Gates, err = s.rehearsalGates(ctx, tx, a, j, c)
		if err != nil {
			return u, err
		}
		j.State = state
	}
	u.Next = j
	return u, nil
}

func (s *Service) ReviewMigration(ctx context.Context, in api.MigrationReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.migration", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectMigration(ctx, tx, a, in.Change)
	})
}

func (s *Service) ApplyMigration(ctx context.Context, in api.MigrationApply) (api.JobMigration, error) {
	var out api.JobMigration
	err := s.Run(ctx, "delivery.migration", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		u, err := s.inspectMigration(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		j := u.Next
		if in.RequestID != "" && (j.ID != "" || in.Token != "") {
			return access.ErrInvalid
		}
		// A fresh inventory or a comparison records evidence only. Replacing
		// the inventory after comparison invalidates that handover evidence.
		direct := u.Change.Action == "compare" || u.Change.Action == "save" && u.Clears == nil && u.Witness == nil
		if !direct || in.Token != "" {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.migration", u); err != nil {
				return err
			}
		}
		if j.ID == "" {
			j.ID, err = access.CreationID(a, "delivery.migration", in.RequestID)
			if err != nil {
				return err
			}
		}
		j.Revision++
		id := j.ID + "." + strconv.FormatInt(j.Revision, 10)
		if err = changeGates(ctx, tx, a.Space, j, u.Gates); err != nil {
			return err
		}
		e := api.MigrationEvent{Revision: j.Revision, Actor: a.Member, At: s.Bus.Now().UnixMilli(), Action: in.Change.Action, State: j.State}
		if j.Capacity != nil && (e.Action == "save" || e.Action == "compare") {
			j.Capacity.SampledAt = e.At
		}
		if c := in.Change.Comparison; c != nil {
			e.Version, e.Evidence = c.Commit, c.Report
			if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_holds(space_id,artifact_id,consumer) VALUES(?,?,?)", a.Space, c.ArtifactID, "migration."+id); err != nil {
				return err
			}
		}
		if c := in.Change.Check; c != nil {
			e.Version, e.Evidence = c.Version, c.Evidence
		}
		j.History = []api.MigrationEvent{e}
		raw, err := json.Marshal(j)
		if err != nil {
			return err
		}
		if err = insertedRevision(tx.ExecContext(ctx, "INSERT INTO delivery_migrations(space_id,project_id,id,revision,name,updated_at,snapshot) VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id,id,revision) DO NOTHING", a.Space, j.ProjectID, j.ID, j.Revision, j.Inventory.Name, e.At, raw)); err != nil {
			return err
		}
		out = j
		return s.Audit(ctx, tx, a, "delivery.migration_"+e.Action, id)
	})
	if err != nil {
		return api.JobMigration{}, err
	}
	return out, nil
}
