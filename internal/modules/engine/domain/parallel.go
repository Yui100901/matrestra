package domain

import (
	"slices"

	"github.com/Yui100901/matrestra/api"
)

type parallelArm struct {
	node string
	edge int
}

// A closed fork has distinct unconditional arms, each exactly one ordinary
// operation with a single exit to the same join. Only this structure can
// guarantee every sibling's outputs at the join. A later bypass still has
// to pass the normal dominator intersection.
func parallelArms(d api.GraphDraft) map[string][]parallelArm {
	if !slices.ContainsFunc(d.Nodes, func(n api.GraphNode) bool { return n.Type == "engine.parallel" }) {
		return nil
	}
	byID := make(map[string]*api.GraphNode, len(d.Nodes))
	incoming := map[string]int{}
	outgoing := map[string][]int{}
	for i, n := range d.Nodes {
		byID[n.ID] = &d.Nodes[i]
	}
	for i, e := range d.Edges {
		incoming[e.To]++
		outgoing[e.From] = append(outgoing[e.From], i)
	}
	closed := map[string][]parallelArm{}
	for _, n := range d.Nodes {
		paths := outgoing[n.ID]
		if n.Type != "engine.parallel" || n.Continue || len(paths) < 2 {
			continue
		}
		arms := make([]parallelArm, 0, len(paths))
		join := ""
		for _, i := range paths {
			e := d.Edges[i]
			a := byID[e.To]
			exit := outgoing[e.To]
			if a == nil || e.When != "" || incoming[e.To] != 1 || len(exit) != 1 || a.Continue || a.Repeat > 1 {
				break
			}
			if slices.Contains([]string{"engine.start", "engine.end", "engine.parallel", "engine.branch", "engine.switch", "engine.join"}, a.Type) {
				break
			}
			edge := d.Edges[exit[0]]
			if join == "" {
				join = edge.To
			}
			if edge.To != join || edge.When != "" {
				break
			}
			arms = append(arms, parallelArm{node: a.ID, edge: exit[0]})
		}
		if len(arms) == len(paths) && byID[join] != nil && byID[join].Type == "engine.join" && incoming[join] == len(arms) {
			closed[join] = arms
		}
	}
	return closed
}

// Execution may resume from a persisted snapshot. If a join was selected,
// confirm that each required arm really supplied its success edge.
func (x *Execution) completedArms(arms []parallelArm) bool {
	for _, arm := range arms {
		p := x.Step(arm.node)
		if p == nil || p.Status != "success" || !slices.Contains(p.Selected, arm.edge) {
			return false
		}
	}
	return true
}
