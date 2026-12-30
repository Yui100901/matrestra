package contract

// Subscription is a display-only projection for one authenticated
// installation. No administrative identifier, key hint or other holder.
type Subscription struct {
	BindingID                               string
	BindingGeneration                       int64
	State                                   string
	AsOf, ActivatedAt, ExpiresAt, SeatUntil int64
	BindingLimit, SeatLimit                 int
	Entitlements                            []string
}
