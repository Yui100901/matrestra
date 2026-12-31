package app

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

const diagnosticAction = "ops.diagnostic"

// AgentLink omits all authentication material and volatile renewal times.
// The host supplies these facts from the current identity transaction.
type AgentLink struct {
	DeviceID                         string
	KeyVersion, Generation, Revision int64
	Online, Enabled                  bool
}

type diagnosticPlan struct {
	ID, Command, Name, Config                   string
	Actor                                       access.Subject
	Target                                      api.OpsDiagnosticTarget
	Capability, PolicyRevision, BindingRevision int64
	Agent                                       AgentLink
	SSH                                         *snapshot
}

type diagnostic struct {
	Plan                   diagnosticPlan
	Status, Reason, Output string
	Created, Deadline      int64
}

func (d diagnostic) receipt() api.OpsDiagnosticReceipt {
	p := d.Plan
	return api.OpsDiagnosticReceipt{OpsDiagnosticTarget: p.Target, ID: p.ID, Name: p.Name, Command: p.Command, Member: p.Actor.Member,
		Capability: p.Capability, Generation: p.Agent.Generation, PolicyRevision: p.PolicyRevision, BindingRevision: p.BindingRevision,
		Status: d.Status, Reason: d.Reason, CreatedAt: d.Created, Deadline: d.Deadline, Output: d.Output}
}

func (s *Service) canReadDiagnostic(ctx context.Context, tx *sql.Tx, a access.Subject, t api.OpsDiagnosticTarget) error {
	point := "ssh.read"
	if t.Channel == "agent" {
		point = "identity.read"
	}
	for _, permission := range []string{"nodes.read", "ops.read", point} {
		if err := s.Background(ctx, tx, a, permission, scope(t.NodeID)); err != nil {
			return err
		}
	}
	return nil
}

// The same check runs during preview, confirmation, single-use claim and
// immediately before starting. Never turn an unavailable agent into SSH.
func (s *Service) checkDiagnostic(ctx context.Context, tx *sql.Tx, a access.Subject, id, cmd string, t api.OpsDiagnosticTarget) (diagnostic, error) {
	d := diagnostic{Plan: diagnosticPlan{ID: id, Command: cmd, Actor: a, Target: t, Config: s.ConfigVersion}, Status: "rejected"}
	p := &d.Plan
	if err := s.canReadDiagnostic(ctx, tx, a, t); err != nil {
		return d, err
	}
	n, err := s.Resolve(ctx, tx, a.Space, t.NodeID)
	if err != nil || n.ID != t.NodeID || n.Kind != "server" || n.Retired {
		return d, access.ErrDenied
	}
	p.Name, p.Capability = n.Name, n.Version
	if n.Revision != t.NodeRevision {
		d.Reason = "revision"
		return d, nil
	}
	if err = s.Background(ctx, tx, a, "ops.command", scope(n.ID)); err != nil {
		if !errors.Is(err, access.ErrDenied) {
			return d, err
		}
		d.Reason = "permission"
		return d, nil
	}
	policy, err := s.loadPolicy(ctx, tx, a.Space, n.ID)
	if err != nil {
		return d, err
	}
	p.PolicyRevision = policy.Revision
	item, _, ok := command(s.catalogFor(policy), cmd, "")
	if !ok || !item.ReadOnly || !device.DiagnosticCommand(cmd) {
		d.Reason = "policy"
		return d, nil
	}
	switch t.Channel {
	case "ssh":
		def := api.OpsDefinition{Name: "只读诊断 · " + cmd, Kind: "command", Command: cmd, Nodes: []string{n.ID}, Batches: []int{1}, Threshold: 1}
		f, err := s.freeze(ctx, tx, a, api.OpsChange{Action: "run", Definition: def})
		if err != nil {
			if !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) && !errors.Is(err, work.ErrUnavailable) {
				return d, err
			}
			d.Reason = "ssh"
			return d, nil
		}
		if len(f.Hosts) != 1 || s.Protect == nil {
			return d, access.ErrDenied
		}
		p.SSH, p.BindingRevision = &f, f.Hosts[0].Binding.Revision
	case "agent":
		if n.TypeID != "builtin.server" || (n.Version != 1 && n.Version != 2) || s.AgentLink == nil || s.ProtectAgent == nil ||
			s.Bus.Require(ctx, tx, "https") != nil || s.Bus.Require(ctx, tx, "identity") != nil {
			d.Reason = "capability"
			return d, nil
		}
		p.BindingRevision, err = s.ProtectAgent(ctx, tx, a.Space, n.ID)
		if errors.Is(err, access.ErrDenied) {
			d.Reason = "protected"
			return d, nil
		}
		if err != nil {
			return d, err
		}
		p.Agent, err = s.AgentLink(ctx, tx, a.Space, n.Node)
		if errors.Is(err, access.ErrDenied) {
			d.Reason = "identity"
			return d, nil
		}
		if err != nil {
			return d, err
		}
		if !p.Agent.Online {
			d.Status, d.Reason = "offline", "offline"
			return d, nil
		}
		if !p.Agent.Enabled {
			d.Reason = "capability"
			return d, nil
		}
	default:
		return d, access.ErrInvalid
	}
	d.Status = "ready"
	return d, nil
}

