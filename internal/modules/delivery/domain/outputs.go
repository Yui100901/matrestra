package domain

import (
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// Preserve both historical identities across all subsequent revisions.
// A removed name stays reserved. Never transfer its alias to another file.
func OutputAliases(p api.BuildProfile) api.BuildAliases {
	var out api.BuildAliases
	if p.Aliases != nil {
		out = *p.Aliases
	}
	for _, v := range p.Products {
		if out.Artifact == v.Name || out.Secondary == v.Name {
			continue
		}
		if out.Artifact == "" {
			out.Artifact = v.Name
		} else if out.Secondary == "" {
			out.Secondary = v.Name
		}
		if out.Secondary != "" {
			break
		}
	}
	return out
}

// Keep a named output for every product, even ones historically consumed
// through the two positional aliases. An alias has no output when missing.
func OutputPorts(p api.BuildProfile) map[string]string {
	aliases := OutputAliases(p)
	ports := map[string]string{}
	for _, item := range p.Products {
		ports[api.ProductPort(item.Name)] = item.Name
		if aliases.Artifact == item.Name {
			ports["artifact"] = item.Name
		}
		if aliases.Secondary == item.Name {
			ports["secondary"] = item.Name
		}
	}
	return ports
}

func Products(products []api.BuildProduct) bool {
	names := make(map[string]bool, len(products))
	paths := make([]string, 0, len(products))
	for _, p := range products {
		// A root snapshot contains all other paths. Keep the non-overlap
		// invariant and do not relax the relative path validator elsewhere.
		root := p.Path == "." && p.Kind == "directory" && len(products) == 1
		if !Alias(p.Name) || names[p.Name] || (!root && !Relative(p.Path)) || p.Kind != "file" && p.Kind != "directory" {
			return false
		}
		names[p.Name] = true
		paths = append(paths, strings.ToLower(p.Path)+"/")
	}
	// Equal paths and every descendant follow their parent in this order.
	slices.Sort(paths)
	for i := 1; i < len(paths); i++ {
		if strings.HasPrefix(paths[i], paths[i-1]) {
			return false
		}
	}
	return true
}
