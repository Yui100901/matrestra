package api

// Proof is supplied only to a dedicated reauthentication endpoint.
type Proof struct {
	Code     string `json:"code,omitempty"`
	Password string `json:"password"`
}
type Ticket struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
}
type CancelTicket struct {
	Token string `json:"token"`
}