func (s *Service) recheckDiagnostic(ctx context.Context, tx *sql.Tx, p diagnosticPlan) error {
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return err
	}
	d, err := s.checkDiagnostic(ctx, tx, p.Actor, p.ID, p.Command, p.Target)
	if err != nil {
		return err
	}
	if d.Status != "ready" || !reflect.DeepEqual(p, d.Plan) {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) diagnostics(ctx context.Context, tx *sql.Tx, a access.Subject, in api.OpsDiagnosticChange) ([]diagnostic, error) {
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return nil, err
	}
	if in.RequestID == "" || !device.DiagnosticCommand(in.Command) || len(in.Targets) < 1 || len(in.Targets) > 32 {
		return nil, access.ErrInvalid
	}
	id, err := access.CreationID(a, diagnosticAction, in.RequestID)
	if err != nil {
		return nil, err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ops_diagnostics WHERE space_id=? AND operation_id=?)", a.Space, id).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, access.ErrConflict
	}
	seen := map[string]bool{}
	pins := map[string]bool{}
	var list []diagnostic
	for _, t := range in.Targets {
		if !domain.ID.MatchString(t.NodeID) || t.NodeRevision < 1 || seen[t.NodeID] || (t.Channel != "ssh" && t.Channel != "agent") {
			return nil, access.ErrInvalid
		}
		seen[t.NodeID] = true
		d, err := s.checkDiagnostic(ctx, tx, a, id, in.Command, t)
		if err != nil {
			return nil, err
		}
		if d.Plan.SSH != nil {
			pin := d.Plan.SSH.Hosts[0].Binding.Trusted.Fingerprint
			if pins[pin] {
				return nil, access.ErrInvalid
			}
			pins[pin] = true
		}
		if d.Status == "ready" {
			var busy bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ops_diagnostics WHERE space_id=? AND node_id=?
 AND status IN ('queued','offered','running') AND deadline>?)`, a.Space, t.NodeID, s.Bus.Now().UnixMilli()).Scan(&busy)
			if err != nil {
				return nil, err
			}
			if busy {
				d.Status, d.Reason = "rejected", "busy"
			}
		}
		list = append(list, d)
	}
	return list, nil
}

func (s *Service) DiagnosticPreview(ctx context.Context, in api.OpsDiagnosticChange) (api.OpsDiagnosticPage, error) {
	var out api.OpsDiagnosticPage
	ticket, err := s.Acknowledge(ctx, diagnosticAction, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		list, err := s.diagnostics(ctx, tx, a, in)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			out.Items = append(out.Items, d.receipt())
		}
		return list, nil
	})
	if err != nil {
		return api.OpsDiagnosticPage{}, err
	}
	out.Ticket = &ticket
	return out, nil
}

func (s *Service) DiagnosticApply(ctx context.Context, in api.OpsDiagnosticApply) (api.OpsDiagnosticPage, error) {
	var out api.OpsDiagnosticPage
	err := s.Run(ctx, diagnosticAction, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		list, err := s.diagnostics(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, diagnosticAction, list); err != nil {
			return err
		}
		now := s.Bus.Now().UnixMilli()
		for _, d := range list {
			d.Created = now
			if d.Status == "ready" {
				if err = s.expireDiagnostic(ctx, tx, a.Space, d.Plan.Target.NodeID, now); err != nil {
					return err
				}
				d.Status, d.Deadline = "queued", now+45000
			}
			if err = s.insertDiagnostic(ctx, tx, d); err != nil {
				return err
			}
			out.Items = append(out.Items, d.receipt())
		}
		// Only an accepted business operation may expose its correlation
		// number in the audit projection. Never use the session or ticket.
		trace := a.Trace(list[0].Plan.ID)
		trace.Cause = trace.Target
		return s.Bus.Audit(ctx, tx, trace, "ops.diagnostic.accept", "ok")
	})
	if err != nil {
		return api.OpsDiagnosticPage{}, err
	}
	return out, nil
}
