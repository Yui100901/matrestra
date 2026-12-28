package domain

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

type compiler struct {
	nodes   map[string]api.GraphNode
	defs    map[string]api.StepSpec
	parents map[string][]string
	next    map[string][]api.GraphEdge
	issues  []api.GraphIssue
}

func (c *compiler) issue(node, field, reason string) {
	if len(c.issues) < 100 {
		c.issues = append(c.issues, api.GraphIssue{Node: node, Field: field, Reason: reason})
	}
}

func (r *Registry) Compile(d api.GraphDraft) (api.GraphPlan, []api.GraphIssue) {
	c := compiler{nodes: map[string]api.GraphNode{}, defs: map[string]api.StepSpec{}, parents: map[string][]string{}, next: map[string][]api.GraphEdge{}}
	if len(d.Nodes) == 0 || len(d.Nodes) > 256 || len(d.Edges) > 1024 {
		c.issue("", "nodes", "需要 1 至 256 个节点，连线最多 1024 条")
		return api.GraphPlan{}, c.issues
	}
	d = clone(d)
	slices.SortFunc(d.Nodes, func(a, b api.GraphNode) int { return cmp.Compare(a.ID, b.ID) })
	// Edge order is observable when dispatching branches. Never rebuild it from a map.
	for _, n := range d.Nodes {
		if _, ok := c.nodes[n.ID]; ok || !name.MatchString(n.ID) {
			c.issue(n.ID, "id", "节点标识无效或重复")
			continue
		}
		c.nodes[n.ID] = n
		def, ok := r.steps[key{n.Type, n.Version}]
		if !ok {
			c.issue(n.ID, "version", "步骤或指定版本不可用，请启用提供模块或更换步骤")
			continue
		}
		c.defs[n.ID] = def
		if !Text(n.Label, 120) || n.X < -100000 || n.X > 100000 || n.Y < -100000 || n.Y > 100000 {
			c.issue(n.ID, "label", "节点名称或位置无效")
		}
		if !ValidBuildArguments(n) {
			c.issue(n.ID, "buildArgs", "Dockerfile 构建参数需要唯一名称和已固定的项目变量")
		}
		if !ValidEnvironmentSources(n) {
			c.issue(n.ID, "environment", "变量来源仅限手动开始节点，最多 40 项")
		}
		if n.Type == "engine.start" {
			if !Sources(n.Sources) {
				c.issue(n.ID, "sources", "请明确声明入口来源，暂停时传空数组")
			}
			if !checkPorts(n.Parameters, true) {
				c.issue(n.ID, "parameters", "参数名、类型、默认值或覆盖来源无效")
			}
		} else if len(n.Sources) != 0 || len(n.Parameters) > 0 {
			c.issue(n.ID, "parameters", "仅开始节点可声明来源和入口参数")
		}
		if n.Type == "engine.end" {
			if !validPorts(n.Outputs) {
				c.issue(n.ID, "outputs", "输出声明无效")
			}
		} else if len(n.Outputs) > 0 {
			c.issue(n.ID, "outputs", "仅结束节点可声明命名输出")
		}
		if n.Repeat < 0 || n.Repeat > 100 || n.Repeat != 0 && slices.Contains([]string{"engine.start", "engine.end", "engine.branch", "engine.switch", "engine.join", "engine.parallel"}, n.Type) {
			c.issue(n.ID, "repeat", "仅操作步骤可重复，次数上限为 100")
		}
		if n.RetryExit75 {
			pinned := slices.ContainsFunc(n.Inputs, func(in api.GraphInput) bool {
				return in.Name == "profile" && in.Value != nil && reference.MatchString(*in.Value)
			})
			secret := slices.ContainsFunc(n.Inputs, func(in api.GraphInput) bool { return in.Name == "credential" })
			if n.Type != "delivery.shell" || n.Version != 1 || def.Recovery != "query" || !pinned || secret || n.Continue || n.Repeat > 1 {
				c.issue(n.ID, "retryExit75", "退出码 75 重试仅限固定版本的 Shell 构建。请移除凭据、重复执行和失败后继续。")
			}
		}
	}
	seen := map[api.GraphEdge]bool{}
	for i, e := range d.Edges {
		_, from := c.nodes[e.From]
		_, to := c.nodes[e.To]
		if !from || !to || seen[e] || e.To == e.From || !Text(e.When, 80) {
			c.issue(e.From, fmt.Sprintf("edges.%d", i), "连线端点无效、重复或自环")
			continue
		}
		seen[e] = true
		c.next[e.From] = append(c.next[e.From], e)
		c.parents[e.To] = append(c.parents[e.To], e.From)
	}
	if len(c.issues) > 0 {
		return api.GraphPlan{}, c.issues
	}
	order := c.topology(d)
	if len(c.issues) > 0 {
		return api.GraphPlan{}, c.issues
	}
	c.inputs(order, parallelArms(d))
	if len(c.issues) > 0 {
		return api.GraphPlan{}, c.issues
	}
	plan := api.GraphPlan{Draft: d, Order: order}
	used := map[key]bool{}
	for _, n := range d.Nodes {
		k := key{n.Type, n.Version}
		if !used[k] {
			plan.Steps = append(plan.Steps, clone(c.defs[n.ID]))
			used[k] = true
		}
	}
	plan.Digest = digest(plan)
	return plan, []api.GraphIssue{}
}

