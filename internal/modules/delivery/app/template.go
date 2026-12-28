package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// TemplateResource performs local checks only. A profile carries its build
// server and a service instance carries its deployment server. Neither host
// may be selected independently of the target project's verified binding.
func (s *Service) TemplateResource(ctx context.Context, tx *sql.Tx, a access.Subject, q contract.TemplateRequest) (contract.TemplateResource, error) {
	var out contract.TemplateResource
	permission, ok := map[string]string{
		"profile": "delivery.build", "repository": "delivery.checkout", "target": "delivery.artifacts",
		"artifact": "delivery.artifacts", "workspace": "delivery.artifacts",
	}[q.Kind]
	if !ok || q.Project == "" {
		return out, access.ErrInvalid
	}
	project, err := s.authorize(ctx, tx, a, q.Project, permission)
	if err != nil {
		return out, err
	}
	out.Stamp = fmt.Sprint(project.Revision)
	if q.Ref == "" && q.Source {
		// Runtime selection without a default carries no old object to check.
		return out, nil
	}
	stamp := func(v any) {
		data, _ := json.Marshal(v)
		out.Stamp += fmt.Sprintf(".%x", sha256.Sum256(data))
	}
	switch q.Kind {
	case "profile":
		id, rev, ok := domain.Version(q.Ref)
		if !ok {
			return out, access.ErrInvalid
		}
		v, err := currentProfile(ctx, tx, a.Space, id)
		p := v.Definition
		if err != nil || p.ProjectID != q.Project || p.Revision != rev {
			return out, access.ErrConflict
		}
		machine, err := s.builder(ctx, tx, a, p.Machine)
		if err != nil {
			return out, err
		}
		if machine.Binding != v.Binding {
			return out, access.ErrConflict
		}
		stamp(machine)
		out.Description = fmt.Sprintf("构建配置 %s · 修订 %d · 构建机 %s · 环境 %s", p.Name, rev, p.Machine.Target, p.Machine.Environment)
		out.Products = map[string]contract.TemplateProduct{}
		index := map[string]string{}
		for _, product := range p.Products {
			index[product.Name] = product.Kind
		}
		for port, name := range domain.OutputPorts(p) {
			out.Products[port] = contract.TemplateProduct{Name: name, Kind: index[name]}
		}
	case "target":
		id, rev, ok := domain.Version(q.Ref)
		if !ok {
			return out, access.ErrInvalid
		}
		v, machine, err := s.VerifiedTarget(ctx, tx, a, q.Project, id, rev, api.GraphRef{})
		if err != nil {
			return out, err
		}
		point, stage := "delivery.deploy", "测试"
		if v.Stage == "production" {
			point, stage = "delivery.execute", "生产"
		}
		if _, err = s.authorize(ctx, tx, a, q.Project, point); err != nil {
			return out, err
		}
		stamp(machine)
		out.Description = fmt.Sprintf("%s服务 %s（%s） · 修订 %d · 环境 %s · 服务器 %s · %s", stage, v.Name, v.Service, rev, v.Machine.Environment, v.Machine.Target, v.Path)
		out.Machine = domain.Physical(v)
	case "repository":
		lock, err := s.workspace(ctx, tx, a, q.Project, q.Ref)
		if err != nil {
			return out, err
		}
		var commits []string
		for _, pin := range lock.Meta.Pins {
			commits = append(commits, pin.Alias+" · "+pin.Commit)
		}
		if len(commits) == 0 {
			return out, access.ErrConflict
		}
		stamp(lock.Meta)
		out.Description = "仓库锁定版本 " + strings.Join(commits, "，")
	case "artifact", "workspace":
		artifact, err := s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: q.Project, ID: q.Ref})
		if err != nil {
			return out, err
		}
		m := artifact.Meta
		if q.Kind == "workspace" && m.Product.Kind != "directory" {
			return out, access.ErrConflict
		}
		stamp(m)
		out.ProductKind = m.Product.Kind
		out.Description = fmt.Sprintf("原件 %s · %s · %s", m.Product.Name, m.ID, m.Digest)
	}
	return out, nil
}
