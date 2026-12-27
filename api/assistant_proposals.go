package api

// No model-authored tool envelope or graph is accepted at these endpoints.
type AssistantNominate struct {
	Tool   string `json:"tool"`
	TurnID string `json:"turnId"`
}

type AssistantOperation struct {
	ID string `json:"id"`
}

type AssistantDecision struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
}
type AssistantDecisionReview struct {
	Decision AssistantDecision `json:"decision"`
	Proof    Proof             `json:"proof,omitempty"`
}
type AssistantDecisionApply struct {
	Decision AssistantDecision `json:"decision"`
	Token    string            `json:"token"`
}
type AssistantReceipt struct {
	OperationID string `json:"operationId"`
	State       string `json:"state"`
	GraphID     string `json:"graphId"`
	Revision    int64  `json:"revision"`
	At          int64  `json:"at"`
}
type AssistantProposal struct {
	ID             string           `json:"id"`
	TurnID         string           `json:"turnId"`
	Tool           AssistantTool    `json:"tool"`
	Target         GraphSummary     `json:"target"`
	Question       string           `json:"question"`
	MemberID       string           `json:"memberId"`
	ApprovedBy     string           `json:"approvedBy"`
	Revision       int64            `json:"revision"`
	PolicyRevision int64            `json:"policyRevision"`
	CreatedAt      int64            `json:"createdAt"`
	ExpiresAt      int64            `json:"expiresAt"`
	State          string           `json:"state"`
	Actions        []string         `json:"actions"`
	Receipt        AssistantReceipt `json:"receipt"`
}
type AssistantProposalDetail struct {
	Proposal AssistantProposal `json:"proposal"`
	Report   AssistantDraft    `json:"report"`
}
type AssistantProposals struct {
	Items []AssistantProposal `json:"items"`
}
