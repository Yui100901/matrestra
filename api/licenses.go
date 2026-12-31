package api

// Before activation a term is either seconds or calendar months. Activation
// converts the pending months into their actual length in seconds.
type LicenseTerms struct {
	DurationSeconds int64    `json:"durationSeconds"`
	DurationMonths  int64    `json:"durationMonths,omitempty"`
	BindingLimit    int      `json:"bindingLimit"`
	SeatLimit       int      `json:"seatLimit"`
	Entitlements    []string `json:"entitlements"`
}

type License struct {
	// Server-side anniversary for consecutive monthly changes. It is not
	// part of the wire contract and cannot be set by a management client.
	MonthAnchorDay int `json:"-"`
	// Search-only totals exclude ended bindings and stale sessions.
	Bound       int          `json:"bound,omitempty"`
	Occupied    int          `json:"occupied,omitempty"`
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
	// Months requested by issue, renew or shorten, or resolved on first
	// activation. DurationSeconds remains the resulting fixed term.
	DurationMonths int64 `json:"durationMonths,omitempty"`
}
type LicenseRef struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
}

// Before is an exclusive revision cursor. Zero starts with the newest event.
type LicenseHistoryQuery struct {
	LicenseRef
	Before int64  `json:"before"`
	Action string `json:"action"`
	Limit  int    `json:"limit"`
}

type LicenseHistoryPage struct {
	Events []LicenseEvent `json:"events"`
	Next   int64          `json:"next"`
}

type LicenseQuery struct {
	Overview    bool   `json:"overview,omitempty"`
	AllProducts bool   `json:"allProducts,omitempty"`
	ProductID   string `json:"productId"`
	Archived    bool   `json:"archived"`
	Match       string `json:"match"`
	State       string `json:"state"`
	Offset      int    `json:"offset"`
	Limit       int    `json:"limit"`
}
type LicensePage struct {
	Overview *LicenseOccupancy `json:"overview,omitempty"`
	AsOf     int64             `json:"asOf"`
	Total    int               `json:"total"`
	Items    []License         `json:"items"`
}

// LicenseOccupancy spans the authorized result set before pagination.
// A node with multiple active seats counts just once in Nodes.
type LicenseOccupancy struct {
	Nodes    int `json:"nodes"`
	Occupied int `json:"occupied"`
	Bound    int `json:"bound"`
	Full     int `json:"full"`
}
type LicenseLimits struct {
	BindingLimit int `json:"bindingLimit"`
	SeatLimit    int `json:"seatLimit"`
}
type LicenseBinding struct {
	ReactivationRequired bool   `json:"reactivationRequired,omitempty"`
	ID                   string `json:"id"`
	InstallationID       string `json:"installationId"`
	Generation           int64  `json:"generation"`
	BoundAt              int64  `json:"boundAt"`
	Online               bool   `json:"online"`
	SeatSince            int64  `json:"seatSince"`
	LastHeartbeat        int64  `json:"lastHeartbeat"`
	SeatUntil            int64  `json:"seatUntil"`
	GraceUntil           int64  `json:"graceUntil"`
}

// LicenseCutoverReceipt comes from the first issuance event, even after
// later changes have pushed it out of the recent event history. It is
// absent if the original event is unavailable or cannot be reconciled.
type LicenseCutoverReceipt struct {
	IssuedAt        int64 `json:"issuedAt"`
	ExpiresAt       int64 `json:"expiresAt"`
	DurationSeconds int64 `json:"durationSeconds"`
	EarlyMillis     int64 `json:"earlyMillis"`
}

type LicenseDetail struct {
	ActivationMonths int64                  `json:"activationMonths,omitempty"`
	Cutover          *LicenseCutover        `json:"cutover,omitempty"`
	CutoverReceipt   *LicenseCutoverReceipt `json:"cutoverReceipt,omitempty"`
	AsOf             int64                  `json:"asOf"`
	Occupied         int                    `json:"occupied"`
	GraceEnabled     bool                   `json:"graceEnabled"`
	Bindings         []LicenseBinding       `json:"bindings"`
	License          License                `json:"license"`
	Events           []LicenseEvent         `json:"events"`
}

// LicenseCutover records an operator's check of the legacy system. Reference
// is a stable, anonymous inventory ID. Never send an old key or a customer ID.
// All timestamps are Unix milliseconds.
type LicenseCutover struct {
	Reference          string `json:"reference"`
	PreviousState      string `json:"previousState"`
	ExpiresAt          int64  `json:"expiresAt"`
	StoppedAt          int64  `json:"stoppedAt"`
	OfflineUntil       int64  `json:"offlineUntil"`
	RegistrationDenied bool   `json:"registrationDenied"`
	HeartbeatDenied    bool   `json:"heartbeatDenied"`
	RenewalDenied      bool   `json:"renewalDenied"`
}

// A batch is an exact, ordered, single-product preview. It never carries a
// license key, its hint or customer data. The server rechecks the whole page.
type LicenseArchiveEntry struct {
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	State       string `json:"state"`
	ReferenceAt int64  `json:"referenceAt"`
	Bindings    int    `json:"bindings"`
}

type LicenseArchiveBatch struct {
	Entries []LicenseArchiveEntry `json:"entries"`
	More    bool                  `json:"more"`
}

type LicenseChange struct {
	Entitlements   []string             `json:"entitlements,omitempty"`
	ArchiveBatch   *LicenseArchiveBatch `json:"archiveBatch,omitempty"`
	IncludeRevoked bool                 `json:"includeRevoked,omitempty"`
	Cutover        *LicenseCutover      `json:"cutover,omitempty"`
	Limits         *LicenseLimits       `json:"limits,omitempty"`
	BindingID      string               `json:"bindingId,omitempty"`
	Destination    string               `json:"destination,omitempty"`
	ID             string               `json:"id"`
	ProductID      string               `json:"productId"`
	RequestID      string               `json:"requestId"`
	Revision       int64                `json:"revision"`
	Action         string               `json:"action"`
	Count          int                  `json:"count,omitempty"`
	Terms          *LicenseTerms        `json:"terms,omitempty"`
	Seconds        int64                `json:"seconds,omitempty"`
	Months         int64                `json:"months,omitempty"`
	Before         int64                `json:"before,omitempty"`
}
type LicenseImpact struct {
	ArchiveBatch        *LicenseArchiveBatch `json:"archiveBatch,omitempty"`
	Occupied            []string             `json:"occupied"`
	DestinationRevision int64                `json:"destinationRevision,omitempty"`
	DeviceRevision      int64                `json:"deviceRevision,omitempty"`
	CutoverSeconds      int64                `json:"cutoverSeconds,omitempty"`
	Affected            []string             `json:"affected"`
	OverLimit           []string             `json:"overLimit"`
	Displaced           []string             `json:"displaced"`
	Current             *License             `json:"current"`
	Next                *License             `json:"next"`
	ProductRevision     int64                `json:"productRevision"`
	AsOf                int64                `json:"asOf"`
	Repeated            bool                 `json:"repeated"`
}
type LicenseReview struct {
	Change LicenseChange `json:"change"`
	Proof  Proof         `json:"proof,omitempty"`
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
