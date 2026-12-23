package api

// All duration changes use positive seconds. The permission is selected by
// the action, never by the sign of a caller-supplied amount.
type LicenseTerms struct {
	DurationSeconds int64    `json:"durationSeconds"`
	BindingLimit    int      `json:"bindingLimit"`
	SeatLimit       int      `json:"seatLimit"`
	Entitlements    []string `json:"entitlements"`
}

type License struct {
	ID          string       `json:"id"`
	ProductID   string       `json:"productId"`
	Revision    int64        `json:"revision"`
	Generation  int64        `json:"generation"`
	State       string       `json:"state"`
	Hint        string       `json:"hint"`
	KeyVersion  int          `json:"keyVersion"`
	IssuedAt    int64        `json:"issuedAt"`
	ChangedAt   int64        `json:"changedAt"`
	ActivatedAt int64        `json:"activatedAt"`
	ExpiresAt   int64        `json:"expiresAt"`
	ArchivedAt  int64        `json:"archivedAt"`
	Terms       LicenseTerms `json:"terms"`
}
type LicenseEvent struct {
	Action          string `json:"action"`
	Subject         string `json:"subject"`
	Revision        int64  `json:"revision"`
	At              int64  `json:"at"`
	ExpiresAt       int64  `json:"expiresAt"`
	DurationSeconds int64  `json:"durationSeconds"`
}
type LicenseRef struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
}
type LicenseQuery struct {
	ProductID string `json:"productId"`
	Archived  bool   `json:"archived"`
	Match     string `json:"match"`
	State     string `json:"state"`
	Offset    int    `json:"offset"`
	Limit     int    `json:"limit"`
}
type LicensePage struct {
	Total int       `json:"total"`
	Items []License `json:"items"`
}
type LicenseDetail struct {
	License License        `json:"license"`
	Events  []LicenseEvent `json:"events"`
}
type LicenseChange struct {
	ID        string        `json:"id"`
	ProductID string        `json:"productId"`
	RequestID string        `json:"requestId"`
	Revision  int64         `json:"revision"`
	Action    string        `json:"action"`
	Count     int           `json:"count,omitempty"`
	Terms     *LicenseTerms `json:"terms,omitempty"`
	Seconds   int64         `json:"seconds,omitempty"`
	Before    int64         `json:"before,omitempty"`
}
type LicenseImpact struct {
	Current         *License `json:"current"`
	Next            *License `json:"next"`
	ProductRevision int64    `json:"productRevision"`
	AsOf            int64    `json:"asOf"`
	Repeated        bool     `json:"repeated"`
}
type LicenseReview struct {
	Change LicenseChange `json:"change"`
	Proof  Proof         `json:"proof"`
}
type ApplyLicense struct {
	Change LicenseChange `json:"change"`
	Token  string        `json:"token"`
}

// IssuedKey appears only in the successful response to original issuance.
type IssuedKey struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}
type LicenseResult struct {
	IDs      []string    `json:"ids"`
	Revision int64       `json:"revision"`
	Repeated bool        `json:"repeated"`
	Keys     []IssuedKey `json:"keys,omitempty"`
}
