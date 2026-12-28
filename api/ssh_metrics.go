package api

type SSHMetricLimit struct {
	High int `json:"high"`
	Low  int `json:"low"`
}

type SSHMetricInterface struct {
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}

type SSHMetricInterfaceChange struct {
	Target   SSHRef `json:"target"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}

// The binding revision and monitor revision are independent. An old
// schedule must never follow a newly configured SSH endpoint.
type SSHMetricsSettings struct {
	Target          SSHRef         `json:"target"`
	Revision        int64          `json:"revision"`
	Enabled         bool           `json:"enabled"`
	IntervalSeconds int            `json:"intervalSeconds"`
	Consecutive     int            `json:"consecutive"`
	CPU             SSHMetricLimit `json:"cpu"`
	Memory          SSHMetricLimit `json:"memory"`
	Disk            SSHMetricLimit `json:"disk"`
}

type SSHMetricPoint struct {
	At     int64        `json:"at"`
	Status string       `json:"status"`
	Usage  *ServerUsage `json:"usage,omitempty"`
	Mount  string       `json:"mount,omitempty"`
}

type SSHMetricEvent struct {
	EndReason   string         `json:"endReason,omitempty"`
	ID          string         `json:"id"`
	Revision    int64          `json:"revision"`
	Metric      string         `json:"metric"`
	Mount       string         `json:"mount,omitempty"`
	Limit       SSHMetricLimit `json:"limit"`
	Consecutive int            `json:"consecutive"`
	OpenedAt    int64          `json:"openedAt"`
	Triggered   float64        `json:"triggered"`
	ClosedAt    int64          `json:"closedAt,omitempty"`
	Recovered   *float64       `json:"recovered,omitempty"`
}

type SSHMountAlert struct {
	Mount  string `json:"mount"`
	Status string `json:"status"`
	Count  int    `json:"count,omitempty"`
}

type SSHMetrics struct {
	Monitor     *SSHMonitorPolicy   `json:"monitor,omitempty"`
	Preferred   *SSHMetricInterface `json:"preferred,omitempty"`
	MountAlerts []SSHMountAlert     `json:"mountAlerts,omitempty"`
	Inspections SSHInspections      `json:"inspections"`
	Settings    SSHMetricsSettings  `json:"settings"`
	NextAt      int64               `json:"nextAt,omitempty"`
	CanManage   bool                `json:"canManage"`
	CanCollect  bool                `json:"canCollect"`
	Collection  *SSHCollection      `json:"collection,omitempty"`
	Sample      *SSHServerSample    `json:"sample,omitempty"`
	Points      []SSHMetricPoint    `json:"points"`
	Events      []SSHMetricEvent    `json:"events"`
}
