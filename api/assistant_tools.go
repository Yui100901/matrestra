package api

type AssistantTool struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Risk       string `json:"risk"`
	Permission string `json:"permission"`
	Source     string `json:"source"`
	Recovery   string `json:"recovery"`
	Version    int64  `json:"version"`
}

type AssistantPolicy struct {
	Tool           string `json:"tool"`
	MemberID       string `json:"memberId"`
	MemberRevision int64  `json:"memberRevision"`
	GraphID        string `json:"graphId"`
	Revision       int64  `json:"revision"`
	Enabled        bool   `json:"enabled"`
}

type AssistantTools struct {
	Installed []AssistantTool   `json:"installed"`
	Policies  []AssistantPolicy `json:"policies"`
	Members   []Recipient       `json:"members"`
}
type AssistantPolicyReview struct {
	Policy         AssistantPolicy `json:"policy"`
	TargetRevision int64           `json:"targetRevision"`
	Proof          Proof           `json:"proof,omitempty"`
}
type AssistantPolicyApply struct {
	Policy         AssistantPolicy `json:"policy"`
	TargetRevision int64           `json:"targetRevision"`
	Token          string          `json:"token"`
}
