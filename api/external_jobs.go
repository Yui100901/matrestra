package api

// An external job belongs to an explicitly registered project service. It
// receives status reports only, and has no server or command configuration.
type ExternalJobScope struct {
	ProjectID       string `json:"projectId"`
	Service         string `json:"service"`
	ServiceRevision int64  `json:"serviceRevision"`
}

type ExternalJobDraft struct {
	ExternalJobScope
	Cron         string `json:"cron"`
	TimeZone     string `json:"timeZone"`
	GraceMinutes int    `json:"graceMinutes"`
}

type ExternalJobTimes struct {
	Slots []int64 `json:"slots"`
}

type ExternalJobRef struct {
	ExternalJobScope
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type ExternalJob struct {
	ExternalJobRef
	Name            string `json:"name"`
	Cron            string `json:"cron"`
	TimeZone        string `json:"timeZone"`
	GraceMinutes    int    `json:"graceMinutes"`
	Enabled         bool   `json:"enabled"`
	HasToken        bool   `json:"hasToken"`
	Subscribed      bool   `json:"subscribed"`
	Status          string `json:"status"`
	NextDue         int64  `json:"nextDue"`
	PendingDeadline int64  `json:"pendingDeadline"`
	LastReceived    int64  `json:"lastReceived"`
	LastSuccess     int64  `json:"lastSuccess"`
}

type ExternalJobNotice struct {
	JobID string `json:"jobId"`
	Due   int64  `json:"due"`
	Kind  string `json:"kind"`
	At    int64  `json:"at"`
}

type ExternalJobPage struct {
	Items     []ExternalJob       `json:"items"`
	Notices   []ExternalJobNotice `json:"notices"`
	CanManage bool                `json:"canManage"`
}

type ExternalJobCycle struct {
	Due         int64  `json:"due"`
	Deadline    int64  `json:"deadline"`
	State       string `json:"state"`
	AbnormalAt  int64  `json:"abnormalAt"`
	RecoveredAt int64  `json:"recoveredAt"`
}

type ExternalJobReceipt struct {
	ID         string `json:"id"`
	RunID      string `json:"runId"`
	Result     string `json:"result"`
	PlannedAt  int64  `json:"plannedAt"`
	Due        int64  `json:"due"`
	Summary    string `json:"summary"`
	ReceivedAt int64  `json:"receivedAt"`
}

type ExternalJobHistory struct {
	Cycles   []ExternalJobCycle   `json:"cycles"`
	Receipts []ExternalJobReceipt `json:"receipts"`
}

type ExternalJobSubscription struct {
	ExternalJobRef
	Enabled bool `json:"enabled"`
}

type ExternalJobChange struct {
	ExternalJobRef
	Action       string `json:"action"`
	RequestID    string `json:"requestId,omitempty"`
	Name         string `json:"name,omitempty"`
	Cron         string `json:"cron,omitempty"`
	TimeZone     string `json:"timeZone,omitempty"`
	GraceMinutes int    `json:"graceMinutes,omitempty"`
	Subscribe    bool   `json:"subscribe,omitempty"`
	ReceiptID    string `json:"receiptId,omitempty"`
	PlannedAt    int64  `json:"plannedAt,omitempty"`
}

type ExternalJobApply struct {
	Change ExternalJobChange `json:"change"`
	Token  string            `json:"token"`
}

type ExternalJobResult struct {
	Job ExternalJob `json:"job"`
	// Issued only once on creation and rotation.
	Token string `json:"token,omitempty"`
}
