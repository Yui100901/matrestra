package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Overview struct {
	Revision      int64
	Checks        []access.ObjectCheck
	Stored, More  bool
	Lines, Marked int
	First, Last   int64
}

// Overview authorizes both the stream and its backing object, including the
// collector's current binding. Only locally stored sources are sampled. It
// never opens an SSH connection, subscribes to a stream or returns line text.
func (s *Service) Overview(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (Overview, error) {
	var out Overview
	c, err := s.live(ctx, tx, a.Space, id)
	if err != nil {
		return out, err
	}
	p, err := s.provider(ctx, tx, c.Source.Kind)
	if err != nil {
		return out, err
	}
	if _, err = s.viewer(ctx, tx, c, false, false); err != nil {
		return out, err
	}
	if p.local == nil {
		return out, nil
	}
	resources, err := p.checks(ctx, tx, a.Space, c.Source)
	if err != nil {
		return out, err
	}
	out.Checks = append([]access.ObjectCheck{{Point: "logs.read", Target: contract.Scope(c.Source)}}, resources...)
	out.Revision = c.Source.Revision
	b, err := p.local(ctx, tx, a.Space, c.Source.Target, contract.Cursor{})
	if err != nil {
		return Overview{}, err
	}
	out.Stored, out.More = true, b.More || len(b.Lines) > 128
	for i, line := range b.Lines {
		if i >= 128 {
			break
		}
		out.Lines++
		if i == 0 {
			out.First = line.At
		}
		out.Last = line.At
	words:
		for _, word := range strings.Fields(strings.ToLower(line.Text)) {
			switch word {
			case "failed", "error", "timeout", "unavailable":
				out.Marked++
				break words
			}
		}
	}
	return out, nil
}
