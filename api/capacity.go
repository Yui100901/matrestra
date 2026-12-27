package api

// Nil measurements are unknown, not zero. Only counts are accepted. Neither
// file paths nor credential values belong in capacity estimates.
type OutputEstimate struct {
	// Exact fields are decimal alternatives to JSON numbers, never both.
	BytesExact   string `json:"bytesExact,omitempty"`
	EntriesExact string `json:"entriesExact,omitempty"`
	Bytes        *int64 `json:"bytes,omitempty"`
	Entries      *int64 `json:"entries,omitempty"`
}

type DeliveryEstimate struct {
	ArchiveBytesExact string           `json:"archiveBytesExact,omitempty"`
	SourceFilesExact  string           `json:"sourceFilesExact,omitempty"`
	ArchiveBytes      *int64           `json:"archiveBytes,omitempty"`
	SourceFiles       *int64           `json:"sourceFiles,omitempty"`
	Products          []OutputEstimate `json:"products"`
}

type DeliveryCapacityQuery struct {
	LockID        string           `json:"lockId,omitempty"`
	ProjectID     string           `json:"projectId"`
	Estimate      DeliveryEstimate `json:"estimate"`
	JobCredential bool             `json:"jobCredential"`
}

// AtLeast denotes a partial sum. Only historical reports carry a Limit.
// Product is 1-based. If present, Exact takes precedence over Used.
type DeliveryCheck struct {
	Code    string `json:"code"`
	Product int    `json:"product,omitempty"`
	Used    *int64 `json:"used"`
	Limit   int64  `json:"limit,omitempty"`
	Exact   string `json:"exact,omitempty"`
	AtLeast bool   `json:"atLeast"`
	Blocked bool   `json:"blocked"`
}

type DeliveryCapacity struct {
	Source       string          `json:"source,omitempty"`
	SampledAt    int64           `json:"sampledAt,omitempty"`
	LockedAt     int64           `json:"lockedAt,omitempty"`
	ProductCount int             `json:"productCount"`
	Checks       []DeliveryCheck `json:"checks"`
	Blocked      bool            `json:"blocked"`
}
