package api

// ControlTarget intentionally has no free-form arguments, remote address,
// script, file, output binding, credential, rule or actor selector.
type ControlTarget struct {
	Tool     string `json:"tool"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Option   string `json:"option"`
}

type ControlPolicy struct {
	Target         ControlTarget `json:"target"`
	MemberID       string        `json:"memberId"`
	MemberRevision int64         `json:"memberRevision"`
	Revision       int64         `json:"revision"`
	Enabled        bool          `json:"enabled"`
}

type ControlPolicyReview struct {
	Policy ControlPolicy `json:"policy"`
	Proof  Proof         `json:"proof,omitempty"`
}

type ControlPolicyApply struct {
	Policy ControlPolicy `json:"policy"`
	Token  string        `json:"token"`
}

// ControlImpact is a redacted, server-resolved preview. Only revision
// numbers cross the boundary for a binding or credential.
type ControlImpact struct {
	Name              string `json:"name"`
	Published         int64  `json:"published"`
	Steps             int    `json:"steps"`
	Binding           int64  `json:"binding"`
	CredentialVersion int64  `json:"credentialVersion"`
}

type ControlGrant struct {
	Policy ControlPolicy `json:"policy"`
	Impact ControlImpact `json:"impact"`
	Active bool          `json:"active"`
}

type ControlDecisionImpact struct {
	Record        ControlRecord `json:"record"`
	RequiresProof bool          `json:"requiresProof"`
}

type AssistantControls struct {
	Tools   []AssistantTool `json:"tools"`
	Members []Recipient     `json:"members"`
	Grants  []ControlGrant  `json:"grants"`
}

type ControlRequest struct {
	Policy ControlPolicy `json:"policy"`
	Key    string        `json:"key"`
}

type ControlRecord struct {
	ID         string        `json:"id"`
	Revision   int64         `json:"revision"`
	Policy     ControlPolicy `json:"policy"`
	Impact     ControlImpact `json:"impact"`
	CreatedAt  int64         `json:"createdAt"`
	ExpiresAt  int64         `json:"expiresAt"`
	UpdatedAt  int64         `json:"updatedAt"`
	Reviewer   string        `json:"reviewer"`
	State      string        `json:"state"`
	RunID      string        `json:"runId"`
	Result     string        `json:"result"`
	CanReview  bool          `json:"canReview"`
	CanApprove bool          `json:"canApprove"`
	Own        bool          `json:"own"`
}

type ControlQuery struct {
	ID     string `json:"id,omitempty"`
	Before int64  `json:"before"`
}

type ControlHistory struct {
	Items []ControlRecord `json:"items"`
	Next  int64           `json:"next"`
}

type ControlRef struct {
	ID string `json:"id"`
}
