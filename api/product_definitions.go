package api

// A definition is a reusable declaration, not a build output. Copying it to
// a graph fixes the name, kind and workspace path in that profile revision.
type ProductDefinition struct {
	ProjectID   string       `json:"projectId"`
	Product     BuildProduct `json:"product"`
	Description string       `json:"description"`
	Revision    int64        `json:"revision"`
	Remove      bool         `json:"remove,omitempty"`
}
type ProductDefinitions struct {
	Items     []ProductDefinition `json:"items"`
	CanManage bool                `json:"canManage"`
}
