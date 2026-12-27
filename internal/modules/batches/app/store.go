package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func loadHeader(ctx context.Context, tx *sql.Tx, space, id string) (header, error) {
	var h header
	var raw []byte
	var state string
	var seq int64
	err := store.Repeated(tx).QueryRowContext(ctx, "SELECT seq,state,header FROM batch_runs WHERE space_id=? AND id=?", space, id).Scan(&seq, &state, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return h, access.ErrDenied
	}
	if err != nil {
		return h, err
	}
	return decodeHeader(space, id, seq, state, raw)
}

func decodeHeader(space, id string, seq int64, state string, raw []byte) (header, error) {
	var h header
	if err := json.Unmarshal(raw, &h); err != nil {
		return h, err
	}
	if h.Summary.ID != id || h.Actor.Space != space {
		return h, access.ErrDenied
	}
	h.Summary.Cursor = seq
	if state != h.Summary.State {
		if state != "stopping" {
			return h, access.ErrConflict
		}
		h.Summary.State, h.Summary.Reason = "stopping", "disabled"
	}
	return h, nil
}

func target(ctx context.Context, tx *sql.Tx, batch, id string) (entry, error) {
	var e entry
	var raw []byte
	err := store.Repeated(tx).QueryRowContext(ctx, "SELECT detail FROM batch_targets WHERE run_id=? AND operation_id=?", batch, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return e, access.ErrDenied
	}
	if err != nil {
		return e, err
	}
	err = json.Unmarshal(raw, &e)
	if err == nil && e.Item.OperationID != id {
		return e, access.ErrConflict
	}
	return e, err
}
func (s *Service) load(ctx context.Context, tx *sql.Tx, space, id string) (run, error) {
	h, err := loadHeader(ctx, tx, space, id)
	if err != nil {
		return run{}, err
	}
	r := run{Header: h}
	rows, err := tx.QueryContext(ctx, `SELECT operation_id,detail FROM batch_targets WHERE run_id=? ORDER BY position`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var e entry
		var op string
		var raw []byte
		if err = rows.Scan(&op, &raw); err != nil {
			return r, err
		}
		if err = json.Unmarshal(raw, &e); err != nil {
			return r, err
		}
		if e.Item.OperationID != op {
			return r, access.ErrConflict
		}
		r.Entries = append(r.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	if len(r.Entries) == 0 || int64(len(r.Entries)) != h.Summary.Counts.Total {
		return r, access.ErrConflict
	}
	return r, nil
}

func saveHeader(ctx context.Context, tx *sql.Tx, r *run, due, now int64) error {
	h := &r.Header
	h.Summary.Counts = r.view().Summary.Counts
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE batch_runs SET updated_at=CASE WHEN header<>? THEN ? ELSE updated_at END,state=?,due_at=?,header=? WHERE space_id=? AND id=?`, raw, now, h.Summary.State, due, raw, h.Actor.Space, h.Summary.ID)
	return err
}

func saveItem(ctx context.Context, tx *sql.Tx, e entry) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = store.Repeated(tx).ExecContext(ctx, "UPDATE batch_targets SET detail=? WHERE operation_id=?", raw, e.Item.OperationID)
	return err
}

func (s *Service) insert(ctx context.Context, tx *sql.Tx, id string, r *run) error {
	h := &r.Header
	now := s.Bus.Now().UnixMilli()
	h.Summary.ID, h.Summary.State, h.Summary.AcceptedAt, h.Summary.Revision = id, "running", now, 1
	h.Summary = r.view().Summary
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO batch_runs(id,space_id,group_id,state,due_at,header,updated_at) VALUES(?,?,?,'running',?,?,?) RETURNING seq`, id, h.Actor.Space, h.Summary.GroupID, now, raw, now).Scan(&h.Summary.Cursor); err != nil {
		return err
	}
	if err := s.Bus.Audit(ctx, tx, h.trace(h.Summary.GroupID), "batches.accept", "ok"); err != nil {
		return err
	}
	for i := range r.Entries {
		e := &r.Entries[i]
		e.Item.OperationID = rand.Text()
		if e.Plan != nil {
			e.Plan.View.ID = e.Item.OperationID
		} else {
			e.Item.FinishedAt = now
		}
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err = store.Repeated(tx).ExecContext(ctx, `INSERT INTO batch_targets(operation_id,run_id,node_id,kind,planned,position,detail) VALUES(?,?,?,?,?,?,?)`, e.Item.OperationID, id, e.Item.NodeID, e.Item.Kind, e.Plan != nil, i, data); err != nil {
			return err
		}
		if e.Item.RetryOf != "" && e.Plan != nil {
			if _, err = store.Repeated(tx).ExecContext(ctx, `INSERT INTO batch_retries(prior_id,next_id,run_id) VALUES(?,?,?)`, e.Item.RetryOf, e.Item.OperationID, id); err != nil {
				return err
			}
			if err := s.Bus.Audit(ctx, tx, h.trace(e.Item.RetryOf), "batches.retry", "ok"); err != nil {
				return err
			}
		}
		action, outcome := "batches.reserve", "ok"
		if e.Plan == nil {
			action, outcome = "batches.exclude."+e.Item.Reason, "denied"
		}
		if err = s.Bus.Audit(ctx, tx, h.trace(e.Item.NodeID), action, outcome); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Apply(ctx context.Context, in api.BatchApply) (api.Batch, error) {
	var out api.Batch
	err := s.Run(ctx, "batches.apply", "batches.run", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		id := in.Choice.PreviewID
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM batch_runs WHERE space_id=? AND id=?)", a.Space, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			prior, err := s.load(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			if prior.Header.Actor != a || !slices.Equal(exclusions(prior), in.Choice.Exclude) {
				return access.ErrDenied
			}
			if err := s.canRead(ctx, tx, &prior); err != nil {
				return err
			}
			out = prior.view()
			return nil
		}
		// Re-evaluate the saved preview in this writer. No grants, membership
		// or module state can change between this check and the first wave.
		// Admission still checks each live target and expiration separately.
		ctx = s.WithGrantReads(store.WithStatements(ctx, tx), tx)
		r, err := s.review(ctx, tx, a, in.Choice)
		if err != nil {
			return err
		}
		command := acceptance{in.Choice, r}
		if r.requiresProof() {
			err = s.Consume(ctx, tx, in.Token, "batches.apply", command)
		} else {
			err = s.ConsumeImpact(ctx, tx, in.Token, "batches.apply", command)
		}
		if err != nil {
			return err
		}
		if err = s.insert(ctx, tx, id, &r); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM batch_previews WHERE id=?", id); err != nil {
			return err
		}
		if err = s.progress(ctx, tx, &r, true); err != nil {
			return err
		}
		out = r.view()
		return nil
	})
	if err != nil {
		return api.Batch{}, err
	}
	return out, nil
}
