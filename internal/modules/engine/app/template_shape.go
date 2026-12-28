package app

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

// A sketch retains private source keys only for the duration of a transaction.
// Its public entry is a list of ordinal roles, never a projection of a node.
type templateSketch struct {
	info   api.GraphTemplateEntry
	graph  api.GraphDraft
	slots  []*templateSlot
	byRole map[[2]string]*templateSlot
	builds map[string]*templateSlot
	params map[string]api.GraphPort
	used   map[string]string
	ids    map[string]string
}

type templateSlot struct {
	field     api.GraphTemplateField
	request   contract.TemplateRequest
	parent    *templateSlot
	port      string
	uses      [][2]int
	value     string
	parameter string
	source    contract.TemplateResource
	target    contract.TemplateResource
}

func (t *templateSketch) issue(step int, text string) {
	if len(t.info.Issues) < 10 {
		if step > 0 {
			text = fmt.Sprintf("步骤 %d · %s", step, text)
		}
		if !slices.Contains(t.info.Issues, text) {
			t.info.Issues = append(t.info.Issues, text)
		}
	}
}

func (t *templateSketch) slot(step int, kind, role, ref string) *templateSlot {
	key := [2]string{kind, role}
	if prev := t.byRole[key]; prev != nil {
		return prev
	}
	s := &templateSlot{
		field:   api.GraphTemplateField{Key: fmt.Sprintf("p%d", len(t.slots)+1), Kind: kind, Step: step},
		request: contract.TemplateRequest{Kind: kind, Ref: ref, Source: true},
	}
	t.slots = append(t.slots, s)
	t.byRole[key] = s
	return s
}

func supportedTemplateNode(n api.GraphNode) (string, string) {
	title := map[string]string{
		"engine.start": "开始", "engine.wait": "等待", "engine.end": "结束", "engine.parallel": "并行", "engine.join": "汇合",
		"delivery.shell": "构建", "delivery.deploy": "部署",
	}[n.Type]
	if title == "" {
		switch n.Type {
		case "engine.call":
			return "调用子流", "子流依赖原项目的发布版本与调用规则，请在目标项目重新添加。"
		case "containers.compose", "containers.build", "containers.dockerfile", "containers.deploy":
			return "容器步骤", "镜像、清单和容器主机无法直接迁移，请在目标项目重新配置容器预设。"
		default:
			return "其他步骤", "该步骤包含无法可靠替换的参数或操作，请在目标项目重新配置。"
		}
	}
	if n.Version != 1 || n.Repeat > 1 || n.Continue || n.RetryExit75 {
		return title, "仅支持第一版单次步骤。请移除重试、重复或失败后继续策略，再在目标项目核对。"
	}
	// Fail closed when a newer module adds environment files, sealed resources
	// or other node state. Never copy an unknown field or silently drop it.
	known := api.GraphNode{ID: n.ID, Type: n.Type, Version: n.Version, Label: n.Label, X: n.X, Y: n.Y, Sources: n.Sources,
		Parameters: n.Parameters, Inputs: n.Inputs, Outputs: n.Outputs, Repeat: n.Repeat, Continue: n.Continue, RetryExit75: n.RetryExit75}
	if !reflect.DeepEqual(known, n) {
		return title, "包含环境文件或尚不支持的绑定。请在来源预设移除，再在目标项目重新添加。"
	}
	for _, v := range n.Parameters {
		if v.Kind == "credential" {
			return title, "凭据不可跨项目复用。请从来源预设移除，追加后在目标项目单独绑定。"
		}
	}
	for _, v := range n.Inputs {
		if v.Name == "credential" {
			return title, "构建凭据不可跨项目复用。请移除该输入，再在目标项目绑定凭据。"
		}
	}
	return title, ""
}

// Isolate a complete entry. An input, join or edge crossing the boundary
// would silently change its behavior, so reject it rather than trimming it.
func selectTemplate(d api.GraphDraft, entry string) (api.GraphDraft, bool) {
	return selectTemplateEntries(d, []string{entry})
}

