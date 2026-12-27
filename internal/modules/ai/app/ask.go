package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) request(ctx context.Context, p *lease, prompt agent.Prompt) (string, error) {
	text, attempts, err := model.Run(ctx, p.models, func(slot context.Context, m api.AssistantModel) (string, error) {
		ref := p.bindings[m.ID]
		var answer string
		err := s.Vault.WithConsumer(slot, p.actor, ref.CredentialID, ref.VaultUse, func(ctx context.Context, tx *sql.Tx) error {
			return s.validate(ctx, tx, p)
		}, func(key []byte) error {
			var err error
			answer, err = p.catalog.Complete(slot, m, prompt, key)
			return err
		})
		return answer, err
	})
	p.turn.Attempts = attempts
	return text, err
}

// A late or cancelled worker may retire only its own lease, and never
// deliver text. Hard crashes are handled lazily by expire.
func (s *Service) retire(ctx context.Context, p *lease, state string) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return s.Bus.DB.Write(cleanup, func(ctx context.Context, tx *sql.Tx) error {
		p.turn.State = state
		p.turn.Text = ""
		return s.finish(ctx, tx, p)
	})
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, p *lease) error {
	t, a := p.turn, p.actor
	claim, err := tx.ExecContext(ctx, `UPDATE ai_sessions SET lease='',deadline=0,updated_at=? WHERE space_id=? AND id=? AND lease=? AND revision=?`, s.Bus.Now().UnixMilli(), a.Space, t.SessionID, t.ID, t.Revision)
	if err != nil {
		return err
	}
	if n, _ := claim.RowsAffected(); n != 1 {
		return access.ErrConflict
	}
	attempts, err := json.Marshal(t.Attempts)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_turns SET state=?,reply=?,attempts=? WHERE space_id=? AND id=? AND state='running'`, t.State, t.Text, string(attempts), a.Space, t.ID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return access.ErrConflict
	}
	return s.Audit(ctx, tx, a, "ai.turn."+t.State, t.ID)
}

func failure(err error) string {
	switch {
	case errors.Is(err, model.ErrDenied):
		return "model_denied"
	case errors.Is(err, model.ErrInvalid):
		return "model_invalid"
	case errors.Is(err, model.ErrTransient):
		return "exhausted"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return agentState(err)
	}
}

func (s *Service) Ask(ctx context.Context, in api.AssistantAsk) (api.AssistantTurn, error) {
	in.Question = strings.TrimSpace(strings.ReplaceAll(in.Question, "\r\n", "\n"))
	p, err := s.begin(ctx, in)
	if err != nil {
		return api.AssistantTurn{}, err
	}
	if p.until.IsZero() {
		return p.turn, nil
	}
	slot, stop := context.WithDeadline(ctx, p.until)
	defer stop()
	var result agent.Result
	var runErr error
	if !p.offline() {
		input := agent.Input{Mode: p.turn.Mode, Question: p.turn.Question, Context: p.contextText()}
		if p.plan != nil {
			input.Context, runErr = p.draftContext()
		}
		if runErr == nil {
			result, runErr = s.Driver.Run(slot, input, func(ctx context.Context, prompt agent.Prompt) (string, error) {
				return s.request(ctx, &p, prompt)
			})
		}
	}
	if ctx.Err() != nil {
		_ = s.retire(ctx, &p, "interrupted")
		return api.AssistantTurn{}, ctx.Err()
	}
	if slot.Err() != nil || !time.Now().Before(p.until) {
		if err = s.retire(ctx, &p, "timeout"); err != nil {
			return api.AssistantTurn{}, err
		}
		// The request lost its deadline, so do not return a provider response.
		return s.readTimeout(ctx, p)
	}
	err = s.Run(ctx, "ai.finish", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != p.actor {
			return access.ErrDenied
		}
		if err := s.validate(ctx, tx, &p); err != nil {
			return err
		}
		if runErr != nil {
			p.turn.State = failure(runErr)
		} else if p.plan != nil {
			if err := s.suggest(ctx, tx, &p, result.Draft); err != nil {
				return err
			}
		} else {
			p.turn.State = "answered"
			p.turn.Text = safeText(result.Text, 16384)
		}
		return s.finish(ctx, tx, &p)
	})
	if err != nil {
		_ = s.retire(ctx, &p, "interrupted")
		return api.AssistantTurn{}, err
	}
	return p.turn, nil
}

func (s *Service) readTimeout(ctx context.Context, p lease) (api.AssistantTurn, error) {
	err := s.Run(ctx, "ai.timeout", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != p.actor {
			return access.ErrDenied
		}
		return s.presentTurn(ctx, tx, a, &p.turn)
	})
	if err != nil {
		return api.AssistantTurn{}, err
	}
	return p.turn, nil
}
