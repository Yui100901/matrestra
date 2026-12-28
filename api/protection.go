package api

// Project protection stores versioned job references, never database passwords.
type ProtectionDatabase struct {
	Machine      ProjectUse `json:"machine"`
	Database     string     `json:"database"`
	Port         int        `json:"port"`
	User         string     `json:"user"`
	CredentialID string     `json:"credentialId"`
	Version      int64      `json:"version"`
}

type ProtectionConfig struct {
	ProjectID     string              `json:"projectId"`
	Service       string              `json:"service"`
	Revision      int64               `json:"revision"`
	Source        ProtectionDatabase  `json:"source"`
	Storage       ProjectUse          `json:"storage"`
	Directory     string              `json:"directory"`
	Verify        *ProtectionDatabase `json:"verify,omitempty"`
	CheckSchema   string              `json:"checkSchema,omitempty"`
	CheckTable    string              `json:"checkTable,omitempty"`
	RequireRows   bool                `json:"requireRows"`
	RetentionDays int                 `json:"retentionDays"`
	AutoCleanup   bool                `json:"autoCleanup"`
	Cron          string              `json:"cron"`
	TimeZone      string              `json:"timeZone"`
}

type ProtectionQuery struct {
	JobID      string `json:"jobId,omitempty"`
	ProjectID  string `json:"projectId"`
	Service    string `json:"service"`
	CopyOffset int    `json:"copyOffset"`
	JobOffset  int    `json:"jobOffset"`
}

type ProtectionPage struct {
	Config    *ProtectionConfig `json:"config,omitempty"`
	NextAt    int64             `json:"nextAt"`
	Stale     bool              `json:"stale"`
	Copies    []ProtectionCopy  `json:"copies"`
	CopyCount int               `json:"copyCount"`
	Jobs      []ProtectionJob   `json:"jobs"`
	JobCount  int               `json:"jobCount"`
}

type ProtectionCommand struct {
	ProjectID string `json:"projectId"`
	Service   string `json:"service"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"requestId"`
	Kind      string `json:"kind"`
	CopyID    string `json:"copyId,omitempty"`
}

type ProtectionPin struct {
	ProjectID string `json:"projectId"`
	Service   string `json:"service"`
	CopyID    string `json:"copyId"`
	Pinned    bool   `json:"pinned"`
}

type ProtectionCopy struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	CreatedAt      int64  `json:"createdAt"`
	SourceID       string `json:"sourceId"`
	Database       string `json:"database"`
	StorageID      string `json:"storageId"`
	Path           string `json:"path"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	Pinned         bool   `json:"pinned"`
	Removable      bool   `json:"removable"`
	LastVerifiedAt int64  `json:"lastVerifiedAt"`
}

type ProtectionJob struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Trigger        string `json:"trigger"`
	Status         string `json:"status"`
	CopyID         string `json:"copyId,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	FinishedAt     int64  `json:"finishedAt"`
	Reason         string `json:"reason,omitempty"`
	VerificationDB string `json:"verificationDb,omitempty"`
}
