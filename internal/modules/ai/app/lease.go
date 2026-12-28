package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Vault interface {
	ModelReference(context.Context, *sql.Tx, access.Subject, string) (api.VaultReference, error)
	WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error
}

type lease struct {
	catalog         *model.Catalog
	plan            *api.AssistantPlan
	basis           string
	specs           []api.StepSpec
	refs            []api.AssistantSource
	contextRevision string
	actor           access.Subject
	stamp           string
	order           api.AssistantOrder
	models          []api.AssistantModel
	bindings        map[string]api.VaultReference
	turn            api.AssistantTurn
	until           time.Time
}

func (s *Service) snapshot(ctx context.Context, tx *sql.Tx, a access.Subject, plan *api.AssistantPlan) (lease, error) {
	p := lease{actor: a, plan: plan, bindings: map[string]api.VaultReference{}}
	var err error
	if p.offline() {
		p.order.BudgetMS = 5000
		p.stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.use"})
		if err != nil {
			return p, err
		}
		return s.withDraftBasis(ctx, tx, p)
	}
	data, err := s.catalog(ctx, tx, a.Space)
	if err != nil {
		return p, err
	}
	p.catalog = data.models
	p.order, err = s.order(ctx, tx, a.Space, p.catalog.Revision())
	if err != nil {
		return p, err
	}
	p.models, err = p.catalog.Select(p.order)
	if err != nil || len(p.models) == 0 {
		return p, model.ErrConfiguration
	}
	if s.Vault == nil {
		return p, access.ErrDenied
	}
	p.stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.use"}, access.ObjectCheck{Point: "vault.use"})
	if err != nil {
		return p, err
	}
	for _, m := range p.models {
		ref, err := s.Vault.ModelReference(ctx, tx, a, m.Target)
		if err != nil {
			return p, err
		}
		p.bindings[m.ID] = ref
	}
	return s.withDraftBasis(ctx, tx, p)
}

func (s *Service) validate(ctx context.Context, tx *sql.Tx, p *lease) error {
	if err := s.Authority.Check(ctx, tx, "ai.use"); err != nil {
		return err
	}
	if !p.offline() {
		if err := s.Authority.Check(ctx, tx, "vault.use"); err != nil {
			return err
		}
	}
	a, t := p.actor, p.turn
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM ai_sessions WHERE space_id=? AND id=? AND member_id=? AND principal_id=? AND revision=? AND lease=? AND deadline>?`,
		a.Space, t.SessionID, a.Member, a.Principal, t.Revision, t.ID, s.Bus.Now().UnixMilli()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || !time.Now().Before(p.until) {
		return access.ErrConflict
	}
	if err != nil {
		return err
	}
	current, err := s.snapshot(ctx, tx, a, p.plan)
	if err != nil {
		return err
	}
	if current.basis != p.basis || current.stamp != p.stamp || current.order.Revision != p.order.Revision || !slices.Equal(current.models, p.models) {
		return access.ErrConflict
	}
	for id, ref := range p.bindings {
		if current.bindings[id] != ref {
			return access.ErrConflict
		}
	}
	return s.recheckSources(ctx, tx, p)
}

func askHash(in api.AssistantAsk) string {
	raw, _ := json.Marshal(in)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// Start and commit the lease before any I/O. Retries of the same request
// only read its recorded state, even after a disconnect.
func (s *Service) begin(ctx context.Context, in api.AssistantAsk) (lease, error) {
	var p lease
	err := s.Run(ctx, "ai.ask", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !validAsk(in) {
			return access.ErrInvalid
		}
		hash := askHash(in)
		var sid, prior string
		err := tx.QueryRowContext(ctx, `SELECT t.session_id,t.input_hash FROM ai_turns t JOIN ai_sessions s ON s.space_id=t.space_id AND s.id=t.session_id
  WHERE t.space_id=? AND t.member_id=? AND t.request_id=? AND s.principal_id=?`, a.Space, a.Member, in.RequestID, a.Principal).Scan(&sid, &prior)
		if err == nil {
			if prior != hash {
				return access.ErrConflict
			}
			if err = s.expire(ctx, tx, a, sid); err != nil {
				return err
			}
			p.turn, err = scanTurn(tx.QueryRowContext(ctx, `SELECT id,session_id,revision,mode,question,state,reply,attempts,created_at FROM ai_turns WHERE space_id=? AND member_id=? AND request_id=?`, a.Space, a.Member, in.RequestID))
			if err != nil {
				return err
			}
			return s.presentTurn(ctx, tx, a, &p.turn)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		p, err = s.snapshot(ctx, tx, a, in.Plan)
		if errors.Is(err, model.ErrConfiguration) {
			p.turn = api.AssistantTurn{State: "unconfigured", Mode: in.Mode, Citations: []api.AssistantCitation{}, Attempts: []api.AssistantAttempt{}}
			return nil
		}
		if err != nil {
			return err
		}
		now := s.Bus.Now()
		budget := time.Duration(p.order.BudgetMS) * time.Millisecond
		p.until = time.Now().Add(budget)
		t := api.AssistantTurn{ID: rand.Text(), SessionID: in.SessionID, Revision: in.Revision + 1, Mode: in.Mode, Question: in.Question, State: "running", Attempts: []api.AssistantAttempt{}, CreatedAt: now.UnixMilli()}
		if t.SessionID == "" {
			t.SessionID = rand.Text()
			if _, err = tx.ExecContext(ctx, `INSERT INTO ai_sessions(space_id,id,member_id,principal_id,revision,lease,deadline,updated_at) VALUES(?,?,?,?,0,'',0,?)`, a.Space, t.SessionID, a.Member, a.Principal, t.CreatedAt); err != nil {
				return err
			}
		} else if err = s.expire(ctx, tx, a, t.SessionID); err != nil {
			return err
		}
		claim, err := tx.ExecContext(ctx, `UPDATE ai_sessions SET revision=?,lease=?,deadline=?,updated_at=? WHERE space_id=? AND id=? AND member_id=? AND principal_id=? AND revision=? AND lease=''`, t.Revision, t.ID, now.Add(budget).UnixMilli(), t.CreatedAt, a.Space, t.SessionID, a.Member, a.Principal, in.Revision)
		if err != nil {
			return err
		}
		if n, _ := claim.RowsAffected(); n != 1 {
			return access.ErrConflict
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ai_turns(space_id,id,member_id,session_id,revision,request_id,input_hash,mode,question,state,model_revision,created_at) VALUES(?,?,?,?,?,?,?,?,?,'running',?,?)`, a.Space, t.ID, a.Member, t.SessionID, t.Revision, in.RequestID, hash, t.Mode, t.Question, p.order.Revision, t.CreatedAt); err != nil {
			return err
		}
		t.Citations = []api.AssistantCitation{}
		p.turn = t
		p.refs, p.contextRevision = in.Sources, in.ContextRevision
		if err = s.recheckSources(ctx, tx, &p); err != nil {
			return err
		}
		if err = p.saveSources(ctx, tx); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ai.ask", t.ID)
	})
	return p, err
}
