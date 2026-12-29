package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (x *templateSession) variables(t *templateSketch, entry string) {
	for _, n := range x.source.Draft.Nodes {
		if n.ID != entry {
			continue
		}
		for _, p := range n.Parameters {
			if p.Setting == nil {
				continue
			}
			if x.service.ResolveSetting == nil {
				t.issue(1, "变量模块不可用。")
				return
			}
			v, err := x.service.ResolveSetting(x.ctx, x.tx, x.actor, *p.Setting)
			if err != nil || v.SettingRef != *p.Setting || v.Name != p.Name || v.Kind != p.Kind || v.ProjectID != x.source.ProjectID {
				t.issue(1, "来源变量不可见、已改名或不属于来源项目，请改用同名项目变量。")
				continue
			}
			kind, role := "settings", "project"
			if v.SetID != "" {
				kind, role = "variables", v.SetID
			} else if v.Environment != "" {
				role = "environment:" + v.Environment
			}
			s := t.slot(1, kind, role, role)
			s.request.Variables = append(s.request.Variables, api.GraphPort{Name: v.Name, Kind: v.Kind, Required: p.Required, Setting: p.Setting})
			s.field.Count = len(s.request.Variables)
		}
	}
}

func (x *templateSession) resource(q contract.TemplateRequest) (contract.TemplateResource, error) {
	if x.provider == nil {
		return contract.TemplateResource{}, access.ErrDenied
	}
	if x.checked != nil && q.Source && q.Project == x.source.ProjectID && len(q.Variables) == 0 {
		key := [2]string{q.Kind, q.Ref}
		if v, ok := x.checked[key]; ok {
			return v, nil
		}
		v, err := x.provider.TemplateResource(x.ctx, x.tx, x.actor, q)
		if err == nil {
			x.checked[key] = v
		}
		return v, err
	}
	return x.provider.TemplateResource(x.ctx, x.tx, x.actor, q)
}

func (x *templateSession) sketch(index int, entry string) *templateSketch {
	t := newSketch(x.registry, x.source, x.target, index, entry)
	if len(t.info.Issues) > 0 {
		return t
	}
	x.variables(t, entry)
	products := map[[2]string]*templateSlot{}
	var slots []*templateSlot
	for _, slot := range t.slots {
		f := &slot.field
		switch f.Kind {
		case "product":
			p, ok := slot.parent.source.Products[slot.port]
			if !ok || p.Kind != "file" && p.Kind != "directory" || f.ProductKind != "" && f.ProductKind != p.Kind {
				t.issue(f.Step, "无法确定来源产物类型。请在来源入口固定构建配置并核对具名产物。")
				continue
			}
			f.ProductKind = p.Kind
			// References through an alias and a named port can designate the
			// same original product. Rebind all occurrences in one operation.
			key := [2]string{f.Parent, p.Name}
			if prior := products[key]; prior != nil {
				prior.uses = append(prior.uses, slot.uses...)
				continue
			}
			products[key] = slot
		case "seconds":
		default:
			slot.request.Project = x.source.ProjectID
			v, err := x.resource(slot.request)
			if err != nil {
				t.issue(f.Step, "来源"+templateLabels[f.Kind]+"不可用、已变更或无权使用，请在来源项目重新核对。")
				continue
			}
			slot.source = v
			if f.Kind == "artifact" || f.Kind == "workspace" {
				f.ProductKind = v.ProductKind
				if f.Kind == "workspace" {
					f.ProductKind = "directory"
				}
			}
		}
		slots = append(slots, slot)
		t.info.Fields = append(t.info.Fields, *f)
	}
	t.slots = slots
	if len(t.info.Issues) > 0 {
		t.info.Fields = []api.GraphTemplateField{}
	}
	return t
}

func (slot *templateSlot) forTarget(project, value string) contract.TemplateRequest {
	q := slot.request
	q.Source, q.Project, q.Ref = false, project, value
	q.Variables = slices.Clone(q.Variables)
	for i := range q.Variables {
		q.Variables[i].Setting = nil
	}
	return q
}

