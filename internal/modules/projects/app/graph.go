package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CheckGraphProject controls project directory membership, never the right to
// inspect, modify or run a graph. Those permissions stay with the engine.
func (s *Service) CheckGraphProject(ctx context.Context, tx *sql.Tx, a access.Subject, id string, create bool) error {
	if err := s.Bus.Require(ctx, tx, "projects"); err != nil {
		return err
	}
	if err := s.Demand(ctx, tx, "projects.read", contract.Scope(id)); err != nil {
		return err
	}
	if create {
		if err := s.Demand(ctx, tx, "projects.manage", contract.Scope(id)); err != nil {
			return err
		}
	}
	_, err := workspace(ctx, tx, a.Space, id)
	return err
}
