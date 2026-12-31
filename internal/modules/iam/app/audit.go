package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) Audit(ctx context.Context) ([]api.AuditEntry, error) {
	page, err := s.SearchAudit(ctx, api.AuditQuery{})
	return page.Items, err
}

func (s *Service) SearchAudit(ctx context.Context, in api.AuditQuery) (api.AuditPage, error) {
	out := api.AuditPage{Items: []api.AuditEntry{}}
	err := s.run(ctx, "audit.read", "platform.audit", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if in.Limit < 0 || in.Limit > 100 || len(in.Before) > 64 || in.Start < 0 || in.End < 0 || in.End > 0 && in.Start >= in.End ||
			in.Field != "combined" && (in.Subject != "" || in.Target != "") {
			return ErrInvalid
		}
		for _, term := range []*string{&in.Query, &in.Subject, &in.Target} {
			if len(*term) > 640 || strings.ContainsRune(*term, 0) {
				return ErrInvalid
			}
			*term = strings.TrimSpace(*term)
		}
		switch in.Field {
		case "cause":
			if in.Query == "" {
				return ErrInvalid
			}
		case "combined":
			if in.Query == "" && in.Subject == "" && in.Target == "" {
				return ErrInvalid
			}
		case "", "action", "subject", "target":
		default:
			return ErrInvalid
		}
		switch in.Outcome {
		case "", "ok", "denied", "failed", "unknown":
		default:
			return ErrInvalid
		}
		filter := work.AuditFilter{Limit: in.Limit, Before: in.Before, Field: in.Field, Query: in.Query, Category: in.Category,
			Subject: in.Subject, Target: in.Target, Outcome: in.Outcome, Start: in.Start, End: in.End}
		directory, err := s.auditContext(ctx, tx, a, &filter)
		if err != nil {
			return err
		}
		list, next, err := s.bus.AuditPage(ctx, tx, a.space.ID, filter)
		if err != nil {
			return err
		}
		if filter.Field == "" && filter.Query != "" {
			out.HasTrace, err = s.bus.HasBusinessTrace(ctx, tx, a.space.ID, filter.Query)
			if err != nil {
				return err
			}
		}
		for _, r := range list {
			out.Items = append(out.Items, api.AuditEntry{
				SubjectName: directory[r.Subject], TargetName: directory[r.Target], Matched: r.Matched,
				Cause: r.Cause, Subject: r.Subject, Target: r.Target, Action: r.Action, Outcome: r.Outcome, At: r.At,
			})
		}
		out.Next = next
		return nil
	})
	if err != nil {
		return api.AuditPage{}, err
	}
	return out, nil
}
