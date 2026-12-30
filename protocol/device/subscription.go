package device

// Subscription describes a single installation at AsOf. SeatUntil is zero
// if this session has no seat. A snapshot is never a capability grant.
type Subscription struct {
	Binding
	State        string   `json:"state"`
	AsOf         int64    `json:"asOf"`
	ActivatedAt  int64    `json:"activatedAt"`
	ExpiresAt    int64    `json:"expiresAt"`
	BindingLimit int      `json:"bindingLimit"`
	SeatLimit    int      `json:"seatLimit"`
	SeatUntil    int64    `json:"seatUntil"`
	Entitlements []string `json:"entitlements"`
}