func (x *templateSession) options(t *templateSketch) {
	if len(t.info.Issues) != 0 {
		return
	}
	for i, slot := range t.slots {
		f := &t.info.Fields[i]
		if f.Kind != "variables" && f.Kind != "settings" {
			continue
		}
		q := slot.forTarget(x.target.ProjectID, "")
		q.Options = true
		v, err := x.resource(q)
		if err != nil || len(v.Options) == 0 {
			t.issue(f.Step, "在目标项目找不到可用的同名同类型"+templateLabels[f.Kind]+"，请检查变量范围与权限。")
			continue
		}
		f.Options = v.Options
	}
	if len(t.info.Issues) > 0 {
		t.info.Fields = []api.GraphTemplateField{}
	}
}

func (x *templateSession) rebind(t *templateSketch, in []api.GraphTemplateBinding, out *api.GraphTemplatePreview) error {
	if len(in) != len(t.slots) {
		return access.ErrInvalid
	}
	values := map[string]string{}
	for _, v := range in {
		if values[v.Key] != "" || v.Value == "" || len(v.Value) > 256 || len(v.Key) > 16 {
			return access.ErrInvalid
		}
		values[v.Key] = v.Value
	}
	products := map[[2]string]bool{}
	physical := map[string]bool{}
	for _, slot := range t.slots {
		f := slot.field
		value := values[f.Key]
		if value == "" {
			return access.ErrInvalid
		}
		slot.value = value
		var description string
		switch f.Kind {
		case "seconds":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 86400 || strconv.Itoa(n) != value {
				t.issue(f.Step, "等待时间须为 1 到 86400 之间的整数秒。")
				continue
			}
			description = "等待 " + value + " 秒"
		case "product":
			product, ok := slot.parent.target.Products[value]
			name, named := api.PortProduct(value)
			if !ok || !named || name != product.Name || product.Kind != f.ProductKind {
				t.issue(f.Step, "请选择新构建配置实际提供的同类型具名产物。")
				continue
			}
			key := [2]string{f.Parent, name}
			if products[key] {
				t.issue(f.Step, "两个不同的产物不能合并为同一个输出。")
				continue
			}
			products[key] = true
			for _, pos := range slot.uses {
				t.graph.Nodes[pos[0]].Inputs[pos[1]].Port = value
			}
			description = "构建产物 " + name
		default:
			q := slot.forTarget(x.target.ProjectID, value)
			v, err := x.resource(q)
			if err != nil {
				text := "目标" + templateLabels[f.Kind] + "不可用、已变更或无权使用，请重新选择。"
				if f.Kind == "variables" || f.Kind == "settings" {
					text = "请核对目标变量范围和权限。范围内要有全部同名、同类型的有效变量。"
				}
				t.issue(f.Step, text)
				continue
			}
			if f.ProductKind != "" && v.ProductKind != f.ProductKind {
				t.issue(f.Step, "目标原件与来源要求的文件或目录类型不一致。")
				continue
			}
			if f.Kind == "target" {
				if v.Machine == "" || physical[v.Machine] {
					t.issue(f.Step, "不同部署实例不能指向同一台机器的同一目录。")
					continue
				}
				physical[v.Machine] = true
			}
			if f.Kind == "variables" || f.Kind == "settings" {
				if len(v.Variables) != len(q.Variables) {
					return access.ErrConflict
				}
				for i, next := range v.Variables {
					if next.Name != q.Variables[i].Name || next.Kind != q.Variables[i].Kind || next.Setting == nil || next.Setting.ID == slot.request.Variables[i].Setting.ID {
						return access.ErrConflict
					}
					t.graph.Nodes[0].Parameters = append(t.graph.Nodes[0].Parameters, next)
				}
			}
			slot.target = v
			description = v.Description
		}
		out.Changes = append(out.Changes, fmt.Sprintf("步骤 %d · %s", f.Step, description))
	}
	return nil
}
