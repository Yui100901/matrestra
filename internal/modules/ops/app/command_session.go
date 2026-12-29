package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A session only groups independent reviewed commands. It is neither a
// login shell nor a permission token. The original inventory is checked
// even when the next command selects just one of its servers.
type terminalState struct {
	Stop    map[string]bool `json:",omitempty"`
	Echo    []api.OpsEcho   `json:",omitempty"`
	Bytes   int
	Limited bool
}

func (s *Service) sessionRoot(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (run, error) {
	if !constraints.ID.MatchString(id) {
		return run{}, access.ErrInvalid
	}
	root, err := load(ctx, tx, a.Space, id)
	if err != nil {
		return run{}, err
	}
	ch := root.Frozen.Change
	if root.Frozen.Actor != a || root.Summary.Member != a.Member || root.Summary.ID != id ||
		root.Terminal == nil || root.Summary.Session != id || ch.Session != "new" || ch.Definition.Kind != "command" {
		return run{}, access.ErrDenied
	}
	if err := s.validate(ctx, tx, root.Frozen); err != nil {
		return run{}, err
	}
	return root, nil
}

func (s *Service) sessionScope(ctx context.Context, tx *sql.Tx, a access.Subject, ch api.OpsChange) error {
	if ch.Session == "" {
		return nil
	}
	d := ch.Definition
	if ch.Action != "run" || d.Kind != "command" || d.ID != "" || d.Cron != "" || d.RestoreRun != "" {
		return access.ErrInvalid
	}
	if ch.Session == "new" {
		return nil
	}
	root, err := s.sessionRoot(ctx, tx, a, ch.Session)
	if err != nil {
		return err
	}
	original := root.Frozen.Change.Definition
	if len(d.Nodes) == 1 && slices.Contains(original.Nodes, d.Nodes[0]) && d.SnapshotID == "" && d.Segment == nil {
		return nil
	}
	if !slices.Equal(d.Nodes, original.Nodes) || d.SnapshotID != original.SnapshotID {
		return access.ErrDenied
	}
	return nil
}

func startSession(r *run) {
	id := r.Frozen.Change.Session
	if id == "" {
		return
	}
	if id == "new" {
		id = r.Summary.ID
	}
	r.Summary.Session = id
	r.Terminal = &terminalState{}
}

// A session can have several live rounds, but a receiver may only be
// reserved by one. Inspect all rounds, even ones outside the history window.
// An unknown receipt or a paused plan still requires an explicit decision.
func sessionReservations(ctx context.Context, tx *sql.Tx, actor access.Subject, session, skip string) ([]api.OpsSessionBusy, string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,status,json_extract(CAST(snapshot AS TEXT),'$.Results')
 FROM ops_runs
 WHERE space_id=? AND member=? AND id<>? AND status IN ('running','review','paused')
 AND json_extract(CAST(snapshot AS TEXT),'$.Summary.session')=?
 ORDER BY started_at,id`, actor.Space, actor.Member, skip, session)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var busy []api.OpsSessionBusy
	var hold string
	for rows.Next() {
		var id, status string
		var raw []byte
		if err := rows.Scan(&id, &status, &raw); err != nil {
			return nil, "", err
		}
		var results []struct{ Node, Status string }
		if err := json.Unmarshal(raw, &results); err != nil {
			return nil, "", err
		}
		for _, result := range results {
			if result.Node == "" || result.Status == "" {
				return nil, "", access.ErrConflict
			}
			if status != "running" || result.Status == "unknown" {
				hold = id
			}
			// A failed target might belong to a retry that has just been
			// enqueued. Only release a definitive success or a confirmed stop.
			if result.Status != "success" && result.Status != "stopped" {
				busy = append(busy, api.OpsSessionBusy{Node: result.Node, Run: id})
			}
		}
	}
	return busy, hold, rows.Err()
}

// Check inside the enqueue transaction, including explicit retries and
// resumes. Automatic continuation retains its original reservation.
func sessionAvailable(ctx context.Context, tx *sql.Tx, r *run) error {
	if r.Terminal == nil || r.Summary.Status == "running" {
		return nil
	}
	busy, hold, err := sessionReservations(ctx, tx, r.Frozen.Actor, r.Summary.Session, r.Summary.ID)
	if err != nil {
		return err
	}
	if hold != "" {
		return access.ErrConflict
	}
	for _, v := range r.Results {
		if domain.Eligible(v, r.Retry) && slices.ContainsFunc(busy, func(b api.OpsSessionBusy) bool { return b.Node == v.Node }) {
			return access.ErrConflict
		}
	}
	return nil
}

func (s *Service) sessionRun(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (run, api.OpsDefinition, error) {
	var d api.OpsDefinition
	if !constraints.ID.MatchString(id) {
		return run{}, d, access.ErrInvalid
	}
	r, err := load(ctx, tx, a.Space, id)
	if err != nil {
		return run{}, d, err
	}
	return s.sessionAccess(ctx, tx, a, id, r)
}

// Final output and attempt history use the same grant checks as the live
// stream, including every target in the original authorized broadcast.
func (s *Service) sessionAccess(ctx context.Context, tx *sql.Tx, a access.Subject, id string, r run) (run, api.OpsDefinition, error) {
	var d api.OpsDefinition
	if r.Summary.ID != id || r.Frozen.Actor != a || r.Summary.Member != a.Member || r.Terminal == nil || r.Summary.Session == "" {
		return run{}, d, access.ErrDenied
	}
	if err := s.validate(ctx, tx, r.Frozen); err != nil {
		return run{}, d, err
	}
	d = r.Frozen.Change.Definition
	if r.Summary.Session != id {
		root, err := load(ctx, tx, a.Space, r.Summary.Session)
		if err != nil || r.Frozen.Change.Session != root.Summary.ID || root.Frozen.Actor != a {
			return run{}, d, access.ErrDenied
		}
		d = root.Frozen.Change.Definition
	}
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil || !visible(allow, d) {
		return run{}, d, access.ErrDenied
	}
	return r, d, nil
}

func (s *Service) CommandSession(ctx context.Context, in api.OpsSessionQuery) (api.OpsCommandSession, error) {
	var out api.OpsCommandSession
	err := s.LocalRead(ctx, "ops.command_session", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, d, err := s.sessionRun(ctx, tx, a, in.Run)
		if err != nil {
			return err
		}
		v := r.Terminal
		if in.After < 0 || in.After > len(v.Echo) {
			return access.ErrInvalid
		}
		out = api.OpsCommandSession{Session: r.Summary.Session, Run: r.Summary.ID, Status: r.Summary.Status, Definition: d,
			After: len(v.Echo), Echo: append([]api.OpsEcho{}, v.Echo[in.After:]...), Limited: v.Limited,
			Targets: []api.OpsSessionTarget{}, Rounds: []api.OpsSessionRound{}}
		if r.Summary.Status == "running" {
			out.Queued, err = s.Bus.QueuedJob(ctx, tx, a.Space, r.Job)
			if err != nil {
				return err
			}
		}
		out.Busy, out.Hold, err = sessionReservations(ctx, tx, a, out.Session, "")
		if err != nil {
			return err
		}
		for _, item := range r.Results {
			out.Targets = append(out.Targets, api.OpsSessionTarget{Node: item.Node, Status: item.Status, Exit: item.Exit,
				Stopping: v.Stop[item.Node] && (item.Status == "pending" || item.Status == "inflight")})
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,status,started_at,json_extract(CAST(snapshot AS TEXT),'$.Frozen.Actor'),
 json_extract(CAST(snapshot AS TEXT),'$.Frozen.Change.definition.command'),
 coalesce(json_extract(CAST(snapshot AS TEXT),'$.Frozen.Change.definition.preset'),''),
 json_array_length(CAST(snapshot AS TEXT),'$.Frozen.Change.definition.nodes')
 FROM ops_runs WHERE space_id=? AND member=? AND
 json_extract(CAST(snapshot AS TEXT),'$.Summary.session')=? ORDER BY started_at DESC,id DESC LIMIT 12`, a.Space, a.Member, out.Session)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var prev api.OpsSessionRound
			var raw []byte
			var owner access.Subject
			if err := rows.Scan(&prev.ID, &prev.Status, &prev.At, &raw, &prev.Command, &prev.Preset, &prev.Count); err != nil {
				return err
			}
			if json.Unmarshal(raw, &owner) != nil || owner != a {
				continue
			}
			out.Rounds = append(out.Rounds, prev)
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsCommandSession{}, err
	}
	return out, nil
}

