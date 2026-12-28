package api

// Usage is a separate, scoped read. It never expands a reference into
// credentials, endpoints, commands, repository URLs or another member's jobs.
type VaultUsageQuery struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type VaultLocation struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Revision     int64  `json:"revision"`
	NodeRevision int64  `json:"nodeRevision,omitempty"`
	Alias        string `json:"alias,omitempty"`
}
type VaultConsumer struct {
	VaultLocation
	RecordID  string `json:"recordId,omitempty"`
	Name      string `json:"name"`
	Version   int64  `json:"version"`
	State     string `json:"state"`
	At        int64  `json:"at,omitempty"`
	CanVerify bool   `json:"canVerify,omitempty"`
}
type VaultUsage struct {
	Sources []string        `json:"sources"`
	Current []VaultConsumer `json:"current"`
	History []VaultConsumer `json:"history"`
}
type VaultConsumerCheck struct {
	Credential VaultUsageQuery `json:"credential"`
	Location   VaultLocation   `json:"location"`
}
type VaultConsumerResult struct {
	CheckedAt int64  `json:"checkedAt"`
	Status    string `json:"status"`
}
