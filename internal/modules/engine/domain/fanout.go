package domain

import (
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// FanoutDrafts describes one manual build and independent child graphs.
// UPSTREAM is an allowed input channel, never an installed rule.
func FanoutDrafts(v api.FanoutSpec) (api.FanoutPreview, bool) {
	var out api.FanoutPreview
	if v.ProjectID == "" || v.Profile == "" || len(v.Routes) < 2 || len(v.Routes) > 6 || (!v.Repository && v.LockID != "") {
		return out, false
	}
	names, targets := map[string]bool{}, map[string]bool{}
	uniqueName := func(name string) bool {
		key := strings.ToLower(name)
		if name == "" || strings.TrimSpace(name) != name || !Text(name, 100) || names[key] {
			return false
		}
		names[key] = true
		return true
	}
	if !uniqueName(v.Name) {
		return out, false
	}
	start := fanoutNode("start", "engine.start", "仅构建", 0, 0)
	start.Sources = []string{"MANUAL"}
	build := fanoutNode("build", "delivery.shell", "构建并登记产物", 1, 0)
	build.Inputs = []api.GraphInput{{Name: "profile", Value: &v.Profile}}
	if v.Repository {
		p := api.GraphPort{Name: "repository", Kind: "repository", Label: "仓库锁定版本", Required: true}
		if v.LockID != "" {
			p.Default = &v.LockID
		}
		start.Parameters = []api.GraphPort{p}
		build.Inputs = append(build.Inputs, api.GraphInput{Name: "repository", From: start.ID, Port: p.Name})
	}
	end := fanoutNode("end", "engine.end", "可分发产物", 2, 0)
	products := map[string]api.BuildProduct{}
	for _, route := range v.Routes {
		if !uniqueName(route.Name) || len(route.Targets) == 0 || len(route.Targets) > 254 || route.Batch < 1 || route.Batch > len(route.Targets) {
			return api.FanoutPreview{}, false
		}
		for _, target := range route.Targets {
			if target == "" || targets[target] {
				return api.FanoutPreview{}, false
			}
			targets[target] = true
		}
		name := route.Product.Name
		output := api.ProductPort(name)
		if p, ok := products[name]; ok {
			if p != route.Product {
				return api.FanoutPreview{}, false
			}
		} else {
			products[name] = route.Product
			end.Outputs = append(end.Outputs, api.GraphPort{Name: output, Kind: "artifact", Label: name, Required: true})
			end.Inputs = append(end.Inputs, api.GraphInput{Name: output, From: build.ID, Port: output})
		}
		d := fanoutDeploy(route)
		if len(d.Nodes) > 256 || !SafePort(d.Nodes[0].Parameters[0]) {
			return api.FanoutPreview{}, false
		}
		out.Deploy = append(out.Deploy, d)
	}
	if len(products) < 2 {
		return api.FanoutPreview{}, false
	}
	out.Build = api.GraphDraft{Nodes: []api.GraphNode{start, build, end}, Edges: []api.GraphEdge{{From: start.ID, To: build.ID}, {From: build.ID, To: end.ID}}}
	return out, true
}

func fanoutNode(id, kind, label string, column, row int) api.GraphNode {
	return api.GraphNode{ID: id, Type: kind, Label: label, Version: 1, X: column * 245, Y: row * 146, Sources: []string{}}
}

func fanoutDeploy(r api.FanoutRoute) api.GraphDraft {
	entry := fanoutNode("start", "engine.start", r.Name, 0, 0)
	entry.Sources = []string{"MANUAL", "UPSTREAM"}
	entry.Parameters = []api.GraphPort{{Name: "artifact", Label: r.Product.Name, Kind: "artifact", Required: true, Product: &r.Product}}
	d := api.GraphDraft{Nodes: []api.GraphNode{entry}}
	add := func(n api.GraphNode, from ...string) string {
		d.Nodes = append(d.Nodes, n)
		for _, f := range from {
			d.Edges = append(d.Edges, api.GraphEdge{From: f, To: n.ID})
		}
		return n.ID
	}
	tail, col := entry.ID, 1
	for offset := 0; offset < len(r.Targets); offset += r.Batch {
		batch := r.Targets[offset:min(offset+r.Batch, len(r.Targets))]
		number := strconv.Itoa(1 + offset/r.Batch)
		label := "第 " + number + " 批"
		if len(batch) > 1 {
			tail = add(fanoutNode("batch"+number, "engine.parallel", label, col, 0), tail)
			col++
		}
		var parents []string
		for j, pin := range batch {
			index := strconv.Itoa(1 + offset + j)
			n := fanoutNode("deploy"+index, "delivery.deploy", label+" · 实例 "+index, col, j)
			n.Inputs = []api.GraphInput{{Name: "artifact", From: entry.ID, Port: "artifact"}, {Name: "target", Value: &pin}}
			parents = append(parents, add(n, tail))
		}
		col++
		tail = parents[0]
		if len(parents) > 1 {
			tail = add(fanoutNode("join"+number, "engine.join", label+"完成", col, 0), parents...)
			col++
		}
	}
	end := fanoutNode("end", "engine.end", "部署完成", col, 0)
	if len(r.Targets) == 1 {
		end.Outputs = []api.GraphPort{{Name: "deployment", Label: "部署记录", Kind: "text", Required: true}}
		end.Inputs = []api.GraphInput{{Name: "deployment", From: tail, Port: "deployment"}}
	}
	add(end, tail)
	return d
}
