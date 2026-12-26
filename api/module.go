package api

// ModuleCheck describes a local prerequisite only. Addresses, paths,
// credentials and adapter errors are never part of the response.
type ModuleCheck struct {
	Code  string `json:"code"`
	Ready bool   `json:"ready"`
	Count *int   `json:"count,omitempty"`
}

type ModuleStatus struct {
	ID       string        `json:"id"`
	State    string        `json:"state"`
	Revision int64         `json:"revision"`
	Requires []string      `json:"requires"`
	Ports    []string      `json:"ports"`
	Settings []string      `json:"settings"`
	Checks   []ModuleCheck `json:"checks,omitempty"`
}
type ModuleImpact struct {
	ModuleStatus
	Enable      bool     `json:"enable"`
	BlockedBy   []string `json:"blockedBy"`
	Outstanding int      `json:"outstanding"`
	Waiting     int      `json:"waiting"`
	Token       string   `json:"token,omitempty"`
	ExpiresAt   int64    `json:"expiresAt,omitempty"`
}

type ModulePreview struct {
	Enable *bool `json:"enable"`
}
type ModuleConfirm struct {
	Token string `json:"token"`
}
type ModuleState struct {
	State string `json:"state"`
}
