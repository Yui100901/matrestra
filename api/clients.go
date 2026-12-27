package api

type ClientRegistration struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	RedirectURI string `json:"redirectUri"`
	MachineID   string `json:"machineId"`
}

type ClientApp struct {
	ID           string             `json:"id"`
	Registration ClientRegistration `json:"registration"`
	Enabled      bool               `json:"enabled"`
	Revision     int64              `json:"revision"`
	HasKey       bool               `json:"hasKey"`
	KeyVersion   int64              `json:"keyVersion"`
	CreatedAt    int64              `json:"createdAt"`
	// List projections count records, not effective access. A scope's runtime
	// state can only be established by rechecking both parties and the binding.
	GrantCount int64 `json:"grantCount,omitempty"`
	Unrevoked  int64 `json:"unrevoked,omitempty"`
}

type ClientOperation struct {
	Key     string      `json:"key"`
	Version int64       `json:"version"`
	Inputs  []FieldSpec `json:"inputs"`
	Outputs []string    `json:"outputs"`
}

type ClientField struct {
	Role  string `json:"role"`
	Field string `json:"field"`
}

type ClientScope struct {
	MemberID        string            `json:"memberId"`
	ProjectID       string            `json:"projectId"`
	InstanceID      string            `json:"instanceId"`
	BindingRevision int64             `json:"bindingRevision"`
	Operations      []ClientOperation `json:"operations"`
	Properties      []ClientField     `json:"properties"`
	Events          []ClientField     `json:"events"`
	StartsAt        int64             `json:"startsAt"`
	ExpiresAt       int64             `json:"expiresAt"`
	RatePerMinute   int64             `json:"ratePerMinute"`
	Quota           int64             `json:"quota"`
	TimeoutSeconds  int64             `json:"timeoutSeconds"`
}

type ClientGrant struct {
	ID        string      `json:"id"`
	AppID     string      `json:"appId"`
	Issuer    string      `json:"issuer"`
	Scope     ClientScope `json:"scope"`
	CreatedAt int64       `json:"createdAt"`
	RevokedAt int64       `json:"revokedAt"`
	Used      int64       `json:"used"`
	State     string      `json:"state"`
}

type ClientQuery struct {
	AppID   string `json:"appId"`
	After   string `json:"after"`
	Keyword string `json:"keyword,omitempty"`
}

type ClientList struct {
	Apps []ClientApp `json:"apps"`
	Next string      `json:"next"`
}

type ClientGrants struct {
	Items []ClientGrant `json:"items"`
	Next  string        `json:"next"`
}

type ClientChange struct {
	Action       string              `json:"action"`
	AppID        string              `json:"appId"`
	Revision     int64               `json:"revision"`
	Registration *ClientRegistration `json:"registration"`
	Scope        *ClientScope        `json:"scope"`
	GrantID      string              `json:"grantId"`
}

type ClientImpact struct {
	AffectedGrantIDs []string     `json:"affectedGrantIds,omitempty"`
	AffectedCodes    int64        `json:"affectedCodes"`
	AffectedConsents int64        `json:"affectedConsents"`
	SessionRevision  string       `json:"sessionRevision,omitempty"`
	AffectedSessions int64        `json:"affectedSessions"`
	Application      ClientApp    `json:"application"`
	Grant            *ClientGrant `json:"grant"`
	AffectedGrants   int64        `json:"affectedGrants"`
}

type ClientReview struct {
	Change ClientChange `json:"change"`
	Proof  Proof        `json:"proof,omitempty"`
}

type ClientApply struct {
	Change ClientChange `json:"change"`
	Token  string       `json:"token"`
}

type ClientResult struct {
	Application ClientApp    `json:"application"`
	Grant       *ClientGrant `json:"grant"`
	Secret      string       `json:"secret"`
}
