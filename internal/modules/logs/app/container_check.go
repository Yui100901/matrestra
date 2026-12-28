package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// This is an explicit, one-shot sample from a live registered container
// source. It cannot subscribe, alter a viewer cursor or export log content.
func (s *Service) ContainerLogCheck(ctx context.Context, in api.ContainerLogQuery) (api.ContainerLogCheck, error) {
	var c Collection
	var actor access.Subject
	var stamp string
	verify := func(ctx context.Context, tx *sql.Tx, a access.Subject, initial bool) error {
		live, err := s.live(ctx, tx, a.Space, in.Source.ID)
		if err != nil || live.Source.Kind != "container" || live.Source.LogRef != in.Source || live.Source.Target != in.Target.TargetID ||
			(live.Source.Selector != in.ContainerID && !strings.HasPrefix(live.Source.Selector, "name:")) {
			return access.ErrDenied
		}
		current, err := s.viewer(ctx, tx, live, true, false)
		if err != nil {
			return access.ErrDenied
		}
		if initial {
			c, actor, stamp = live, a, current
			return s.Audit(ctx, tx, a, "logs.container_check", live.Source.ID)
		}
		if live != c || actor != a || stamp != current {
			return access.ErrDenied
		}
		return nil
	}
	if err := s.Run(ctx, "logs.container_check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return verify(ctx, tx, a, true)
	}); err != nil {
		return api.ContainerLogCheck{}, err
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.live(ctx, tx, actor.Space, c.Source.ID)
		if err != nil || live != c {
			return access.ErrDenied
		}
		return s.collectible(ctx, tx, c)
	}
	batch, err := s.Providers["container"].Read(ctx, c, contract.Cursor{}, guard)
	if err != nil || batch.Next.Epoch != in.ContainerID {
		return api.ContainerLogCheck{}, access.ErrDenied
	}
	out := logFindings(batch)
	out.ObservedAt = s.Bus.Now().UnixMilli()
	if err = s.Run(ctx, "logs.container_checked", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return verify(ctx, tx, a, false)
	}); err != nil {
		return api.ContainerLogCheck{}, err
	}
	return out, nil
}

func logFindings(batch contract.Batch) api.ContainerLogCheck {
	out := api.ContainerLogCheck{Partial: batch.More || batch.Notice != ""}
	remaining := 64 << 10
	// Retain only counts, never matched lines, query data or log fragments.
	for i := len(batch.Lines) - 1; i >= 0; i-- {
		line := batch.Lines[i].Text
		if out.Lines >= 20 || len(line) > remaining {
			out.Partial = true
			break
		}
		remaining -= len(line)
		out.Lines++
		line = strings.ToLower(domain.Redact(line))
		switch {
		case strings.Contains(line, "error"), strings.Contains(line, "failed"), strings.Contains(line, "fatal"), strings.Contains(line, "错误"), strings.Contains(line, "失败"):
			out.Errors++
		case strings.Contains(line, "warn"):
			out.Warnings++
		}
	}
	out.Matched = out.Warnings + out.Errors
	return out
}