func (s *Service) CommandStop(ctx context.Context, in api.OpsCommandStop) (api.OpsStopReceipt, error) {
	var out api.OpsStopReceipt
	err := s.Run(ctx, "ops.command_stop", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, _, err := s.sessionRun(ctx, tx, a, in.Run)
		if err != nil {
			return err
		}
		if r.Summary.Status != "running" {
			return access.ErrConflict
		}
		if in.Node != "" && !slices.Contains(r.Frozen.Change.Definition.Nodes, in.Node) {
			return access.ErrInvalid
		}
		if r.Terminal.Stop == nil {
			r.Terminal.Stop = map[string]bool{}
		}
		active := r.Active
		queued := false
		if !r.Prepared {
			queued, err = s.Bus.QueuedJob(ctx, tx, a.Space, r.Job)
			if err != nil {
				return err
			}
			if !queued {
				// Claim already reserved this wave. Until preparation, leave
				// its stopped nodes for perform so a later wave cannot use it.
				active = next(&r)
			}
		}
		for i, v := range r.Results {
			if in.Node != "" && v.Node != in.Node || v.Status != "inflight" && v.Status != "pending" || r.Terminal.Stop[v.Node] {
				continue
			}
			r.Terminal.Stop[v.Node] = true
			// Stop later waves even if the current wave subsequently
			// crosses the failure threshold and no more jobs are queued.
			if v.Status == "pending" && !slices.Contains(active, i) {
				v.Status, v.Exit = "stopped", -1
				r.Results[i] = v
				if err := s.event(ctx, tx, &r, v); err != nil {
					return err
				}
			}
			out.Accepted++
			trace := a.Trace(v.Node)
			trace.Cause = in.Run
			if err := s.Bus.Audit(ctx, tx, trace, "ops.command_stop", "ok"); err != nil {
				return err
			}
		}
		if out.Accepted == 0 {
			return nil
		}
		if queued {
			if err := s.reserveBatch(ctx, tx, &r); err != nil {
				return err
			}
		}
		return s.save(ctx, tx, &r)
	})
	if err != nil {
		return api.OpsStopReceipt{}, err
	}
	return out, nil
}

