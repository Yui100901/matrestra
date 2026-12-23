package device

// SoftwareRef describes the installed release. These are claims, not
// authority. The service resolves the authenticated node separately.
type SoftwareRef struct {
	InstallationID string `json:"installationId"`
	ReleaseID      string `json:"releaseId"`
}

// Activation uses a stable business identifier across newly signed retries.
type Activation struct {
	SoftwareRef
	Key       string `json:"key"`
	RequestID string `json:"requestId"`
}

type Activated struct {
	BindingID  string `json:"bindingId"`
	Generation int64  `json:"generation"`
	ExpiresAt  int64  `json:"expiresAt"`
}
