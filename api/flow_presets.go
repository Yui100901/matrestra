package api

// A saved preset is a project-owned snapshot, never an executable graph.
type FlowPresetRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
}

type FlowPresetInfo struct {
	FlowPresetRef
	Name         string `json:"name"`
	Description  string `json:"description"`
	SourceID     string `json:"sourceId"`
	Entries      int    `json:"entries"`
	Dependencies int    `json:"dependencies"`
	Writable     bool   `json:"writable"`
}

type FlowPreset struct {
	FlowPresetInfo
	Draft GraphDraft `json:"draft"`
	Rules []RuleSpec `json:"rules"`
}

type SaveFlowPreset struct {
	FlowPresetRef
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Source      *GraphTemplatePoint `json:"source,omitempty"`
	Entries     []string            `json:"entries,omitempty"`
	Rules       []RuleRef           `json:"rules,omitempty"`
	RequestID   string              `json:"requestId,omitempty"`
}

type FlowPresetRules struct {
	Preset FlowPresetRef `json:"preset"`
	Target GraphRef      `json:"target"`
}
