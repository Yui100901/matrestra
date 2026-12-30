package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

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
		out, err = s.readProgress(ctx, tx, &r)
		return err
	})
	if err != nil {
		return api.Batch{}, err
	}
	return out, nil
}

// A repeated apply recovers the same live evidence as Get. Either may
// settle a timeout, but neither can release more devices or another wave.
func (s *Service) readProgress(ctx context.Context, tx *sql.Tx, r *run) (api.Batch, error) {
	if err := s.canRead(ctx, tx, r); err != nil {
		return api.Batch{}, err
	}
	if err := s.progress(ctx, tx, r, false); err != nil {
		return api.Batch{}, err
	}
	return r.view(), nil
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
	err := s.LocalRead(ctx, "batches.list", "batches.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		switch in.State {
		case "", "running", "paused", "draining", "stopping", "finished":
		default:
			return access.ErrInvalid
		}
		if in.Before < 0 || utf8.RuneCountInString(in.Keyword) > 128 || len(in.GroupID) > 128 {
			return access.ErrInvalid
		}
		allow, err := s.reader(ctx, tx)
		if errors.Is(err, access.ErrDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		// A page boundary is a visible batch, never a row limit on the
		// installation's history. Carry a single header per run, and only
		// decode it after authorizing the full set of frozen targets.
		rows, err := tx.QueryContext(ctx, `SELECT b.id,t.node_id,t.kind,t.planned,
 b.seq,b.state,CASE WHEN t.position=0 THEN b.header END
 FROM batch_runs b JOIN batch_targets t ON t.run_id=b.id
 WHERE b.space_id=?1 AND (?2='' OR b.group_id=?2) AND (?3=0 OR b.seq<?3) AND (?4='' OR b.state=?4)
 ORDER BY b.seq DESC,t.position`, a.Space, in.GroupID, in.Before, in.State)
		if err != nil {
			return err
		}
		defer rows.Close()
		keyword := strings.ToLower(strings.TrimSpace(in.Keyword))
		var id, state string
		var seq, targets int64
		var raw []byte
		readable := true
		appendRun := func() error {
			if !readable || targets == 0 {
				return nil
			}
			h, err := decodeHeader(a.Space, id, seq, state, raw)
			if err != nil {
				return err
			}
			v := h.Summary
			if v.Counts.Total != targets || keyword != "" && !strings.Contains(strings.ToLower(v.GroupName+" "+v.Action+" "+v.ID), keyword) {
				return nil
			}
			if len(out.Items) == 20 {
				out.Next = out.Items[19].Cursor
				return nil
			}
			if err := s.readFindings(ctx, tx, &h); err != nil {
				return err
			}
			if err := h.readParameters(ctx, tx); err != nil {
				return err
			}
			out.Items = append(out.Items, h.Summary)
			return nil
		}
		for rows.Next() {
			var run, node, kind, status string
			var cursor int64
			var data []byte
			var planned bool
			if err := rows.Scan(&run, &node, &kind, &planned, &cursor, &status, &data); err != nil {
				return err
			}
			if run != id {
				if err := appendRun(); err != nil {
					return err
				}
				if out.Next != 0 {
					return nil
				}
				id, targets, readable = run, 0, true
				seq, state, raw = cursor, status, data
			}
			targets++
			readable = readable && allow(node, kind, planned)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return appendRun()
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
