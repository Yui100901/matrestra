package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The project is looked up from the stored graph, never from an entry
// parameter or the client-provided layer. Unassigned graphs cannot use it.
func (s *Service) checkEnvironment(ctx context.Context, tx *sql.Tx, a access.Subject, id string, d api.GraphDraft, entry, source string) error {
	if err := s.checkBuildArguments(ctx, tx, a, id, d, entry); err != nil {
		return err
	}
	var project string
	for _, n := range d.Nodes {
		if len(n.Environment) == 0 || entry != "" && entry != n.ID {
			continue
		}
		if !domain.ValidEnvironmentSources(n) {
			return access.ErrInvalid
		}
		if source != "" && source != "MANUAL" || s.CheckEnvironmentSources == nil {
			return access.ErrDenied
		}
		if project == "" {
			err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, id).Scan(&project)
			if err != nil {
				return checked(err)
			}
			if project == "" {
				return access.ErrDenied
			}
		}
		if err := s.CheckEnvironmentSources(ctx, tx, a, project, n.Environment); err != nil {
			return err
		}
	}
	return nil
}
