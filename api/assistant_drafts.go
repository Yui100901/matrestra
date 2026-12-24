package api

type AssistantPlan struct {
	Method        string `json:"method"`
	GraphID       string `json:"graphId"`
	GraphRevision int64  `json:"graphRevision"`
}

type AssistantRequirement struct {
	Key      string `json:"key"`
	Rule     string `json:"rule"`
	Observed bool   `json:"observed"`
}

type AssistantGrant struct {
	Permission string `json:"permission"`
	State      string `json:"state"`
}

// This report is a preview. Only the engine owns graph revisions and runs.
type AssistantDraft struct {
	Plan         AssistantPlan          `json:"plan"`
	Draft        GraphDraft             `json:"draft"`
	Requirements []AssistantRequirement `json:"requirements"`
	Inputs       []string               `json:"inputs"`
	Targets      []string               `json:"targets"`
	Branches     []string               `json:"branches"`
	Flows        []string               `json:"flows"`
	Grants       []AssistantGrant       `json:"grants"`
	Problems     []string               `json:"problems"`
	Issues       []GraphIssue           `json:"issues"`
	Digest       string                 `json:"digest"`
	Valid        bool                   `json:"valid"`
}
