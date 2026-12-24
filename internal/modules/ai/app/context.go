package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Readers return only typed, allowlisted projections. Never pass selectors,
// raw logs, observation bodies or run outputs through this port.
type Evidence struct {
	Summary string
	Checks  []access.ObjectCheck
}

type SourceReader func(context.Context, *sql.Tx, access.Subject, string) (Evidence, error)

var ErrUnavailable = errors.New("source unavailable")
var owners = map[string]string{"project": "projects", "node": "nodes", "run": "engine", "log": "logs"}

func (s *Service) collect(ctx context.Context, tx *sql.Tx, a access.Subject, refs []api.AssistantSource) (api.AssistantContext, error) {
	var out api.AssistantContext
	if len(refs) < 1 || len(refs) > 4 {
		return out, access.ErrInvalid
	}
	seen := map[string]bool{}
	checks := []access.ObjectCheck{{Point: "ai.use"}}
	missing := false
	for i, r := range refs {
		module := owners[r.Kind]
		if module == "" || !nonce.MatchString(r.ID) || seen[r.Kind] {
			return out, access.ErrInvalid
		}
		seen[r.Kind] = true
		citation := api.AssistantCitation{Number: i + 1, Source: r, State: "unavailable"}
		read := s.Sources[r.Kind]
		if read != nil && s.Bus.Require(ctx, tx, module) == nil {
			data, err := read(ctx, tx, a, r.ID)
			if err != nil && !errors.Is(err, ErrUnavailable) {
				return out, access.ErrDenied
			}
			if err == nil {
				if len(data.Checks) == 0 || data.Summary == "" || len(data.Summary) > 1024 || safeText(data.Summary, 1024) != data.Summary {
					return out, access.ErrDenied
				}
				checks = append(checks, data.Checks...)
				citation.State = "ready"
				citation.Summary = data.Summary
			}
		}
		if citation.State != "ready" {
			missing = true
		}
		out.Citations = append(out.Citations, citation)
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return out, err
	}
	if !missing {
		raw, err := json.Marshal([]any{"ai-context-v1", stamp, out.Citations})
		if err != nil {
			return out, err
		}
		hash := sha256.Sum256(raw)
		out.Revision = hex.EncodeToString(hash[:])
	}
	return out, nil
}

func (s *Service) ContextPreview(ctx context.Context, in api.AssistantSources) (api.AssistantContext, error) {
	var out api.AssistantContext
	err := s.Run(ctx, "ai.context", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.collect(ctx, tx, a, in.Sources)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ai.context", a.Member)
	})
	if err != nil {
		return api.AssistantContext{}, err
	}
	return out, nil
}

func (s *Service) recheckSources(ctx context.Context, tx *sql.Tx, p *lease) error {
	if len(p.refs) == 0 {
		return nil
	}
	data, err := s.collect(ctx, tx, p.actor, p.refs)
	if err != nil {
		return err
	}
	if data.Revision == "" || p.contextRevision != data.Revision {
		return access.ErrConflict
	}
	p.turn.Citations = data.Citations
	return nil
}

func (p *lease) contextText() string {
	var b strings.Builder
	for _, c := range p.turn.Citations {
		fmt.Fprintf(&b, "[%d] %s %s\n", c.Number, c.Source.Kind, c.Summary)
	}
	return b.String()
}

func (p *lease) saveSources(ctx context.Context, tx *sql.Tx) error {
	if len(p.refs) == 0 {
		return nil
	}
	refs, err := json.Marshal(p.refs)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_sources(space_id,turn_id,refs,revision) VALUES(?,?,?,?)`, p.actor.Space, p.turn.ID, string(refs), p.contextRevision)
	return err
}

// History and duplicate requests must never replay data after losing a
// grant, replacing a resource, or uninstalling an optional reader.
func (s *Service) presentTurn(ctx context.Context, tx *sql.Tx, a access.Subject, t *api.AssistantTurn) error {
	t.Citations = []api.AssistantCitation{}
	if t.Mode == "draft" && (t.State == "draft_ready" || t.State == "draft_blocked") {
		return s.presentDraft(ctx, tx, a, t)
	}
	if t.Mode != "diagnosis" {
		return nil
	}
	var refs []byte
	p := lease{actor: a}
	if err := tx.QueryRowContext(ctx, `SELECT refs,revision FROM ai_sources WHERE space_id=? AND turn_id=?`, a.Space, t.ID).Scan(&refs, &p.contextRevision); err != nil {
		return err
	}
	if json.Unmarshal(refs, &p.refs) != nil || len(p.refs) == 0 {
		return access.ErrDenied
	}
	if err := s.recheckSources(ctx, tx, &p); err != nil {
		t.State, t.Question, t.Text, t.Attempts = "restricted", "", "", []api.AssistantAttempt{}
		return nil
	}
	t.Citations = p.turn.Citations
	return nil
}
