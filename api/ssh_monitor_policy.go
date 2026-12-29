package api

// SSHMonitorPolicy controls only this space's resource sampling. A retention
// of zero keeps the original last-3200-per-server behavior.
type SSHMonitorPolicy struct {
	Revision      int64 `json:"revision"`
	Enabled       bool  `json:"enabled"`
	Concurrency   int   `json:"concurrency"`
	RetentionDays int   `json:"retentionDays"`
	// Read-only. A historical restore suspended the independent cleanup clock.
	RetentionPaused bool `json:"retentionPaused,omitempty"`
}

type SSHMonitorImpact struct {
	Policy  SSHMonitorPolicy `json:"policy"`
	Servers int64            `json:"servers"`
	Samples int64            `json:"samples"`
	Stamp   string           `json:"stamp,omitempty"`
	Cutoff  int64            `json:"cutoff"`
}

type SSHMonitorApply struct {
	Policy SSHMonitorPolicy `json:"policy"`
	Token  string           `json:"token,omitempty"`
}
