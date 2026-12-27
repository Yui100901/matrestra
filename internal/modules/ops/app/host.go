package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const hostPage = 10

func (s *Service) readHost(ctx context.Context, tx *sql.Tx, a access.Subject, id string) error {
	for _, point := range []string{"nodes.read", "ssh.read", "ops.read"} {
		if err := s.Background(ctx, tx, a, point, scope(id)); err != nil {
			return err
		}
	}
	return nil
}

// Host reads local records only. A missing or expired connection must not
// prevent an authorized operator from recovering a previous receipt.
func (s *Service) Host(ctx context.Context, in api.OpsHostQuery) (api.OpsHostPage, error) {
	out := api.OpsHostPage{Runs: []api.OpsSummary{}, Commands: []api.OpsCommand{}}
	err := s.Run(ctx, "ops.host", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.ID.MatchString(in.NodeID) || in.Page < 1 || in.Page > 1000000 {
			return access.ErrInvalid
		}
		if err := s.readHost(ctx, tx, a, in.NodeID); err != nil {
			return err
		}
		n, err := s.Resolve(ctx, tx, a.Space, in.NodeID)
		if err != nil || n.ID != in.NodeID || n.Kind != "server" {
			return access.ErrDenied
		}
		if err := s.offer(ctx, tx, a, in.NodeID, &out); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND host_node=? ORDER BY started_at DESC,id LIMIT ? OFFSET ?`,
			a.Space, a.Member, in.NodeID, hostPage+1, (in.Page-1)*hostPage)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Runs) == hostPage {
				out.More = true
				break
			}
			var raw []byte
			var item struct{ Summary api.OpsSummary }
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				return err
			}
			if item.Summary.HostNode != in.NodeID || item.Summary.Member != a.Member {
				return access.ErrConflict
			}
			out.Runs = append(out.Runs, item.Summary)
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsHostPage{}, err
	}
	return out, nil
}

func (s *Service) offer(ctx context.Context, tx *sql.Tx, a access.Subject, id string, out *api.OpsHostPage) error {
	if err := s.Background(ctx, tx, a, "ops.command", scope(id)); err != nil {
		if errors.Is(err, access.ErrDenied) {
			out.Blocked = "permission"
			return nil
		}
		return err
	}
	t, reason, err := s.Candidate(ctx, tx, a, id)
	if err != nil {
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			out.Blocked = reason
			return nil
		}
		return err
	}
	if s.Protect != nil {
		if err := s.Protect(ctx, tx, t, "command"); err != nil {
			if errors.Is(err, access.ErrDenied) {
				out.Blocked = "protected"
				return nil
			}
			return err
		}
	}
	p, err := s.loadPolicy(ctx, tx, a.Space, id)
	if err != nil {
		return err
	}
	out.Commands, out.Version, out.Target = s.catalogFor(p), s.policyVersion(p), &t.Binding.SSHRef
	return nil
}

func command(catalog []api.OpsCommand, id, preset string) (api.OpsCommand, string, bool) {
	for _, cmd := range catalog {
		if cmd.ID != id {
			continue
		}
		if preset == "" {
			return cmd, "", true
		}
		for _, p := range cmd.Presets {
			if p.ID == preset {
				return cmd, p.Label, true
			}
		}
	}
	return api.OpsCommand{}, "", false
}

type hostImpact struct {
	Request string
	Preview confirmation
}

func (s *Service) hostCommand(ctx context.Context, tx *sql.Tx, a access.Subject, in api.OpsHostCommand) (hostImpact, bool, error) {
	var impact hostImpact
	if !domain.ID.MatchString(in.RequestID) || len(in.RequestID) < 16 || !domain.ID.MatchString(in.Target.NodeID) {
		return impact, false, access.ErrInvalid
	}
	if err := s.readHost(ctx, tx, a, in.Target.NodeID); err != nil {
		return impact, false, err
	}
	policy, err := s.loadPolicy(ctx, tx, a.Space, in.Target.NodeID)
	if err != nil {
		return impact, false, err
	}
	if in.Version == "" || in.Version != s.policyVersion(policy) {
		return impact, false, access.ErrConflict
	}
	cmd, option, ok := command(s.catalogFor(policy), in.Command, in.Preset)
	if !ok {
		return impact, false, access.ErrInvalid
	}
	id := in.Target.NodeID
	d := api.OpsDefinition{Name: "单机命令 · " + cmd.ID, Kind: "command", Command: cmd.ID, Preset: in.Preset,
		Nodes: []string{id}, Batches: []int{1}, Threshold: 1}
	if option != "" && len(d.Name)+len(option)+4 <= 160 {
		d.Name += " · " + option
	}
	// Reuse the batch admission decision (including production protection,
	// all grants and the owner's connection). Do not dial during review.
	p, err := s.inspect(ctx, tx, a, api.OpsChange{Action: "run", Definition: d})
	if err != nil {
		return impact, false, err
	}
	if len(p.Frozen.Hosts) != 1 || p.Frozen.Hosts[0].Binding.SSHRef != in.Target {
		return impact, false, access.ErrConflict
	}
	return hostImpact{in.RequestID, p}, cmd.ReadOnly, nil
}

func (s *Service) HostReview(ctx context.Context, in api.OpsHostCommand) (api.Ticket, error) {
	return s.Acknowledge(ctx, "ops.host_run", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		impact, readOnly, err := s.hostCommand(ctx, tx, a, in)
		if err != nil {
			return nil, err
		}
		if readOnly {
			return nil, access.ErrInvalid
		}
		return impact, nil
	})
}

func (s *Service) HostApply(ctx context.Context, in api.OpsHostApply) (api.OpsReceipt, error) {
	var out api.OpsReceipt
	err := s.Run(ctx, "ops.host_run", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		impact, readOnly, err := s.hostCommand(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		// The lookup, token consumption and enqueue share one writer. A lost
		// HTTP response can return the same receipt, never dispatch another job.
		f := impact.Preview.Frozen
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND request_key=?`, a.Space, a.Member, impact.Request).Scan(&raw)
		if err == nil {
			var previous run
			if err := json.Unmarshal(raw, &previous); err != nil {
				return err
			}
			if !same(previous.Frozen, f) || previous.Summary.HostNode != in.Change.Target.NodeID {
				return access.ErrConflict
			}
			out.RunID = previous.Summary.ID
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !readOnly {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "ops.host_run", impact); err != nil {
				return err
			}
		} else if in.Token != "" {
			return access.ErrInvalid
		}
		trace := a.Trace(in.Change.Target.NodeID)
		out.RunID, err = s.startRun(ctx, tx, f, 0, "", impact.Request)
		if err != nil {
			return err
		}
		trace.Cause = out.RunID
		if err = s.Bus.Audit(ctx, tx, trace, "ops.host_target", "ok"); err != nil {
			return err
		}
		trace.Target = out.RunID
		return s.Bus.Audit(ctx, tx, trace, "ops.host_accept", "ok")
	})
	if err != nil {
		return api.OpsReceipt{}, err
	}
	return out, nil
}
