package api

// InstanceBackup lists authenticated metadata. It deliberately exposes no
// filesystem locations, configuration, internal instance key or principals.
type InstanceBackup struct {
	ID        string `json:"id"`
	CreatedAt int64  `json:"createdAt"`
	Bytes     int64  `json:"bytes"`
	Files     int    `json:"files"`
	Modules   int    `json:"modules"`
}

type InstanceBackups struct {
	Items   []InstanceBackup `json:"items"`
	Skipped int              `json:"skipped"`
}

type InstanceBackupReview struct {
	Operation string `json:"operation"`
	ID        string `json:"id,omitempty"`
	Proof     Proof  `json:"proof"`
}

type InstanceBackupCreate struct {
	Ticket string `json:"ticket"`
}

type InstanceBackupRef struct {
	ID string `json:"id"`
}

type InstanceBackupDownload struct {
	ID     string `json:"id"`
	Ticket string `json:"ticket"`
}
