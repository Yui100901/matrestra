package api

// Zero values inherit the next wider scope. Full effective settings are
// returned separately so that editing one override doesn't pin the rest.
type DeliveryOptions struct {
	Parallel      int    `json:"parallel"`
	WorkspaceRoot string `json:"workspaceRoot"`
	BuildTimeout  int    `json:"buildTimeout"`
}

type DeliveryRuntimeQuery struct {
	ProjectID string `json:"projectId"`
}

type DeliveryRuntimeChange struct {
	ProjectID       string          `json:"projectId"`
	Revision        int64           `json:"revision"`
	DefaultRevision int64           `json:"defaultRevision"`
	Values          DeliveryOptions `json:"values"`
}

type DeliveryRuntime struct {
	DeliveryRuntimeChange
	Defaults  DeliveryOptions `json:"defaults"`
	Effective DeliveryOptions `json:"effective"`
	Editable  bool            `json:"editable"`
}
