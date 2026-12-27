package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	runFlow             = "run_execution_flow"
	inspectServer       = "inspect_servers"
	runCommand          = "execute_command"
	controlManage       = "ai.configure"
	request             = "ai.request"
	review              = "ai.review"
	controlPolicyAction = "ai.control.policy"
)

// A provider can admit one typed operation into the current writer
// transaction. No adapter accepts model text, arbitrary RPCs or raw commands.
type ControlProvider interface {
	PreviewControlled(context.Context, *sql.Tx, access.Subject, api.ControlTarget, bool) (api.ControlImpact, string, error)
	StartControlled(context.Context, *sql.Tx, access.Subject, api.ControlTarget, string) (string, error)
	ControlledStatus(context.Context, *sql.Tx, access.Subject, api.ControlTarget, string, string) (string, error)
}

var controlTools = []api.AssistantTool{
	{ID: runFlow, Label: "运行纯计算图", Version: 1, Risk: "high", Permission: "engine.run", Source: "MANUAL", Recovery: "local_receipt"},
	{ID: inspectServer, Label: "单机巡检", Version: 1, Risk: "high", Permission: "ops.command", Source: "MANUAL", Recovery: "ops_receipt"},
	{ID: runCommand, Label: "执行固定只读命令", Version: 1, Risk: "high", Permission: "ops.command", Source: "MANUAL", Recovery: "ops_receipt"},
}

func (s *Service) provider(ctx context.Context, tx *sql.Tx, tool string) (ControlProvider, error) {
	var module string
	var p ControlProvider
	switch tool {
	case runFlow:
		module, p = "engine", s.Flows
	case inspectServer, runCommand:
		module, p = "ops", s.Commands
	default:
		return nil, access.ErrInvalid
	}
	if p == nil || s.Bus.Require(ctx, tx, module) != nil {
		return nil, access.ErrDenied
	}
	return p, nil
}

func validPolicy(p api.ControlPolicy) bool {
	t := p.Target
	if !nonce.MatchString(p.MemberID) || p.MemberRevision < 1 || p.Revision < 0 || !nonce.MatchString(t.ID) || t.Revision < 1 {
		return false
	}
	switch t.Tool {
	case runFlow:
		return t.Option == "start"
	case inspectServer:
		return t.Option == "uptime"
	case runCommand:
		return t.Option == "kernel" || t.Option == "disk"
	}
	return false
}

func objectChecks(t api.ControlTarget, execute bool) []access.ObjectCheck {
	var points []string
	var scope api.Scope
	if t.Tool == runFlow {
		scope = graphs.Scope(t.ID)
		points = []string{"engine.read"}
		if execute {
			points = append(points, "engine.run")
		}
	} else {
		scope = nodes.Scope(api.Node{Kind: "server", ID: t.ID})
		points = []string{"nodes.read", "ops.read"}
		if execute {
			points = append(points, "ssh.read", "ssh.use", "ops.command")
		}
	}
	out := make([]access.ObjectCheck, 0, len(points))
	for _, point := range points {
		out = append(out, access.ObjectCheck{Point: point, Target: scope})
	}
	return out
}

func (s *Service) controlStamp(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, point string) (string, error) {
	checks := objectChecks(t, point == request)
	checks = append(checks, access.ObjectCheck{Point: "ai.use"}, access.ObjectCheck{Point: point})
	if t.Tool != runFlow && point == request {
		checks = append(checks, access.ObjectCheck{Point: "vault.use"})
	}
	return s.GrantStamp(ctx, tx, a, checks...)
}

type controlPolicy struct {
	Policy                   api.ControlPolicy
	Impact                   api.ControlImpact
	Manager                  access.Subject
	Authority, Holder, Basis string
	Tool                     api.AssistantTool
}

func scanControlPolicy(row scanner) (controlPolicy, error) {
	var raw []byte
	var revision int64
	var enabled bool
	var c controlPolicy
	if err := row.Scan(&raw, &revision, &enabled); err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	c.Policy.Revision, c.Policy.Enabled = revision, enabled
	return c, nil
}

func readControlPolicy(ctx context.Context, tx *sql.Tx, space string, p api.ControlPolicy) (controlPolicy, error) {
	return scanControlPolicy(tx.QueryRowContext(ctx, `SELECT snapshot,revision,enabled FROM ai_control_policies
 WHERE space_id=? AND tool=? AND member_id=? AND target=? AND option=?`, space, p.Target.Tool, p.MemberID, p.Target.ID, p.Target.Option))
}

func separate(a, b access.Subject) bool {
	return a.Space == b.Space && a.Person != "" && b.Person != "" && a.Member != b.Member && a.Person != b.Person && a.Principal != b.Principal
}