func digest(plan api.GraphPlan) string {
	plan.Digest = ""
	data, _ := json.Marshal(plan)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Check the frozen contract, including permission and recovery metadata.
// An installation with a different definition at the same version fails closed.
func (r *Registry) Available(plan api.GraphPlan) bool {
	if len(plan.Steps) == 0 || plan.Digest != digest(plan) {
		return false
	}
	for _, s := range plan.Steps {
		now, ok := r.steps[key{s.Type, s.Version}]
		if !ok {
			return false
		}
		a, _ := json.Marshal(s)
		b, _ := json.Marshal(now)
		if string(a) != string(b) {
			return false
		}
	}
	return true
}

func (c *compiler) topology(d api.GraphDraft) []string {
	incoming := map[string]int{}
	queue := []string{}
	budget := 0
	for _, n := range d.Nodes {
		id := n.ID
		budget += max(n.Repeat, 1)
		if n.RetryExit75 {
			budget += maxRetries
		}
		incoming[id] = len(c.parents[id])
		if incoming[id] == 0 {
			queue = append(queue, id)
		}
		if (n.Type == "engine.start") != (incoming[id] == 0) {
			c.issue(id, "edges", "只有开始节点可以没有入线，且开始节点不接受入线")
		}
		if (n.Type == "engine.end") != (len(c.next[id]) == 0) {
			c.issue(id, "edges", "每条路径须到达结束节点，结束节点不能有出线")
		}
		labels := map[string]bool{}
		for _, e := range c.next[id] {
			switch n.Type {
			case "engine.branch", "engine.switch":
				if strings.TrimSpace(e.When) == "" || labels[e.When] {
					c.issue(id, "when", "每条分支须有不同的条件")
				}
				labels[e.When] = true
			default:
				if e.When != "" && e.When != "partial" {
					c.issue(id, "when", "普通出线不支持此条件")
				}
			}
		}
		switch n.Type {
		case "engine.branch":
			if len(labels) != 2 || !labels["true"] || !labels["false"] {
				c.issue(id, "when", "条件分支须同时提供 true 和 false")
			}
		case "engine.switch":
			if len(labels) < 2 || !labels["default"] {
				c.issue(id, "when", "多路选择须包含选项和 default 出线")
			}
		case "engine.join":
			if incoming[id] < 2 {
				c.issue(id, "edges", "汇合至少需要两条入线")
			}
		case "engine.parallel":
			if len(c.next[id]) < 2 {
				c.issue(id, "edges", "并行至少需要两条出线")
			}
		}
	}
	if budget > 1024 {
		c.issue("", "repeat", "全图最多执行 1024 次步骤")
	}
	var order []string
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, e := range c.next[id] {
			incoming[e.To]--
			if incoming[e.To] == 0 {
				queue = append(queue, e.To)
			}
		}
	}
	for _, n := range d.Nodes {
		if incoming[n.ID] > 0 {
			c.issue(n.ID, "edges", "存在环路或不可达的节点，请使用有界重复")
		}
	}
	return order
}

// A value can only be read where its producer must have completed.
// Shared tails cannot assume which entry or conditional branch was taken.
func (c *compiler) inputs(order []string, joins map[string][]parallelArm) {
	available := map[string]map[string]bool{}
	for _, id := range order {
		n := c.nodes[id]
		scope := map[string]bool{}
		for i, p := range c.parents[id] {
			if i == 0 {
				scope = maps.Clone(available[p])
				continue
			}
			for k := range scope {
				if !available[p][k] {
					delete(scope, k)
				}
			}
		}
		ports := c.defs[id].Inputs
		if n.Type == "engine.end" {
			ports = n.Outputs
		}
		provided := map[string]bool{}
		for _, in := range n.Inputs {
			field := "inputs." + in.Name
			target, ok := port(ports, in.Name)
			if !ok || provided[in.Name] {
				c.issue(id, field, "输入名未知或重复")
				continue
			}
			provided[in.Name] = true
			if in.Value != nil {
				if in.From != "" || in.Port != "" || !ValidValue(target, *in.Value) {
					c.issue(id, field, "常量类型或取值无效，不得同时引用变量")
				}
				continue
			}
			if !scope[in.From] {
				c.issue(id, field, "引用超出入口或分支作用域")
				continue
			}
			producer := c.nodes[in.From]
			outputs := c.defs[in.From].Outputs
			if producer.Type == "engine.start" {
				outputs = producer.Parameters
			}
			source, ok := port(outputs, in.Port)
			if !ok {
				source, ok = productOutput(c.defs[in.From], in.Port)
			}
			if !ok || source.Kind != target.Kind || source.Limit != target.Limit || (source.Kind == "select" || source.Kind == "multi") && !slices.Equal(source.Options, target.Options) {
				c.issue(id, field, "引用的输出不存在或类型不匹配")
			} else if target.Required && (producer.Continue || producer.Type == "engine.start" && !source.Required && source.Default == nil && source.Setting == nil) {
				c.issue(id, field, "该变量可能缺失，不能用作必填值")
			}
		}
		for _, p := range ports {
			if !provided[p.Name] && p.Default == nil && (p.Required || n.Type == "engine.end") {
				c.issue(id, "inputs."+p.Name, "请填写必填参数或绑定命名输出")
			}
		}
		for _, arm := range joins[id] {
			scope[arm.node] = true
		}
		scope[id] = true
		available[id] = scope
	}
}
func port(ports []api.GraphPort, name string) (api.GraphPort, bool) {
	for _, p := range ports {
		if p.Name == name {
			return p, true
		}
	}
	return api.GraphPort{}, false
}
