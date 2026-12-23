package module

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

// Permission identifiers, risks, ownership and license policy are explicit.
// Dependencies must be present in the same role; a cycle is not a duty.
func validatePermissions(d Definition) error {
	seen := map[string]api.Permission{}
	for _, p := range d.Permissions {
		rest, ok := strings.CutPrefix(p.ID, d.ID+".")
		if !ok || !identifier.MatchString(rest) || seen[p.ID].ID != "" || strings.TrimSpace(p.Label) == "" || p.Version <= 0 ||
			!slices.Contains([]string{"normal", "high"}, p.Risk) ||
			!slices.Contains([]string{"space", "object"}, p.Scope) ||
			!slices.Contains([]string{"ordinary", "licensed", "test", "request", "approve", "execute"}, p.Policy) ||
			(p.Scope == "space" && p.Policy != "ordinary") {
			return fmt.Errorf("%s: invalid permission %q", d.ID, p.ID)
		}
		seen[p.ID] = p
	}
	for _, e := range d.Entries {
		if seen[e.Permission].ID == "" || seen[e.Permission].Scope != "space" {
			return fmt.Errorf("%s: undeclared or scoped entry %q", d.ID, e.Permission)
		}
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if done[id] {
			return nil
		}
		if visiting[id] || seen[id].ID == "" {
			return fmt.Errorf("%s: missing or cyclic permission %s", d.ID, id)
		}
		visiting[id] = true
		deps := map[string]bool{}
		for _, dep := range seen[id].Requires {
			if deps[dep] || seen[id].Scope == "space" && seen[dep].Scope == "object" {
				return fmt.Errorf("%s: invalid dependency %s on %s", d.ID, id, dep)
			}
			deps[dep] = true
			if err := visit(dep); err != nil {
				return err
			}
		}
		done[id] = true
		return nil
	}
	for id := range seen {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}
