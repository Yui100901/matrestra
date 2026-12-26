package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol"
)

type Adapter interface {
	Available() error
	Probe(context.Context) error
	Run(context.Context, agent.Input, agent.Model) (agent.Result, error)
}

type Service struct {
	access.Runtime
	Flows, Commands ControlProvider
	Writer          DraftWriter
	Graphs          Graphs
	Sources         map[string]SourceReader
	Driver          Adapter
	Models          *model.Catalog
	Vault           Vault
}

func agentState(err error) string {
	if err == nil {
		return "ready"
	}
	for _, known := range []error{agent.ErrNode, agent.ErrMissing, agent.ErrVersion, agent.ErrBusy, agent.ErrProtocol} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "agent_timeout"
	}
	return "agent_failed"
}

func (s *Service) Status(ctx context.Context) (api.AssistantStatus, error) {
	var out api.AssistantStatus
	err := s.Run(ctx, "ai.status", "ai.use", func(_ context.Context, _ *sql.Tx, _ access.Subject) error {
		out.Protocol = protocol.AgentVersion
		out.State = "unchecked"
		return nil
	})
	if err == nil {
		if e := s.Driver.Available(); e != nil {
			out.State = agentState(e)
		}
	}
	return out, err
}

// Check is explicit. Page reads and startup never start an adapter.
func (s *Service) Check(ctx context.Context, in api.AssistantCheck) (api.AssistantStatus, error) {
	var stamp string
	validate := func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Protocol != protocol.AgentVersion {
			return access.ErrInvalid
		}
		current, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.use"})
		if err != nil {
			return err
		}
		if stamp != "" && current != stamp {
			return access.ErrConflict
		}
		stamp = current
		return nil
	}
	if err := s.Run(ctx, "ai.check", "ai.use", validate); err != nil {
		return api.AssistantStatus{}, err
	}
	state := agentState(s.Driver.Probe(ctx))
	err := s.Run(ctx, "ai.check", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := validate(ctx, tx, a); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ai.check", state)
	})
	if err != nil {
		return api.AssistantStatus{}, err
	}
	return api.AssistantStatus{State: state, Protocol: protocol.AgentVersion}, nil
}
