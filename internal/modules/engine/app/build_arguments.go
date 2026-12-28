package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

// BuildArguments is shared by graph validation and the live Docker adapter.
// No ambient process variables, credentials or cross-project fallbacks.
func (s *Service) BuildArguments(ctx context.Context, tx *sql.Tx, a access.Subject, project string, args []api.BuildArgument) (map[string]string, error) {
	if project == "" || s.ResolveSetting == nil {
		return nil, access.ErrDenied
	}
	if !domain.ValidBuildArguments(api.GraphNode{Type: "containers.dockerfile", Version: 1, BuildArgs: args}) {
		return nil, access.ErrInvalid
	}
	values := make(map[string]string, len(args))
	for _, arg := range args {
		v, err := s.ResolveSetting(ctx, tx, a, arg.Setting)
		if err != nil {
			return nil, err
		}
		if v.ProjectID != project || v.SetID != arg.SetID || v.SettingRef != arg.Setting || v.Environment != "" ||
			(v.Kind != "text" && v.Kind != "number" && v.Kind != "boolean") || !runtimeenv.Valid(v.Name, v.Value) {
			return nil, access.ErrDenied
		}
		values[arg.Name] = v.Value
	}
	return values, nil
}

// Validate all bindings when saving or publishing. At launch, select only
// the branch of the draft that can be reached from the requested entry.
func (s *Service) checkBuildArguments(ctx context.Context, tx *sql.Tx, a access.Subject, id string, d api.GraphDraft, entry string) error {
	var selected map[string]bool
	var project string
	total := 0
	for _, n := range d.Nodes {
		if len(n.BuildArgs) == 0 {
			continue
		}
		if !domain.ValidBuildArguments(n) {
			return access.ErrInvalid
		}
		total += len(n.BuildArgs)
		if total > 256 {
			return access.ErrLimit
		}
		if entry != "" {
			if selected == nil {
				edges := map[string][]string{}
				for _, e := range d.Edges {
					edges[e.From] = append(edges[e.From], e.To)
				}
				selected = map[string]bool{entry: true}
				todo := []string{entry}
				for len(todo) > 0 {
					parent := todo[0]
					todo = todo[1:]
					for _, next := range edges[parent] {
						if !selected[next] {
							selected[next] = true
							todo = append(todo, next)
						}
					}
				}
			}
			if !selected[n.ID] {
				continue
			}
		}
		if project == "" {
			if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, id).Scan(&project); err != nil {
				return checked(err)
			}
		}
		if _, err := s.BuildArguments(ctx, tx, a, project, n.BuildArgs); err != nil {
			return err
		}
	}
	return nil
}
