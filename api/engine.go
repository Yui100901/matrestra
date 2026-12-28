package api

// A literal is present even for "", "0" and "false". Its port determines
// how it is decoded. Credential ports carry opaque references only.
type GraphInput struct {
	Name  string  `json:"name"`
	Value *string `json:"value,omitempty"`
	From  string  `json:"from,omitempty"`
	Port  string  `json:"port,omitempty"`
}

type GraphPort struct {
	Product   *BuildProduct `json:"product,omitempty"`
	Name      string        `json:"name"`
	Kind      string        `json:"kind"`
	Label     string        `json:"label"`
	Required  bool          `json:"required"`
	Default   *string       `json:"default,omitempty"`
	Options   []string      `json:"options,omitempty"`
	Limit     int           `json:"limit,omitempty"`
	Overrides []string      `json:"overrides,omitempty"`
	Setting   *SettingRef   `json:"setting,omitempty"`
}

type StepSpec struct {
	Provider    string      `json:"provider"`
	Type        string      `json:"type"`
	Version     int64       `json:"version"`
	Title       string      `json:"title"`
	Inputs      []GraphPort `json:"inputs"`
	Outputs     []GraphPort `json:"outputs"`
	Permissions []string    `json:"permissions"`
	Timeout     int64       `json:"timeout"`
	Recovery    string      `json:"recovery"`
}

type GraphNode struct {
	BuildArgs   []BuildArgument          `json:"buildArgs,omitempty"`
	ID          string                   `json:"id"`
	Type        string                   `json:"type"`
	Version     int64                    `json:"version"`
	Label       string                   `json:"label,omitempty"`
	X           int                      `json:"x"`
	Y           int                      `json:"y"`
	Sources     []string                 `json:"sources"`
	Parameters  []GraphPort              `json:"parameters,omitempty"`
	Environment []GraphEnvironmentSource `json:"environment,omitempty"`
	Inputs      []GraphInput             `json:"inputs,omitempty"`
	// Output declarations belong to end nodes, with matching input names.
	Outputs     []GraphPort `json:"outputs,omitempty"`
	Repeat      int         `json:"repeat,omitempty"`
	Continue    bool        `json:"continue,omitempty"`
	RetryExit75 bool        `json:"retryExit75,omitempty"`
}

type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	When string `json:"when,omitempty"`
}

type GraphDraft struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

type GraphIssue struct {
	Node   string `json:"node"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type GraphPlan struct {
	Draft  GraphDraft `json:"draft"`
	Steps  []StepSpec `json:"steps"`
	Order  []string   `json:"order"`
	Digest string     `json:"digest"`
}
