package api

type SSHInspectionTarget struct {
	WindowID    string       `json:"windowId,omitempty"`
	Services    []ServiceRef `json:"services,omitempty"`
	Target      SSHRef       `json:"target"`
	Revision    int64        `json:"revision"`
	AttemptedAt int64        `json:"attemptedAt,omitempty"`
	SnapshotID  string       `json:"snapshotId,omitempty"`
}

type SSHInspectionRequest struct {
	GroupID         string                `json:"groupId,omitempty"`
	GroupRevision   int64                 `json:"groupRevision,omitempty"`
	AllowOverlap    bool                  `json:"allowOverlap,omitempty"`
	Fields          []string              `json:"fields,omitempty"`
	ReferenceID     string                `json:"referenceId,omitempty"`
	IntervalMinutes int                   `json:"intervalMinutes,omitempty"`
	Action          string                `json:"action"`
	Targets         []SSHInspectionTarget `json:"targets"`
	StartsAt        int64                 `json:"startsAt,omitempty"`
	EndsAt          int64                 `json:"endsAt,omitempty"`
	Reason          string                `json:"reason,omitempty"`
	IntervalHours   int                   `json:"intervalHours,omitempty"`
}

type SSHInspectionResult struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

type SSHMaintenanceImpact struct {
	Delivery   []SSHMaintenanceWork  `json:"delivery,omitempty"`
	Items      []SSHMaintenanceMatch `json:"items"`
	OpsChecked bool                  `json:"opsChecked,omitempty"`
	Tasks      []SSHMaintenanceTask  `json:"tasks,omitempty"`
}

type SSHMaintenanceEntry struct {
	Target    SSHRef           `json:"target"`
	Revision  int64            `json:"revision"`
	CanManage bool             `json:"canManage"`
	Windows   []SSHMaintenance `json:"windows"`
}

type SSHMaintenanceWork struct {
	ServerID  string `json:"serverId"`
	ProjectID string `json:"projectId"`
	Project   string `json:"project"`
	Service   string `json:"service"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	ID        string `json:"id,omitempty"`
	At        int64  `json:"at,omitempty"`
	WindowAt  int64  `json:"windowAt,omitempty"`
}

type SSHMaintenanceTask struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Servers  []string `json:"servers"`
	Status   string   `json:"status"`
	At       int64    `json:"at"`
	WindowAt int64    `json:"windowAt,omitempty"`
}

type SSHMaintenanceAlternative struct {
	Label     string `json:"label"`
	Source    string `json:"source"`
	Health    string `json:"health"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
}

type SSHMaintenanceMatch struct {
	Alternatives []SSHMaintenanceAlternative `json:"alternatives,omitempty"`
	ServerID     string                      `json:"serverId"`
	Name         string                      `json:"name"`
	Address      string                      `json:"address"`
	Target       ServiceRef                  `json:"target"`
	CanManage    bool                        `json:"canManage"`
}

type SSHMaintenance struct {
	ServiceCount int    `json:"serviceCount,omitempty"`
	ID           string `json:"id"`
	StartsAt     int64  `json:"startsAt"`
	EndsAt       int64  `json:"endsAt"`
	Reason       string `json:"reason"`
	EndedAt      int64  `json:"endedAt,omitempty"`
}

type SSHInspectionSnapshot struct {
	BaselineFields []string         `json:"baselineFields,omitempty"`
	ID             string           `json:"id"`
	CreatedAt      int64            `json:"createdAt"`
	Scheduled      bool             `json:"scheduled"`
	Collection     SSHCollection    `json:"collection"`
	Sample         *SSHServerSample `json:"sample,omitempty"`
	BaselineID     string           `json:"baselineId,omitempty"`
	Baseline       *SSHServerSample `json:"baseline,omitempty"`
}

type SSHInspections struct {
	ScheduleID      string                  `json:"scheduleId,omitempty"`
	CanInspect      bool                    `json:"canInspect,omitempty"`
	IntervalMinutes int                     `json:"intervalMinutes,omitempty"`
	Windows         []SSHMaintenance        `json:"windows,omitempty"`
	Incidents       []SSHIncident           `json:"incidents,omitempty"`
	Revision        int64                   `json:"revision"`
	IntervalHours   int                     `json:"intervalHours"`
	NextAt          int64                   `json:"nextAt,omitempty"`
	Baseline        *SSHInspectionSnapshot  `json:"baseline,omitempty"`
	Maintenance     *SSHMaintenance         `json:"maintenance,omitempty"`
	History         []SSHInspectionSnapshot `json:"history"`
}
