package device

import "time"

const (
	HeartbeatInterval = 60 * time.Second
	SeatLifetime      = 120 * time.Second
)

// Binding identifies one installation's commercial admission. Generation in
// the outer envelope always belongs to the authenticated device session.
type Binding struct {
	SoftwareRef
	BindingID         string `json:"bindingId"`
	BindingGeneration int64  `json:"bindingGeneration"`
}

func (a Activated) Binding(ref SoftwareRef) Binding {
	return Binding{SoftwareRef: ref, BindingID: a.BindingID, BindingGeneration: a.Generation}
}

type Heartbeat struct {
	Binding
	Grace bool `json:"grace"`
}

type Feature struct {
	Key        string `json:"key"`
	Capability int64  `json:"capability"`
}

type Lease struct {
	Binding
	StartedAt    int64     `json:"startedAt"`
	RefreshedAt  int64     `json:"refreshedAt"`
	ExpiresAt    int64     `json:"expiresAt"`
	LicenseUntil int64     `json:"licenseUntil"`
	GraceUntil   int64     `json:"graceUntil"`
	Local        []Feature `json:"local"`
}

type Authorization struct {
	Binding
	Feature Feature `json:"feature"`
}