func selectTemplateEntries(d api.GraphDraft, entries []string) (api.GraphDraft, bool) {
	nodes := map[string]api.GraphNode{}
	next := map[string][]string{}
	for _, n := range d.Nodes {
		if _, seen := nodes[n.ID]; seen || n.ID == "" {
			return api.GraphDraft{}, false
		}
		nodes[n.ID] = n
	}
	for _, e := range d.Edges {
		next[e.From] = append(next[e.From], e.To)
	}
	order := slices.Clone(entries)
	included := map[string]bool{}
	for _, id := range entries {
		if included[id] || nodes[id].Type != "engine.start" {
			return api.GraphDraft{}, false
		}
		included[id] = true
	}
	for i := 0; i < len(order); i++ {
		for _, id := range next[order[i]] {
			if !included[id] {
				included[id] = true
				order = append(order, id)
			}
		}
	}
	var out api.GraphDraft
	for _, id := range order {
		n, ok := nodes[id]
		if !ok {
			return api.GraphDraft{}, false
		}
		for _, v := range n.Inputs {
			if v.From != "" && !included[v.From] {
				return api.GraphDraft{}, false
			}
		}
		out.Nodes = append(out.Nodes, n)
	}
	for _, e := range d.Edges {
		if included[e.From] != included[e.To] {
			return api.GraphDraft{}, false
		}
		if included[e.From] {
			out.Edges = append(out.Edges, e)
		}
	}
	return out, true
}

func newSketch(registry *domain.Registry, source, target api.GraphRecord, index int, entry string) *templateSketch {
	t := &templateSketch{info: api.GraphTemplateEntry{Index: index, Steps: []string{}, Fields: []api.GraphTemplateField{}, Issues: []string{}},
		byRole: map[[2]string]*templateSlot{}, builds: map[string]*templateSlot{}, params: map[string]api.GraphPort{},
		used: map[string]string{}, ids: map[string]string{}}
	d, ok := selectTemplate(source.Draft, entry)
	if !ok {
		t.issue(0, "入口与其他入口共享节点、引用外部输入或存在断线，请先另存为独立预设。")
		return t
	}
	if len(d.Nodes)+len(target.Draft.Nodes) > 256 || len(d.Edges)+len(target.Draft.Edges) > 1024 {
		t.issue(0, "追加后将超过画布上限，请选用较小的入口或目标草稿。")
		return t
	}
	byID := map[string]api.GraphNode{}
	for i, n := range d.Nodes {
		name, problem := supportedTemplateNode(n)
		t.info.Steps = append(t.info.Steps, name)
		if problem != "" {
			t.issue(i+1, problem)
		}
		byID[n.ID] = n
	}
	if len(t.info.Issues) > 0 {
		return t
	}
	plan, issues := registry.Compile(d)
	if len(issues) > 0 {
		for _, issue := range issues {
			step := slices.IndexFunc(d.Nodes, func(n api.GraphNode) bool { return n.ID == issue.Node }) + 1
			t.issue(step, "来源入口未通过预检，请在来源项目核对连线、输入和步骤版本。")
		}
		return t
	}
	// Reserve dangling references as well. A pre-existing unfinished draft must
	// never acquire a connection to the newly appended entry by coincidence.
	occupied := map[string]bool{}
	for _, graph := range []api.GraphDraft{source.Draft, target.Draft} {
		for _, n := range graph.Nodes {
			occupied[n.ID] = true
			for _, in := range n.Inputs {
				occupied[in.From] = true
			}
		}
		for _, e := range graph.Edges {
			occupied[e.From] = true
			occupied[e.To] = true
		}
	}
	offset := 0
	for _, n := range target.Draft.Nodes {
		offset = max(offset, n.Y+180)
	}
	depth := map[string]int{}
	lanes := map[int]int{}
	t.info.Steps = nil
	serial := 0
	for i, key := range plan.Order {
		n := byID[key]
		title, _ := supportedTemplateNode(n)
		t.info.Steps = append(t.info.Steps, title)
		var id string
		for id == "" || occupied[id] {
			serial++
			id = "copy_" + strconv.FormatInt(target.Revision, 10) + "_" + strconv.Itoa(serial)
		}
		occupied[id] = true
		t.ids[key] = id
		for _, e := range d.Edges {
			if e.To == key {
				depth[key] = max(depth[key], depth[e.From]+1)
			}
		}
		col := depth[key]
		fresh := api.GraphNode{ID: id, Type: n.Type, Version: 1, Sources: []string{}, X: col * 245, Y: offset + lanes[col]*135}
		lanes[col]++
		if fresh.Y > 100000 {
			t.issue(i+1, "目标画布下方空间不足，请先整理画布。")
		}
		t.graph.Nodes = append(t.graph.Nodes, fresh)
		t.node(i, n)
	}
	for _, e := range d.Edges {
		if e.When != "" && e.When != "partial" {
			t.issue(0, "存在不可移植的连线条件。")
			continue
		}
		t.graph.Edges = append(t.graph.Edges, api.GraphEdge{From: t.ids[e.From], To: t.ids[e.To], When: e.When})
	}
	for _, p := range byID[entry].Parameters {
		if p.Setting == nil && t.used[p.Name] == "" {
			t.issue(1, "存在未绑定到受支持资源的入口参数，请先移除自由参数及默认值。")
		}
	}
	return t
}
