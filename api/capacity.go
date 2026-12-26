package api

// Nil measurements are unknown, not zero. Only counts are accepted. Neither
// file paths nor credential values belong in capacity estimates.
type OutputEstimate struct {
	Bytes   *int64 `json:"bytes,omitempty"`
	Entries *int64 `json:"entries,omitempty"`
}

type DeliveryEstimate struct {
	ArchiveBytes *int64           `json:"archiveBytes,omitempty"`
	SourceFiles  *int64           `json:"sourceFiles,omitempty"`
	Products     []OutputEstimate `json:"products"`
}

type DeliveryCapacityQuery struct {
	ProjectID     string           `json:"projectId"`
	Estimate      DeliveryEstimate `json:"estimate"`
	JobCredential bool             `json:"jobCredential"`
}

// AtLeast distinguishes a partial measurement (e.g. first over-limit entry)
// from a measured final size. Product is 1-based for per-output checks.
type DeliveryCheck struct {
	Code    string `json:"code"`
	Product int    `json:"product,omitempty"`
	Used    *int64 `json:"used"`
	Limit   int64  `json:"limit"`
	AtLeast bool   `json:"atLeast"`
	Blocked bool   `json:"blocked"`
}

type DeliveryCapacity struct {
	Checks  []DeliveryCheck `json:"checks"`
	Blocked bool            `json:"blocked"`
}
