package api

// Catalog fields are managed by space administrators, independently of
// device capabilities, wire values, project bindings and authorization.
type CatalogField struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []string `json:"options"`
}
type CatalogSchema struct {
	Revision int64          `json:"revision"`
	Fields   []CatalogField `json:"fields"`
}
type CatalogDefine struct {
	Revision int64        `json:"revision"`
	Field    CatalogField `json:"field"`
}
type CatalogValue struct {
	Field string `json:"field"`
	Value string `json:"value"`
}
type CatalogProfile struct {
	ID       string         `json:"id"`
	Revision int64          `json:"revision"`
	Values   []CatalogValue `json:"values"`
	Editable bool           `json:"editable"`
}
type CatalogTarget struct {
	ID              string `json:"id"`
	Revision        int64  `json:"revision"`
	ProfileRevision int64  `json:"profileRevision"`
}
type CatalogEdit struct {
	SchemaRevision int64           `json:"schemaRevision"`
	Targets        []CatalogTarget `json:"targets"`
	Patch          []CatalogValue  `json:"patch"`
}
type CatalogDelta struct {
	RequiresConfirmation bool           `json:"requiresConfirmation"`
	ID                   string         `json:"id"`
	Name                 string         `json:"name"`
	Before               []CatalogValue `json:"before"`
	After                []CatalogValue `json:"after"`
}
type CatalogReview struct {
	Change CatalogEdit `json:"change"`
	Proof  Proof       `json:"proof,omitempty"`
}
type CatalogApply struct {
	Change CatalogEdit `json:"change"`
	Token  string      `json:"token"`
}
