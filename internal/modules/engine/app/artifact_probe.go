package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type inputProbe struct {
	service *Service
	ctx     context.Context
	tx      *sql.Tx
	actor   access.Subject
	graph   api.GraphRef
	plan    api.GraphPlan
	source  contract.ArtifactSource
}

func editablePort(p api.GraphPort) bool {
	return p.Setting == nil && (len(p.Overrides) == 0 || slices.Contains(p.Overrides, "MANUAL"))
}

func (x inputProbe) match(entry api.GraphNode, port api.GraphPort, values []api.GraphValue) []string {
	if port.Kind != "artifact" || !editablePort(port) || port.Product != nil && *port.Product != x.source.Item.Product {
		return nil
	}
	reachable := map[string]bool{entry.ID: true}
	nodes := map[string]api.GraphNode{}
	for _, n := range x.plan.Draft.Nodes {
		nodes[n.ID] = n
	}
	var uses []string
	for _, id := range x.plan.Order {
		if !reachable[id] {
			continue
		}
		for _, e := range x.plan.Draft.Edges {
			if e.From == id {
				reachable[e.To] = true
			}
		}
		n := nodes[id]
		if n.Type == "engine.end" {
			continue
		}
		for _, i := range n.Inputs {
			if i.From != entry.ID || i.Port != port.Name {
				continue
			}
			key := ""
			switch n.Type {
			case "delivery.deploy":
				key = "artifact"
			case "delivery.shell":
				if x.source.Item.Product.Kind != "directory" || slices.ContainsFunc(n.Inputs, func(v api.GraphInput) bool { return v.Name == "repository" }) {
					return nil
				}
				key = "workspace"
			case "containers.build", "containers.dockerfile":
				key = "artifact"
			default:
				return nil
			}
			if i.Name != key || n.Version != 1 || !x.authorized(entry, n, port, values) {
				return nil
			}
			uses = append(uses, n.Type)
		}
	}
	return uses
}

// Only a direct entry reference or a fixed value can identify the consumer.
// An unknown previous step output must not be guessed. During discovery, a
// manual target without a default is offered only when at least one current
// choice passes the same authorization as the step itself.
func (x inputProbe) authorized(entry, n api.GraphNode, port api.GraphPort, values []api.GraphValue) bool {
	adapter := x.service.handlers[versionKey{n.Type, n.Version}]
	if adapter == nil {
		return false
	}
	t := contract.Task{Actor: x.actor, Run: api.GraphRun{GraphID: x.graph.ID, Version: x.graph.Version, Entry: entry.ID, Source: "MANUAL"},
		Step: n.ID, Ports: entry.Parameters, Environment: entry.Environment, RetryExit75: n.RetryExit75, BuildArgs: n.BuildArgs, Uses: outputUses(x.plan.Draft, n.ID)}
	pending := -1
	var options []string
	for _, i := range n.Inputs {
		v := api.GraphValue{Name: i.Name}
		selectable := false
		switch {
		case i.Value != nil:
			v.Value = *i.Value
		case i.From != entry.ID:
			return false
		case i.Port == port.Name:
			v.Value = x.source.Item.ID
		case values != nil:
			for _, field := range values {
				if field.Name == i.Port {
					v.Value = field.Value
					break
				}
			}
		default:
			for _, p := range entry.Parameters {
				if p.Name == i.Port {
					if p.Default != nil {
						v.Value = *p.Default
					}
					selectable = p.Kind == "text" && editablePort(p)
					break
				}
			}
		}
		if n.Type == "delivery.deploy" && i.Name == "target" || n.Type == "delivery.shell" && i.Name == "profile" {
			options = x.source.Targets
			if i.Name == "profile" {
				options = x.source.Profiles
			}
			if v.Value == "" && selectable {
				pending = len(t.Inputs)
			} else if !slices.Contains(options, v.Value) {
				return false
			}
		}
		t.Inputs = append(t.Inputs, v)
	}
	if pending < 0 {
		return adapter.Authorize(x.ctx, x.tx, Operation{Task: t}) == nil
	}
	for _, pin := range options {
		t.Inputs[pending].Value = pin
		if adapter.Authorize(x.ctx, x.tx, Operation{Task: t}) == nil {
			return true
		}
	}
	return false
}
