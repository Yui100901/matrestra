package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The runner reserves these built-in names. Local MATRESTRA_OPS_COMMANDS
// extensions, lifecycle, files, schedules, batches and arguments are excluded.
func fixedDiagnostic(t api.ControlTarget) bool {
	switch t.Tool {
	case "inspect_servers":
		return t.Option == "uptime"
	case "execute_command":
		return t.Option == "kernel" || t.Option == "disk"
	}
	return false
}

func (s *Service) diagnostic(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget) (snapshot, error) {
	if !fixedDiagnostic(t) {
		return snapshot{}, access.ErrInvalid
	}
	ch := api.OpsChange{Action: "run", Definition: api.OpsDefinition{
		Name: "助手复核 · " + t.Option, Kind: "command", Command: t.Option, Nodes: []string{t.ID}, Batches: []int{1}, Threshold: 1,
	}}
	f, err := s.freeze(ctx, tx, a, ch)
	if err != nil {
		return snapshot{}, err
	}
	if len(f.Targets) != 1 || f.Targets[0].NodeRevision != t.Revision {
		return snapshot{}, access.ErrConflict
	}
	return f, nil
}

func (s *Service) PreviewControlled(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, execute bool) (api.ControlImpact, string, error) {
	var out api.ControlImpact
	if !fixedDiagnostic(t) || s.Bus.Require(ctx, tx, "ops") != nil {
		return out, "", access.ErrDenied
	}
	if !execute {
		for _, point := range []string{"nodes.read", "ops.read"} {
			if err := s.Background(ctx, tx, a, point, scope(t.ID)); err != nil {
				return out, "", err
			}
		}
		n, err := s.Resolve(ctx, tx, a.Space, t.ID)
		if err != nil || n.ID != t.ID || n.Kind != "server" || n.Retired || n.Revision != t.Revision {
			return out, "", access.ErrConflict
		}
		policy, err := s.loadPolicy(ctx, tx, a.Space, t.ID)
		if err != nil {
			return out, "", err
		}
		if _, _, ok := command(s.catalogFor(policy), t.Option, ""); !ok {
			return out, "", access.ErrDenied
		}
		return api.ControlImpact{Name: n.Name, Steps: 1}, s.policyVersion(policy), nil
	}
	f, err := s.diagnostic(ctx, tx, a, t)
	if err != nil {
		return out, "", err
	}
	v := f.Targets[0]
	// Include the exact SSH trust and credential reference in the approval
	// evidence. None of the connection details are returned to the client.
	raw, err := json.Marshal(f)
	if err != nil {
		return out, "", err
	}
	sum := sha256.Sum256(raw)
	return api.ControlImpact{Name: v.Name, Steps: 1, Binding: v.BindingRevision, CredentialVersion: v.CredentialVersion}, hex.EncodeToString(sum[:]), nil
}

func (s *Service) StartControlled(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, operation string) (string, error) {
	if operation == "" {
		return "", access.ErrInvalid
	}
	f, err := s.diagnostic(ctx, tx, a, t)
	if err != nil {
		return "", err
	}
	id, err := s.startWithCause(ctx, tx, f, 0, operation)
	if err != nil {
		return "", err
	}
	trace := a.Trace(id)
	trace.Cause = operation
	return id, s.Bus.Audit(ctx, tx, trace, "ops.run", "ok")
}

func (s *Service) ControlledStatus(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, operation, id string) (string, error) {
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return "", err
	}
	r, err := load(ctx, tx, a.Space, id)
	if err != nil {
		return "", err
	}
	d := r.Frozen.Change.Definition
	if !fixedDiagnostic(t) || operation == "" || r.Cause != operation || r.Frozen.Actor != a || d.Kind != "command" || d.Command != t.Option || len(d.Nodes) != 1 || d.Nodes[0] != t.ID {
		return "", access.ErrDenied
	}
	return r.Summary.Status, nil
}
