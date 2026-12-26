package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type selectedRows struct {
	Dependencies []dependencies
	Source       string
	Rows         []api.NodeImportRow
}

func (s *Service) selected(ctx context.Context, tx *sql.Tx, a access.Subject, in api.NodeSelection, rows []domain.TableRow) (selectedRows, error) {
	var out selectedRows
	if len(in.Lines) == 0 || len(in.Lines) > domain.MaxRows {
		return out, access.ErrInvalid
	}
	wanted := map[int]bool{}
	for _, n := range in.Lines {
		if n <= 1 || wanted[n] {
			return out, access.ErrInvalid
		}
		wanted[n] = true
	}
	plan, err := s.compareRows(ctx, tx, a, rows)
	if err != nil {
		return out, err
	}
	for _, v := range plan {
		if !wanted[v.Line] {
			continue
		}
		if v.Action != "create" && v.Action != "update" {
			return selectedRows{}, access.ErrConflict
		}
		if v.Action == "update" {
			d, err := s.rowDependencies(ctx, tx, a.Space, &v)
			if err != nil {
				return selectedRows{}, err
			}
			out.Dependencies = append(out.Dependencies, d)
		}
		out.Rows = append(out.Rows, v)
	}
	if len(out.Rows) != len(wanted) {
		return selectedRows{}, access.ErrInvalid
	}
	out.Source = in.Table.Source
	return out, nil
}

func (s *Service) ReviewTable(ctx context.Context, in api.NodeImportReview) (api.Ticket, error) {
	rows, err := s.readSheet(ctx, in.Selection.Table)
	if err != nil {
		return api.Ticket{}, err
	}
	return s.Acknowledge(ctx, "nodes.import", "nodes.import", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.selected(ctx, tx, a, in.Selection, rows)
	})
}

func (s *Service) ApplyTable(ctx context.Context, in api.NodeImportApply) (api.NodeImportReport, error) {
	var out api.NodeImportReport
	rows, err := s.readSheet(ctx, in.Selection.Table)
	if err != nil {
		return out, err
	}
	err = s.Run(ctx, "nodes.import_apply", "nodes.import", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		selected, err := s.selected(ctx, tx, a, in.Selection, rows)
		if err != nil {
			return err
		}
		// Only the selected rows can change the decision.
		if in.Token != "" || slices.ContainsFunc(selected.Rows, func(row api.NodeImportRow) bool { return row.Action != "create" }) {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "nodes.import", selected); err != nil {
				return err
			}
		}
		out = api.NodeImportReport{ID: rand.Text(), Source: selected.Source, At: s.Bus.Now().UnixMilli(), Rows: []api.NodeImportRow{}}
		for _, row := range selected.Rows {
			var detail api.NodeDetail
			if row.Action == "create" {
				def, err := definition(ctx, tx, a.Space, api.TypeRef{ID: row.TypeID, Version: row.Version})
				if err != nil {
					return err
				}
				detail = api.NodeDetail{Node: api.Node{ID: rand.Text(), Revision: 1, Name: row.Name, Kind: def.Kind, TypeID: def.ID, Version: def.Version},
					Endpoints: []api.NodeEndpoint{}, Schema: def.Schema}
			} else {
				// Only a rename is permitted. Preserve the complete pinned descriptor and
				// endpoints without ever including them in a table or a confirmation.
				detail, err = Resolve(ctx, tx, a.Space, row.ID)
				if err != nil {
					return err
				}
				detail.Name = row.Name
				detail.Revision++
			}
			if err = s.persist(ctx, tx, a.Space, &detail); err != nil {
				return err
			}
			if row.Key != "" {
				if _, err = tx.ExecContext(ctx, "INSERT INTO node_import_keys(space_id,external_id,node_id) VALUES(?,?,?)", a.Space, row.Key, detail.ID); err != nil {
					return err
				}
			}
			row.ID, row.Revision = detail.ID, detail.Revision
			if _, err = tx.ExecContext(ctx, `INSERT INTO node_import_rows(space_id,member_id,batch,line,source,at,action,node_id,revision)
 VALUES(?,?,?,?,?,?,?,?,?)`, a.Space, a.Member, out.ID, row.Line, out.Source, out.At, row.Action, row.ID, row.Revision); err != nil {
				return err
			}
			trace := a.Trace(row.ID)
			trace.Cause = out.ID
			if err = s.Bus.Audit(ctx, tx, trace, "nodes.import_"+row.Action, "ok"); err != nil {
				return err
			}
			out.Rows = append(out.Rows, row)
		}
		return nil
	})
	if err != nil {
		return api.NodeImportReport{}, err
	}
	return out, nil
}

// Export only the requested live intersection, never privileged endpoints,
// keys, onboarding material, or rows outside the current export scope.
func (s *Service) ExportTable(ctx context.Context, in api.NodeTableExport) ([]api.Node, error) {
	out := []api.Node{}
	if len(in.IDs) < 1 || len(in.IDs) > domain.MaxRows {
		return nil, access.ErrInvalid
	}
	ids := map[string]bool{}
	for _, id := range in.IDs {
		if !externalID.MatchString(id) || ids[id] {
			return nil, access.ErrInvalid
		}
		ids[id] = true
	}
	err := s.Run(ctx, "nodes.import_export", "nodes.import", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		read, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		edit, err := s.ScopeFilter(ctx, tx, "nodes.manage")
		if err != nil {
			return err
		}
		export, err := s.ScopeFilter(ctx, tx, "catalog.export")
		if err != nil {
			return err
		}
		if err = each(ctx, tx, a.Space, func(n api.Node) {
			sc := contract.Scope(n)
			if !ids[n.ID] || !read(sc) || !edit(sc) || !export(sc) {
				return
			}
			out = append(out, n)
		}); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "nodes.import_export", "nodes")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Keep the source and the result of each successful row, not the raw upload.
// Resolve names only from the authorized current node. An import receipt never
// grants read access or restores visibility of a retired node.
func (s *Service) TableHistory(ctx context.Context) ([]api.NodeImportReport, error) {
	out := []api.NodeImportReport{}
	err := s.Run(ctx, "nodes.import_history", "nodes.import", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		read, err := s.optionalScope(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT i.batch,i.source,i.at,i.line,i.action,i.node_id,i.revision,n.name,t.kind
 FROM node_import_rows i JOIN node_instances n ON n.space_id=i.space_id AND n.id=i.node_id AND n.retired=0
 JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 WHERE i.space_id=? AND i.member_id=? ORDER BY i.at DESC,i.batch,i.line LIMIT 2000`, a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var report api.NodeImportReport
			var row api.NodeImportRow
			var kind string
			if err := rows.Scan(&report.ID, &report.Source, &report.At, &row.Line, &row.Action, &row.ID, &row.Revision, &row.Name, &kind); err != nil {
				return err
			}
			if !read(contract.Scope(api.Node{ID: row.ID, Kind: kind})) {
				continue
			}
			if len(out) == 0 || out[len(out)-1].ID != report.ID {
				if len(out) >= 10 {
					break
				}
				out = append(out, report)
			}
			out[len(out)-1].Rows = append(out[len(out)-1].Rows, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
