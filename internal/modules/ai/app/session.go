package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Disable and restore cannot carry a live adapter or provider call over to a
// new generation. A request id remains consumed even after interruption.
func Interrupt(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE ai_controls SET state='revoked',revision=revision+1 WHERE state IN ('pending','approved')`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_control_policies SET enabled=0,revision=revision+1 WHERE enabled=1`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_proposals SET state='revoked',revision=revision+1 WHERE state IN ('pending','approved')`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_tool_policies SET enabled=0,revision=revision+1 WHERE enabled=1`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_turns SET state='interrupted' WHERE state='running'`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE ai_sessions SET lease='',deadline=0 WHERE lease<>''`)
	return err
}

var nonce = regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`)
var opaque = regexp.MustCompile(`(?i)(sk-|gh[pousr]_|github_pat_|AKIA)[a-z0-9_-]{8,}`)

// Never persist a raw provider document. Drop entire marked lines before
// clipping so a cut cannot leave an unrecognized secret fragment.
func safeText(text string, limit int) string {
	var b strings.Builder
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if opaque.MatchString(line) {
			line = "[已脱敏]"
		} else {
			line = sanitize.Redact(line)
		}
		if b.Len()+len(line)+1 > limit {
			b.WriteString("\n…")
			break
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}

func validAsk(in api.AssistantAsk) bool {
	return nonce.MatchString(in.RequestID) && ((in.SessionID == "" && in.Revision == 0) || (nonce.MatchString(in.SessionID) && in.Revision > 0)) &&
		validMode(in) && len(in.Question) <= 8192 && utf8.ValidString(in.Question) && in.Question != "" && safeText(in.Question, 8192) == in.Question
}

type scanner interface{ Scan(...any) error }

func scanTurn(row scanner) (api.AssistantTurn, error) {
	var t api.AssistantTurn
	var attempts []byte
	err := row.Scan(&t.ID, &t.SessionID, &t.Revision, &t.Mode, &t.Question, &t.State, &t.Text, &attempts, &t.CreatedAt)
	if err == nil {
		err = json.Unmarshal(attempts, &t.Attempts)
	}
	return t, err
}

func (s *Service) expire(ctx context.Context, tx *sql.Tx, a access.Subject, id string) error {
	now := s.Bus.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE ai_turns SET state='interrupted'
 WHERE space_id=? AND session_id=? AND state='running' AND id IN
 (SELECT lease FROM ai_sessions WHERE space_id=? AND id=? AND deadline<=? AND member_id=? AND principal_id=?)`,
		a.Space, id, a.Space, id, now, a.Member, a.Principal); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE ai_sessions SET lease='',deadline=0 WHERE space_id=? AND id=? AND member_id=? AND principal_id=? AND lease<>'' AND deadline<=?`, a.Space, id, a.Member, a.Principal, now)
	return err
}

func (s *Service) Session(ctx context.Context, in api.AssistantSessionRef) (api.AssistantSession, error) {
	out := api.AssistantSession{Turns: []api.AssistantTurn{}}
	err := s.Run(ctx, "ai.session", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.ID != "" && !nonce.MatchString(in.ID) {
			return access.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT id,revision FROM ai_sessions WHERE space_id=? AND member_id=? AND principal_id=? AND (?='' OR id=?)
   ORDER BY updated_at DESC,id LIMIT 1`, a.Space, a.Member, a.Principal, in.ID, in.ID).Scan(&out.ID, &out.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			if in.ID == "" {
				return nil
			}
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
		if err = s.expire(ctx, tx, a, out.ID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,session_id,revision,mode,question,state,reply,attempts,created_at FROM ai_turns WHERE space_id=? AND session_id=? AND member_id=? ORDER BY revision DESC LIMIT 20`, a.Space, out.ID, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanTurn(rows)
			if err != nil {
				return err
			}
			out.Turns = append(out.Turns, t)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		slices.Reverse(out.Turns)
		for i := range out.Turns {
			if err = s.presentTurn(ctx, tx, a, &out.Turns[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.AssistantSession{}, err
	}
	return out, nil
}
