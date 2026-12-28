package api

// Incident snapshots exclude arguments, environment, peer addresses, file
// names and process contents. Published Docker ports are reported separately
// from observed kernel sockets and have their own authorization boundary.
type SSHIncident struct {
	ID         string             `json:"id"`
	CreatedAt  int64              `json:"createdAt"`
	Status     string             `json:"status"`
	IntervalMS int                `json:"intervalMs"`
	CPU        []SSHProcess       `json:"cpu"`
	Memory     []SSHProcess       `json:"memory"`
	Ports      []SSHListener      `json:"ports"`
	Notes      []string           `json:"notes"`
	Docker     *SSHIncidentDocker `json:"docker,omitempty"`
}

type SSHIncidentDocker struct {
	Target     SSHRef                 `json:"target"`
	Revision   int64                  `json:"revision"`
	ObservedAt int64                  `json:"observedAt"`
	Status     string                 `json:"status"`
	Limited    bool                   `json:"limited,omitempty"`
	Items      []SSHIncidentContainer `json:"items"`
}
type SSHIncidentContainer struct {
	ID    string               `json:"id"`
	Name  string               `json:"name"`
	PIDs  []int                `json:"pids"`
	Ports []SSHIncidentMapping `json:"ports"`
}
type SSHIncidentMapping struct {
	Protocol string `json:"protocol"`
	Private  int    `json:"private"`
	Public   int    `json:"public,omitempty"`
	Address  string `json:"address,omitempty"`
}

type SSHProcess struct {
	PID  int     `json:"pid"`
	Name string  `json:"name"`
	Unit string  `json:"unit,omitempty"`
	CPU  float64 `json:"cpu"`
	RSS  int64   `json:"rss"`
}
type SSHListener struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	PID      int    `json:"pid,omitempty"`
	Process  string `json:"process,omitempty"`
	Unit     string `json:"unit,omitempty"`
}
type SSHDirectoryUsage struct {
	Kind     string `json:"kind"`
	Root     string `json:"root"`
	Mount    string `json:"mount"`
	Bytes    int64  `json:"bytes"`
	Complete bool   `json:"complete"`
}
type SSHMountReport struct {
	ObservedAt  int64               `json:"observedAt"`
	Directories []SSHDirectoryUsage `json:"directories"`
}

// A named mount selects that filesystem throughout the series. An empty
// mount retains the peak-disk semantics of the server alert policy.
type SSHHistoryRequest struct {
	Until     int64  `json:"until,omitempty"`
	Target    SSHRef `json:"target"`
	Hours     int    `json:"hours"`
	Mount     string `json:"mount,omitempty"`
	Interface string `json:"interface,omitempty"`
}

type SSHHistory struct {
	Points       []SSHHistoryPoint `json:"points"`
	Mounts       []string          `json:"mounts"`
	Interfaces   []string          `json:"interfaces"`
	Interface    string            `json:"interface,omitempty"`
	RXBytes      string            `json:"rxBytes,omitempty"`
	TXBytes      string            `json:"txBytes,omitempty"`
	SwapTotal    *int64            `json:"swapTotal,omitempty"`
	SwapFree     *int64            `json:"swapFree,omitempty"`
	LimitReached bool              `json:"limitReached,omitempty"`
	Partial      bool              `json:"partial,omitempty"`
}

type SSHHistoryPoint struct {
	SSHMetricPoint
	Continuous bool     `json:"continuous,omitempty"`
	RX         *float64 `json:"rx,omitempty"`
	TX         *float64 `json:"tx,omitempty"`
	Disk       *SSHDisk `json:"disk,omitempty"`
}
