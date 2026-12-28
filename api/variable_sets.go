package api

// A variable set belongs to one project. It can supply fixed graph inputs
// without adding a deployment environment or changing a machine's variables.
type VariableSet struct {
	ID          string `json:"id"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Revision    int64  `json:"revision"`
	Archived    bool   `json:"archived"`
	Count       int    `json:"count"`
}

type VariableSets struct {
	Items    []VariableSet `json:"items"`
	Editable bool          `json:"editable"`
}

type VariableSetChange struct {
	Action      string `json:"action"`
	ProjectID   string `json:"projectId"`
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Name        string `json:"name"`
	Description string `json:"description"`
}
