package api

type Recipient struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Revision    int64  `json:"revision"`
}

// VaultChange contains metadata only. Secret input is restricted to the
// dedicated reauthentication and apply endpoints, never the impact API.
type VaultChange struct {
	Action      string `json:"action"`
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Name        string `json:"name"`
	Purpose     string `json:"purpose"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
	MemberID    string `json:"memberId"`
	ReferenceID string `json:"referenceId"`
}
type VaultReview struct {
	Change VaultChange `json:"change"`
	Value  string      `json:"value"`
	Proof  Proof       `json:"proof,omitempty"`
}
type VaultApply struct {
	Change VaultChange `json:"change"`
	Value  string      `json:"value"`
	Token  string      `json:"token"`
}
type Credential struct {
	// ReferenceCount is a management-list projection only. It counts
	// non-withdrawn assignments on this version, including paused credentials.
	ReferenceCount int    `json:"referenceCount,omitempty"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Purpose        string `json:"purpose"`
	Version        int64  `json:"version"`
	Revision       int64  `json:"revision"`
	State          string `json:"state"`
}
type VaultUse struct {
	ReferenceID string `json:"referenceId"`
	Purpose     string `json:"purpose"`
	Version     int64  `json:"version"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
}
type VaultReference struct {
	VaultUse
	CredentialName string `json:"credentialName,omitempty"`
	CredentialID   string `json:"credentialId"`
	MemberID       string `json:"memberId"`
	State          string `json:"state"`
}
type VaultVersion struct {
	Version   int64 `json:"version"`
	CreatedAt int64 `json:"createdAt"`
}
type VaultImpact struct {
	Credential Credential       `json:"credential"`
	Consumers  []VaultReference `json:"consumers"`
	Versions   []VaultVersion   `json:"versions"`
}
