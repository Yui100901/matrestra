package draft

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

func role(n api.GraphNode) string {
	for _, in := range n.Inputs {
		if n.Type == "delivery.deploy" && in.Name == "artifact" || n.Type == "engine.wait" && in.Name == "seconds" {
			return n.Type + "." + in.Port
		}
	}
	return n.Type
}

// Compare by function, not layout or arbitrary node names. Check the entire
// edge and binding multiset, so an extra path, dropped join or substituted
// artifact cannot hide behind a matching count of steps.
func signature(d api.GraphDraft) ([]string, bool) {
	names := map[string]string{}
	roles := map[string]bool{}
	var parts []string
	for _, n := range d.Nodes {
		r := role(n)
		if names[n.ID] != "" || roles[r] || n.Continue || n.Repeat != 0 || len(n.Outputs) != 0 {
			return nil, false
		}
		if n.Type == "engine.start" {
			if !slices.Equal(n.Sources, []string{"MANUAL"}) || n.ID != "start" {
				return nil, false
			}
		} else if len(n.Sources) > 0 {
			return nil, false
		}
		names[n.ID] = r
		roles[r] = true
		parts = append(parts, fmt.Sprintf("node %s %d", r, n.Version))
		for _, p := range n.Parameters {
			if p.Default != nil || p.Setting != nil || len(p.Options) > 0 || len(p.Overrides) > 0 || p.Limit != 0 {
				return nil, false
			}
			parts = append(parts, fmt.Sprintf("port %s %s %s %t", r, p.Name, p.Kind, p.Required))
		}
	}
	for _, n := range d.Nodes {
		for _, in := range n.Inputs {
			if in.Value != nil || names[in.From] == "" {
				return nil, false
			}
			parts = append(parts, strings.Join([]string{"input", names[n.ID], in.Name, names[in.From], in.Port}, " "))
		}
	}
	for _, e := range d.Edges {
		if names[e.From] == "" || names[e.To] == "" || e.When != "" {
			return nil, false
		}
		parts = append(parts, "edge "+names[e.From]+" "+names[e.To])
	}
	slices.Sort(parts)
	return parts, true
}

// Review runs after the host's formal compiler. An installed step contract
// is necessary but not sufficient to establish that the user asked for it.
func Review(v Intent, d api.GraphDraft, compiled api.GraphPreview) api.AssistantDraft {
	out := api.AssistantDraft{Draft: d, Inputs: []string{}, Targets: slices.Clone(v.Targets), Branches: []string{}, Flows: []string{}, Grants: []api.AssistantGrant{}, Issues: append([]api.GraphIssue{}, compiled.Issues...)}
	found := map[string]bool{}
	types := map[string]string{}
	for _, n := range d.Nodes {
		types[n.ID] = n.Type
		switch n.Type {
		case "delivery.shell":
			found["build"] = true
		case "delivery.deploy":
			found["deploy"] = true
		case "engine.wait":
			found["wait"] = true
		case "engine.parallel":
			found["parallel"] = true
		}
		for _, p := range n.Parameters {
			out.Inputs = append(out.Inputs, n.ID+"."+p.Name+" · "+p.Kind)
		}
		for _, in := range n.Inputs {
			binding := in.From + "." + in.Port + " → " + n.ID + "." + in.Name
			if in.Name == "target" {
				out.Targets = append(out.Targets, binding)
			}
			if n.Type == "delivery.deploy" && in.Name == "artifact" {
				switch in.Port {
				case "artifact":
					found["primary"] = true
				case "secondary":
					found["secondary"] = true
				}
				out.Flows = append(out.Flows, binding)
			}
		}
	}
	for _, e := range d.Edges {
		if types[e.From] == "engine.parallel" || types[e.To] == "engine.join" {
			out.Branches = append(out.Branches, e.From+" → "+e.To)
		}
	}
	out.Requirements, out.Problems = v.Checklist(found)
	expected, _ := signature(Template(v))
	actual, ok := signature(d)
	if !ok || !slices.Equal(expected, actual) {
		out.Problems = append(out.Problems, "入口、步骤版本、连线或输入绑定偏离已核对的要求")
	}
	if compiled.Plan != nil {
		out.Digest = compiled.Plan.Digest
	}
	out.Valid = len(out.Problems) == 0 && len(out.Issues) == 0 && out.Digest != ""
	return out
}
