package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) Get(ctx context.Context, in api.BatchRef) (api.Batch, error) {
	var out api.Batch
	err := s.Run(ctx, "batches.get", "batches.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := s.load(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if err = s.canRead(ctx, tx, &r); err != nil {
			return err
		}
		// A read may settle a timeout but cannot authorize another wave.
		if err = s.progress(ctx, tx, &r, false); err != nil {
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

// A finding may arrive after the worker has stopped following the run.
// Overlay it only after the reader has access to every frozen target.
func (s *Service) readFindings(ctx context.Context, tx *sql.Tx, h *header) error {
	if h.Summary.Counts.Unknown == 0 {
		return nil
	}
	n, err := s.Actions.Reconciled(ctx, tx, h.Actor.Space, h.origin())
	if err != nil {
		return err
	}
	h.Summary.Reconciled = min(n, h.Summary.Counts.Unknown)
	return nil
}

func (s *Service) List(ctx context.Context, in api.BatchQuery) (api.BatchPage, error) {
	out := api.BatchPage{Items: []api.BatchSummary{}}
	err := s.Run(ctx, "batches.list", "batches.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Before < 0 {
			return access.ErrInvalid
		}
		allow, err := s.reader(ctx, tx)
		if errors.Is(err, access.ErrDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,seq FROM batch_runs WHERE space_id=? AND (?='' OR group_id=?) AND (?=0 OR seq<?) ORDER BY seq DESC LIMIT 21`, a.Space, in.GroupID, in.GroupID, in.Before, in.Before)
		if err != nil {
			return err
		}
		var ids []string
		var last int64
		for rows.Next() {
			var id string
			var seq int64
			if err = rows.Scan(&id, &seq); err != nil {
				rows.Close()
				return err
			}
			if len(ids) == 20 {
				out.Next = last
				break
			}
			ids = append(ids, id)
			last = seq
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			h, err := loadHeader(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			ok, err := visible(ctx, tx, h.Summary, allow)
			if err != nil {
				return err
			}
			if ok {
				if err := s.readFindings(ctx, tx, &h); err != nil {
					return err
				}
				if err := h.readParameters(ctx, tx); err != nil {
					return err
				}
				out.Items = append(out.Items, h.Summary)
			}
		}
		return nil
	})
	if err != nil {
		return api.BatchPage{}, err
	}
	return out, nil
}

func (s *Service) Control(ctx context.Context, in api.BatchControl) (api.Batch, error) {
	var out api.Batch
	err := s.Run(ctx, "batches.control", "batches.run", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := s.load(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		h := &r.Header
		if h.Actor != a {
			return access.ErrDenied
		}
		if err = s.canRead(ctx, tx, &r); err != nil {
			return err
		}
		v := &h.Summary
		if v.Revision != in.Revision || v.State == "finished" || v.State == "stopping" {
			return access.ErrConflict
		}
		switch in.Action {
		case "pause":
			if v.State != "running" {
				return access.ErrConflict
			}
			v.State, v.Reason = "draining", "manual"
		case "continue":
			if v.State != "paused" {
				return access.ErrConflict
			}
			if err = s.authorized(ctx, tx, h); err != nil {
				return err
			}
			v.State, v.Reason = "running", "continue"
			h.Acknowledged = failures(&r)
		case "stop":
			v.State, v.Reason = "stopping", "stopped"
		default:
			return access.ErrInvalid
		}
		v.Revision++
		if err = s.Bus.Audit(ctx, tx, h.trace(v.GroupID), "batches."+in.Action, "ok"); err != nil {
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

// A full page may cover ten thousand members. Only read the fixed scope
// columns here. The detail endpoint independently checks the actual plans.
func visible(ctx context.Context, tx *sql.Tx, h api.BatchSummary, allow func(string, string, bool) bool) (bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT node_id,kind,planned FROM batch_targets WHERE run_id=?", h.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var count int64
	for rows.Next() {
		var id, kind string
		var planned bool
		if err = rows.Scan(&id, &kind, &planned); err != nil {
			return false, err
		}
		if !allow(id, kind, planned) {
			return false, nil
		}
		count++
	}
	return count > 0 && count == h.Counts.Total, rows.Err()
}
