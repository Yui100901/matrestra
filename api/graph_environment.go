package api

// GraphEnvironmentSource holds exactly one project-owned, fixed reference.
// A file reference seals verified archive offsets. It contains no file values.
type GraphEnvironmentSource struct {
	Kind      string `json:"kind"`
	SetID     string `json:"setId,omitempty"`
	Revision  int64  `json:"revision,omitempty"`
	LockID    string `json:"lockId,omitempty"`
	Alias     string `json:"alias,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Path      string `json:"path,omitempty"`
	Reference string `json:"reference,omitempty"`
}

type GraphEnvironmentQuery struct {
	ProjectID   string                   `json:"projectId"`
	Environment string                   `json:"environment,omitempty"`
	Sources     []GraphEnvironmentSource `json:"sources"`
	Parameters  []GraphPort              `json:"parameters,omitempty"`
}

// Layers are returned in resolution order. Only key names leave the resolver.
type GraphEnvironmentLayer struct {
	Kind string   `json:"kind"`
	Keys []string `json:"keys"`
}

type GraphEnvironmentPreview struct {
	Sources []GraphEnvironmentSource `json:"sources"`
	Layers  []GraphEnvironmentLayer  `json:"layers"`
}