// Bind the manager's read authority and the recipient's existing business
// permissions to this exact policy. A policy can never grant a missing right.
func (s *Service) bindPolicy(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ControlPolicy) (controlPolicy, error) {
	c := controlPolicy{Manager: a, Policy: p}
	driver, err := s.provider(ctx, tx, p.Target.Tool)
	if err != nil {
		return c, err
	}
	for _, v := range controlTools {
		if v.ID == p.Target.Tool {
			c.Tool = v
		}
	}
	c.Authority, err = s.controlStamp(ctx, tx, a, p.Target, controlManage)
	if err != nil {
		return c, err
	}
	c.Holder, err = s.ObjectStamp(ctx, tx, a.Space, p.MemberID, "person", objectChecks(p.Target, true)...)
	if err != nil {
		return c, err
	}
	c.Impact, c.Basis, err = driver.PreviewControlled(ctx, tx, a, p.Target, false)
	return c, err
}

func (s *Service) inspectControlPolicy(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ControlPolicy) (controlPolicy, error) {
	var empty controlPolicy
	if !validPolicy(p) {
		return empty, access.ErrInvalid
	}
	prev, err := readControlPolicy(ctx, tx, a.Space, p)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	if prev.Policy.Revision != p.Revision {
		return empty, access.ErrConflict
	}
	if !p.Enabled {
		// An operator may revoke an obsolete grant even when its provider,
		// user or endpoint is no longer available.
		if !prev.Policy.Enabled {
			return empty, access.ErrConflict
		}
		prev.Policy.Enabled = false
		if prev.Policy != p || p.Revision == 0 || err != nil {
			return empty, access.ErrConflict
		}
		return prev, nil
	}
	if a.Member == p.MemberID {
		return empty, access.ErrDenied
	}
	members, err := s.Holders(ctx, tx, request)
	if err != nil {
		return empty, err
	}
	for _, m := range members {
		if m.ID == p.MemberID && m.Revision == p.MemberRevision {
			c, err := s.bindPolicy(ctx, tx, a, p)
			if err == nil && prev == c {
				return empty, access.ErrConflict
			}
			return c, err
		}
	}
	return empty, access.ErrDenied
}

func (s *Service) ControlPolicyPreview(ctx context.Context, p api.ControlPolicy) (api.ControlImpact, error) {
	var plan controlPolicy
	err := s.Run(ctx, "ai.control.policy.preview", controlManage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		plan, err = s.inspectControlPolicy(ctx, tx, a, p)
		return err
	})
	// Revoking an obsolete policy does not require access to the target.
	// In that case never return the old provider's snapshot.
	if err != nil || !p.Enabled {
		return api.ControlImpact{}, err
	}
	return plan.Impact, nil
}

func (s *Service) ControlPolicyReview(ctx context.Context, in api.ControlPolicyReview) (api.Ticket, error) {
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectControlPolicy(ctx, tx, a, in.Policy)
	}
	if !in.Policy.Enabled {
		return s.Acknowledge(ctx, controlPolicyAction, controlManage, inspect)
	}
	if _, err := s.ControlPolicyPreview(ctx, in.Policy); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, controlPolicyAction, controlManage, inspect)
}

func (s *Service) ControlPolicyApply(ctx context.Context, in api.ControlPolicyApply) (api.ControlGrant, error) {
	var out api.ControlGrant
	err := s.Run(ctx, controlPolicyAction, controlManage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspectControlPolicy(ctx, tx, a, in.Policy)
		if err != nil {
			return err
		}
		if c.Policy.Enabled {
			err = s.Consume(ctx, tx, in.Token, controlPolicyAction, c)
		} else {
			err = s.ConsumeImpact(ctx, tx, in.Token, controlPolicyAction, c)
		}
		if err != nil {
			return err
		}
		c.Policy.Revision++
		p := c.Policy
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_control_policies(space_id,tool,member_id,target,option,revision,enabled,snapshot)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(space_id,tool,member_id,target,option)
 DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,snapshot=excluded.snapshot`,
			a.Space, p.Target.Tool, p.MemberID, p.Target.ID, p.Target.Option, p.Revision, p.Enabled, raw)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE ai_controls SET state='revoked',revision=revision+1,updated_at=? WHERE space_id=? AND tool=? AND member_id=? AND target=? AND option=? AND state IN ('pending','approved')`,
			s.Bus.Now().UnixMilli(), a.Space, p.Target.Tool, p.MemberID, p.Target.ID, p.Target.Option)
		if err != nil {
			return err
		}
		out = api.ControlGrant{Policy: p, Active: p.Enabled}
		if p.Enabled {
			out.Impact = c.Impact
		}
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		}
		return s.Audit(ctx, tx, a, controlPolicyAction+"."+state, p.Target.Tool+"."+p.Target.ID+"."+p.MemberID+"."+p.Target.Option)
	})
	if err != nil {
		return api.ControlGrant{}, err
	}
	return out, nil
}
