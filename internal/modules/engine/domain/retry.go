package domain

import (
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// Only an explicit member of this entry's published batch can be retried.
// A later batch may have been skipped. Never infer targets from a live
// server group, sibling run, different entry, or default parameter.
func (x *Execution) BatchDeploy(plan api.GraphPlan, entry, id string) (Dispatch, []string) {
	from := map[string]bool{entry: true}
	for _, k := range plan.Order {
		if !from[k] {
			continue
		}
		for _, e := range plan.Draft.Edges {
			if e.From == k {
				from[e.To] = true
			}
		}
	}
	resolve := func(n string) (Dispatch, string, string) {
		d, err := x.Dispatch(plan, n)
		if err != nil || !from[n] || d.Node.Type != "delivery.deploy" || d.Node.Version != 1 || d.Step.Provider != "delivery" ||
			d.Node.Repeat > 1 || d.Step.Recovery != "query" {
			return Dispatch{}, "", ""
		}
		var target, artifact string
		for _, v := range d.Node.Inputs {
			if v.Name == "target" && v.Value != nil {
				target = *v.Value
			}
		}
		for _, v := range d.Inputs {
			if v.Name == "artifact" {
				artifact = v.Value
			}
		}
		return d, target, artifact
	}
	d, target, artifact := resolve(id)
	if target == "" || artifact == "" || d.Iteration != 1 {
		return Dispatch{}, nil
	}
	targetID, _, _ := strings.Cut(target, "@")
	var peers []string
	for _, n := range plan.Draft.Nodes {
		if n.ID == id || n.Type != "delivery.deploy" {
			continue
		}
		_, other, file := resolve(n.ID)
		otherID, _, _ := strings.Cut(other, "@")
		if otherID != "" && otherID != targetID && file == artifact {
			peers = append(peers, other)
		}
	}
	return d, peers
}

// Retain only the resolved entry and the direct input needed to reconstruct
// this node from the immutable plan. No other executable node is pending.
func (x *Execution) SingleDeploy(entry string, d Dispatch, ref api.DeployRetryRef) (Execution, error) {
	start := x.Step(entry)
	if start == nil || start.Status != "success" || d.Node.Type != "delivery.deploy" || d.Iteration != 1 {
		return Execution{}, ErrInput
	}
	next := Execution{RetryOf: &ref, Steps: []api.RunStep{
		{Node: entry, Status: "success", Iteration: 1, Outputs: slices.Clone(start.Outputs)},
		{Node: d.Node.ID, Status: "running", Iteration: 1},
	}}
	for _, v := range d.Node.Inputs {
		if v.Value != nil || v.From == entry {
			continue
		}
		up := x.Step(v.From)
		if v.Name != "artifact" || up == nil || v.From == d.Node.ID {
			return Execution{}, ErrInput
		}
		for _, out := range up.Outputs {
			if out.Name == v.Port {
				next.Steps = append(next.Steps, api.RunStep{Node: up.Node, Status: "skipped", Outputs: []api.GraphValue{out}})
				break
			}
		}
	}
	return next, nil
}