// Only complete lines are accepted. A partial token never crosses an
// event boundary. A live echo is not an execution receipt.
func (t *terminalState) append(node string, at int64, stdout, stderr string) bool {
	if t.Limited || stdout == "" && stderr == "" {
		return false
	}
	v := api.OpsEcho{Node: node, At: at, Output: domain.SafeOutput(stdout), Stderr: domain.SafeOutput(stderr)}
	n := len(v.Output) + len(v.Stderr)
	if len(t.Echo) >= 1024 || t.Bytes+n > 64<<10 {
		t.Limited = true
		return true
	}
	t.Bytes += n
	t.Echo = append(t.Echo, v)
	return true
}

func (s *Service) commandProgress(ctx context.Context, j work.Job, i int, node string, stdout, stderr string) bool {
	if len(stdout) > 16384 || len(stderr) > 16384 || stdout != "" && !strings.HasSuffix(stdout, "\n") || stderr != "" && !strings.HasSuffix(stderr, "\n") {
		return false
	}
	return s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		r, err := current(ctx, tx, j)
		if err != nil {
			return err
		}
		if r.Terminal == nil || r.Terminal.Stop[node] || !slices.Contains(r.Active, i) || r.Results[i].Node != node || r.Results[i].Status != "inflight" {
			return access.ErrConflict
		}
		if err = s.validate(ctx, tx, r.Frozen); err != nil {
			return err
		}
		if r.Terminal.append(node, s.Bus.Now().UnixMilli(), stdout, stderr) {
			return s.save(ctx, tx, &r)
		}
		return nil
	}) == nil
}
