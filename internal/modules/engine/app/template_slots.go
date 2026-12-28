package app

import (
	"fmt"
	"slices"

	"github.com/Yui100901/matrestra/api"
)

var templateLabels = map[string]string{
	"profile": "构建配置", "target": "服务实例", "repository": "锁定提交", "workspace": "历史工作目录", "artifact": "历史产物",
	"product": "构建产物", "seconds": "等待秒数", "variables": "变量集合", "settings": "项目变量",
}

// Rebuild every field that can contain free text. Parameter names, labels,
// output aliases and object defaults may all contain source identifiers.
func (t *templateSketch) node(i int, src api.GraphNode) {
	dst := &t.graph.Nodes[i]
	if src.Type == "engine.start" {
		for _, v := range src.Parameters {
			t.params[v.Name] = v
		}
		return
	}
	if src.Type == "delivery.shell" && slices.ContainsFunc(src.Inputs, func(v api.GraphInput) bool { return v.Name == "workspace" }) &&
		slices.ContainsFunc(src.Inputs, func(v api.GraphInput) bool { return v.Name == "repository" }) {
		t.issue(i+1, "构建同时引用仓库和历史目录，请在来源预设中只保留一种。")
		return
	}
	for j, v := range src.Inputs {
		in := api.GraphInput{Name: v.Name}
		switch src.Type {
		case "engine.end":
			k := slices.IndexFunc(src.Outputs, func(p api.GraphPort) bool { return p.Name == v.Name })
			if k < 0 || v.Value != nil || v.From == "" || t.ids[v.From] == t.graph.Nodes[0].ID {
				t.issue(i+1, "结束节点只支持引用上游构建或部署输出。")
				continue
			}
			out := src.Outputs[k]
			if !slices.Contains([]string{"artifact", "text", "integer"}, out.Kind) || out.Default != nil || out.Setting != nil {
				t.issue(i+1, "结束节点包含无法替换的固定输出或类型。")
				continue
			}
			in.Name = fmt.Sprintf("result_%d", j+1)
			dst.Outputs = append(dst.Outputs, api.GraphPort{Name: in.Name, Label: fmt.Sprintf("结果 %d", j+1), Kind: out.Kind, Required: out.Required})
			t.connect(i, v, &in, out.Kind == "artifact", false)
		case "engine.wait", "delivery.shell", "delivery.deploy":
			if v.From != "" && t.ids[v.From] != t.graph.Nodes[0].ID {
				if v.Name != "artifact" && v.Name != "workspace" {
					t.issue(i+1, "只有构建产物可以从上游步骤引用。")
					continue
				}
				t.connect(i, v, &in, true, v.Name == "workspace")
			} else {
				t.bind(i, src.ID, v, &in)
			}
		default:
			t.issue(i+1, "此节点不支持额外输入。")
			continue
		}
		dst.Inputs = append(dst.Inputs, in)
	}
}

func (t *templateSketch) bind(i int, node string, v api.GraphInput, in *api.GraphInput) {
	kind := v.Name
	switch kind {
	case "profile", "target", "artifact", "repository", "workspace", "seconds":
	default:
		t.issue(i+1, "输入不在可重新绑定的资源范围内。")
		return
	}
	source, role := "", ""
	var param api.GraphPort
	if v.Value != nil {
		source = *v.Value
		role = "pin/" + source
	} else {
		p, ok := t.params[v.Port]
		if !ok || p.Setting != nil || p.Kind == "credential" || t.used[p.Name] != "" && t.used[p.Name] != kind {
			t.issue(i+1, "入口参数跨越多个资源类型或绑定固定变量，请拆分输入。")
			return
		}
		param = p
		role = "port/" + p.Name
		t.used[p.Name] = kind
		if p.Default != nil {
			source = *p.Default
		}
	}
	if kind == "seconds" {
		// Even literal delays are entered anew. A source literal may itself be
		// sensitive and cannot serve as the default on another project.
		source = ""
		if v.Value != nil {
			role = "timer/" + node
		}
	}
	slot := t.slot(i+1, kind, role, source)
	if kind == "profile" {
		t.builds[node] = slot
	}
	// Preserve a restricted parameter as a target-only constant when the
	// source did not allow a manual override. Never broaden its input policy.
	if v.Value != nil || len(param.Overrides) > 0 && !slices.Contains(param.Overrides, "MANUAL") {
		in.Value = &slot.value
		return
	}
	start := &t.graph.Nodes[0]
	if slot.parameter == "" {
		slot.parameter = "resource_" + slot.field.Key
		start.Parameters = append(start.Parameters, api.GraphPort{Name: slot.parameter, Label: templateLabels[kind] + " " + slot.field.Key,
			Kind: param.Kind, Default: &slot.value, Required: true, Overrides: []string{"MANUAL"}})
	}
	in.From, in.Port = start.ID, slot.parameter
}

// Product aliases are owned by the selected build configuration. They are
// rebound separately from the historical artifact and never copied verbatim.
func (t *templateSketch) connect(i int, v api.GraphInput, in *api.GraphInput, product, directory bool) {
	in.From = t.ids[v.From]
	if !product {
		if v.Port != "build" && v.Port != "exit" && v.Port != "deployment" {
			t.issue(i+1, "只允许导出构建标识、退出码、产物或部署记录。")
			return
		}
		in.Port = v.Port
		return
	}
	parent := t.builds[v.From]
	if parent == nil {
		t.issue(i+1, "产物必须由当前入口中的构建步骤提供。")
		return
	}
	slot := t.slot(i+1, "product", parent.field.Key+"/"+v.Port, "")
	slot.parent, slot.port = parent, v.Port
	slot.field.Parent = parent.field.Key
	if directory {
		slot.field.ProductKind = "directory"
	}
	slot.uses = append(slot.uses, [2]int{i, len(t.graph.Nodes[i].Inputs)})
}
