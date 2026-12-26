package app

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var externalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

// Authorize before decoding an upload, outside the writer transaction.
// The data operations below always recheck the live grants.
func (s *Service) readSheet(ctx context.Context, t api.NodeTable) ([]domain.TableRow, error) {
	if err := s.Run(ctx, "nodes.import_read", "nodes.import", func(ctx context.Context, tx *sql.Tx, _ access.Subject) error {
		return s.Check(ctx, tx, "nodes.types")
	}); err != nil {
		return nil, err
	}
	if !domain.Name(t.Source) {
		return nil, access.ErrInvalid
	}
	rows, err := domain.ReadTable(t.Format, t.Content)
	if err != nil {
		return []domain.TableRow{{Column: "文件", Problem: err.Error()}}, nil
	}
	return rows, nil
}

func (s *Service) PreviewTable(ctx context.Context, t api.NodeTable) ([]api.NodeImportRow, error) {
	rows, err := s.readSheet(ctx, t)
	if err != nil {
		return nil, err
	}
	var result []api.NodeImportRow
	err = s.Run(ctx, "nodes.import_preview", "nodes.import", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		result, err = s.compareRows(ctx, tx, a, rows)
		if err != nil {
			return err
		}
		for i := range result {
			if _, err := s.rowDependencies(ctx, tx, a.Space, &result[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// An imported rename also moves the current revision. Project only the
// effects of that move, never endpoints or other modules' source details.
func (s *Service) rowDependencies(ctx context.Context, tx *sql.Tx, space string, row *api.NodeImportRow) (dependencies, error) {
	if row.Action != "update" {
		return dependencies{}, nil
	}
	d, err := s.dependencies(ctx, tx, space, row.ID)
	row.Referenced = d.Links != "" || d.Grouped
	row.Frozen = d.Frozen != ""
	return d, err
}

func (s *Service) optionalScope(ctx context.Context, tx *sql.Tx, point string) (access.Filter, error) {
	allow, err := s.ScopeFilter(ctx, tx, point)
	if errors.Is(err, access.ErrDenied) {
		return func(api.Scope) bool { return false }, nil
	}
	return allow, err
}

type tableAccess struct {
	read, edit access.Filter
	create     bool
}

func (s *Service) compareRows(ctx context.Context, tx *sql.Tx, a access.Subject, rows []domain.TableRow) ([]api.NodeImportRow, error) {
	if err := s.Check(ctx, tx, "nodes.types"); err != nil {
		return nil, err
	}
	read, err := s.optionalScope(ctx, tx, "nodes.read")
	if err != nil {
		return nil, err
	}
	edit, err := s.optionalScope(ctx, tx, "nodes.manage")
	if err != nil {
		return nil, err
	}
	err = s.Check(ctx, tx, "nodes.create")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return nil, err
	}
	grants := tableAccess{read, edit, err == nil}
	// Reject both sides of an ambiguous pair, independent of row order.
	keys, ids := map[string]int{}, map[string]int{}
	for _, r := range rows {
		keys[r.Cells[0]]++
		ids[r.Cells[1]]++
	}
	out := make([]api.NodeImportRow, 0, len(rows))
	for _, r := range rows {
		switch {
		case r.Problem != "":
		case r.Cells[0] != "" && keys[r.Cells[0]] > 1:
			r.Column, r.Problem = "外部编号", "同一清单中外部编号重复"
		case r.Cells[1] != "" && ids[r.Cells[1]] > 1:
			r.Column, r.Problem = "节点标识", "同一节点只能出现一次"
		}
		row, err := grants.compare(ctx, tx, a.Space, r)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

func positive(v string) (int64, bool) {
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n > 0
}

func (g tableAccess) compare(ctx context.Context, tx *sql.Tx, space string, r domain.TableRow) (api.NodeImportRow, error) {
	fail := func(column, msg string) (api.NodeImportRow, error) {
		return api.NodeImportRow{Line: r.Line, Action: "error", Column: column, Problem: msg}, nil
	}
	if r.Problem != "" {
		return fail(r.Column, r.Problem)
	}
	key, id, revision, name, typeID, version := r.Cells[0], r.Cells[1], r.Cells[2], r.Cells[3], r.Cells[4], r.Cells[5]
	if !domain.Name(name) {
		return fail("节点名称", "请填写有效的节点名称")
	}
	row := api.NodeImportRow{Line: r.Line, Name: name, Key: key, ID: id, TypeID: typeID}
	if id == "" {
		if !g.create {
			return fail("节点标识", "新增需要节点登记权限")
		}
		if !externalID.MatchString(key) {
			return fail("外部编号", "新增请填写 1 至 64 位唯一编号，以字母或数字开头，可含 . _ : -")
		}
		if revision != "" {
			return fail("当前修订", "新增节点请留空修订")
		}
		if typeID == "" {
			return fail("类型标识", "请填写已发布类型的标识")
		}
		n, ok := positive(version)
		if !ok {
			return fail("类型版本", "请填写已发布的版本号")
		}
		if _, err := definition(ctx, tx, space, api.TypeRef{ID: typeID, Version: n}); err != nil {
			if errors.Is(err, access.ErrDenied) {
				return fail("类型标识", "类型或版本不可用，请核对两列")
			}
			return api.NodeImportRow{}, err
		}
		row.Version = n
		var known string
		err := tx.QueryRowContext(ctx, "SELECT node_id FROM node_import_keys WHERE space_id=? AND external_id=?", space, key).Scan(&known)
		if errors.Is(err, sql.ErrNoRows) {
			row.Action = "create"
			return row, nil
		}
		if err != nil {
			return api.NodeImportRow{}, err
		}
		// An external ID is a create-only idempotency key, never an edit right.
		current, err := Resolve(ctx, tx, space, known)
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return api.NodeImportRow{}, err
		}
		if err != nil || !g.read(contract.Scope(current.Node)) || current.TypeID != typeID || current.Version != n || current.Name != name {
			return fail("外部编号", "此编号不可用，改名请使用有权导出的节点标识及修订")
		}
		row.ID, row.Revision, row.Action = current.ID, current.Revision, "skip"
		return row, nil
	}
	if key != "" {
		return fail("外部编号", "修改已有节点请留空外部编号")
	}
	expected, ok := positive(revision)
	if !ok {
		return fail("当前修订", "请填写导出时的节点修订")
	}
	v, err := Resolve(ctx, tx, space, id)
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return api.NodeImportRow{}, err
	}
	if err != nil || !g.read(contract.Scope(v.Node)) || !g.edit(contract.Scope(v.Node)) {
		return fail("节点标识", "目标不可用或缺少维护权限")
	}
	if typeID != "" && typeID != v.TypeID {
		return fail("类型标识", "不能通过表格更换节点类型")
	}
	if version != "" && version != strconv.FormatInt(v.Version, 10) {
		return fail("类型版本", "版本变化请到节点详情单独核对")
	}
	row.TypeID, row.Version, row.Revision, row.Prior = v.TypeID, v.Version, v.Revision, v.Name
	if v.Name == name {
		row.Action = "skip"
		return row, nil
	}
	if expected != v.Revision {
		return fail("当前修订", "节点已被修改，请重新导出和核对")
	}
	row.Action = "update"
	return row, nil
}
