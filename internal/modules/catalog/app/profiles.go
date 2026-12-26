package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func loadProfiles(ctx context.Context, tx *sql.Tx, space string, items []api.Resource, edit access.Filter) ([]api.CatalogProfile, error) {
	out := make([]api.CatalogProfile, len(items))
	if len(items) == 0 {
		return out, nil
	}
	positions := make(map[string]int, len(items))
	for i, item := range items {
		positions[item.ID] = i
		out[i] = api.CatalogProfile{ID: item.ID, Values: []api.CatalogValue{}, Editable: edit != nil && !item.Historical && !item.Retired && edit(item.Scope)}
	}
	// Fixed, indexed batches over this authorized page. Unused parameters
	// are NULL, which cannot select another resource id.
	for chunk := range slices.Chunk(items, 16) {
		args := make([]any, 17)
		args[0] = space
		for i, item := range chunk {
			args[i+1] = item.ID
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,revision,properties FROM catalog_profiles
 WHERE space_id=? AND id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, data string
			var revision int64
			if err := rows.Scan(&id, &revision, &data); err != nil {
				rows.Close()
				return nil, err
			}
			item := &out[positions[id]]
			item.Revision = revision
			if err := json.Unmarshal([]byte(data), &item.Values); err != nil {
				rows.Close()
				return nil, err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) profiles(ctx context.Context, tx *sql.Tx, space string, page *api.CatalogPage, export bool) error {
	d, err := schema(ctx, tx, space)
	if err != nil {
		return err
	}
	page.Schema = &d
	if !export {
		canRead, err := s.ScopeFilter(ctx, tx, "catalog.docs")
		if err == nil {
			for _, item := range page.Items {
				if !item.Historical && !item.Retired && canRead(item.Scope) {
					page.DocumentTargets = append(page.DocumentTargets, item.ID)
				}
			}
		} else if !errors.Is(err, access.ErrDenied) {
			return err
		}
	}
	if len(d.Fields) == 0 {
		return nil
	}
	var edit access.Filter
	if !export {
		edit, err = s.ScopeFilter(ctx, tx, "catalog.edit")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
	}
	page.Profiles, err = loadProfiles(ctx, tx, space, page.Items, edit)
	return err
}

type reviewedEdit struct {
	Change api.CatalogEdit
	Deltas []api.CatalogDelta
}

func (s *Service) inspectEdit(ctx context.Context, tx *sql.Tx, a access.Subject, in api.CatalogEdit) (reviewedEdit, error) {
	var out reviewedEdit
	if len(in.Targets) < 1 || len(in.Targets) > 50 {
		return out, access.ErrInvalid
	}
	read, err := s.ScopeFilter(ctx, tx, "catalog.read")
	if err != nil {
		return out, err
	}
	edit, err := s.ScopeFilter(ctx, tx, "catalog.edit")
	if err != nil {
		return out, err
	}
	d, err := schema(ctx, tx, a.Space)
	if err != nil {
		return out, err
	}
	if d.Revision != in.SchemaRevision {
		return out, access.ErrConflict
	}
	patch, err := values(d.Fields, in.Patch, true)
	if err != nil {
		return out, err
	}
	ids := make([]string, len(in.Targets))
	seen := map[string]bool{}
	for i, t := range in.Targets {
		if !valid(t.ID) || seen[t.ID] || t.Revision <= 0 || t.ProfileRevision < 0 {
			return out, access.ErrInvalid
		}
		seen[t.ID] = true
		ids[i] = t.ID
	}
	visible, err := Summaries(ctx, tx, a.Space, ids, func(sc api.Scope) bool { return read(sc) && edit(sc) })
	if err != nil {
		return out, err
	}
	if len(visible) != len(ids) || s.Bus.Gate == nil {
		return out, access.ErrDenied
	}
	items := make([]api.Resource, len(ids))
	for i, t := range in.Targets {
		v := visible[t.ID]
		if err = s.Bus.Gate(ctx, tx, v.Owner); err != nil {
			return out, err
		}
		if v.Revision != t.Revision {
			return out, access.ErrConflict
		}
		items[i] = v
	}
	prior, err := loadProfiles(ctx, tx, a.Space, items, nil)
	if err != nil {
		return out, err
	}
	out.Change = in
	for i, p := range prior {
		if p.Revision != in.Targets[i].ProfileRevision {
			return reviewedEdit{}, access.ErrConflict
		}
		delta := api.CatalogDelta{ID: p.ID, Name: items[i].Name, Before: p.Values, After: mergeFields(d, p.Values, patch)}
		// Compare normalized values. Clearing an absent field and writing
		// an equivalent number do not overwrite existing information.
		for _, old := range p.Values {
			if value, set := patch[old.Field]; set && value != old.Value {
				delta.RequiresConfirmation = true
				break
			}
		}
		out.Deltas = append(out.Deltas, delta)
	}
	return out, nil
}

func (s *Service) Preview(ctx context.Context, in api.CatalogEdit) ([]api.CatalogDelta, error) {
	var out reviewedEdit
	err := s.Run(ctx, "catalog.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.inspectEdit(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out.Deltas, nil
}

func (s *Service) pendingEdit(ctx context.Context, tx *sql.Tx, a access.Subject, change api.CatalogEdit) (reviewedEdit, error) {
	plan, err := s.inspectEdit(ctx, tx, a, change)
	if err == nil && !slices.ContainsFunc(plan.Deltas, func(d api.CatalogDelta) bool { return !slices.Equal(d.Before, d.After) }) {
		return reviewedEdit{}, access.ErrConflict
	}
	return plan, err
}

func (s *Service) Review(ctx context.Context, in api.CatalogReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "catalog.batch", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.pendingEdit(ctx, tx, a, in.Change)
	})
}

func (s *Service) Apply(ctx context.Context, in api.CatalogApply) ([]api.CatalogDelta, error) {
	var out []api.CatalogDelta
	err := s.Run(ctx, "catalog.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		plan, err := s.pendingEdit(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if in.Token != "" || slices.ContainsFunc(plan.Deltas, func(d api.CatalogDelta) bool { return d.RequiresConfirmation }) {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "catalog.batch", plan); err != nil {
				return err
			}
		}
		cause := rand.Text()
		for i, v := range plan.Deltas {
			if slices.Equal(v.Before, v.After) {
				continue
			}
			data, err := json.Marshal(v.After)
			if err != nil {
				return err
			}
			revision := in.Change.Targets[i].ProfileRevision + 1
			if _, err = tx.ExecContext(ctx, `INSERT INTO catalog_profiles(space_id,id,revision,properties) VALUES(?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET properties=excluded.properties,revision=excluded.revision`, a.Space, v.ID, revision, string(data)); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE catalog_entries SET updated_at=? WHERE space_id=? AND id=?", s.Bus.Now().UnixMilli(), a.Space, v.ID); err != nil {
				return err
			}
			trace := a.Trace(v.ID)
			trace.Cause = cause
			if err = s.Bus.Audit(ctx, tx, trace, "catalog.edit", "ok"); err != nil {
				return err
			}
		}
		out = plan.Deltas
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
