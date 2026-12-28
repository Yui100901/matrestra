package contract

import "github.com/Yui100901/matrestra/api"

// TemplateRequest is an in-process object check. Only the host's project and
// delivery adapters can resolve a binding. Never forward these inputs as API
// responses. In particular, Ref can be an existing private resource identifier.
type TemplateRequest struct {
	Project   string
	Source    bool
	Options   bool
	Kind      string
	Ref       string
	Variables []api.GraphPort
}

type TemplateProduct struct {
	Name string
	Kind string
}

type TemplateResource struct {
	Description string
	Stamp       string
	Products    map[string]TemplateProduct
	Variables   []api.GraphPort
	ProductKind string
	Machine     string
	Options     []api.GraphTemplateOption
}
