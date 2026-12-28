package domain

import "github.com/Yui100901/matrestra/api"

// An environment file must never be attached to an automatic entry.
func ValidEnvironmentSources(n api.GraphNode) bool {
	// Empty sources deliberately pause a copied entry without losing its
	// fixed references. A caller may re-enable it only for manual starts.
	return len(n.Environment) == 0 || len(n.Environment) <= 40 && n.Type == "engine.start" && n.Sources != nil &&
		(len(n.Sources) == 0 || len(n.Sources) == 1 && n.Sources[0] == "MANUAL")
}
