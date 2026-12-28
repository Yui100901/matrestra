package api

// The monitor owns the episode. Collaboration has a separate revision and
// cannot change a measurement, close an alarm or silence a notification.
type ServiceIncidentRef struct {
	ServiceID  string `json:"serviceId"`
	IncidentID string `json:"incidentId"`
}

type ServiceIncidentTask struct {
	Source string `json:"source"`
	ID     string `json:"id"`
}

type ServiceIncidentApply struct {
	ServiceIncidentRef
	Revision      int64                `json:"revision"`
	Action        string               `json:"action"`
	OwnerID       string               `json:"ownerId,omitempty"`
	OwnerRevision int64                `json:"ownerRevision,omitempty"`
	Note          string               `json:"note,omitempty"`
	Task          *ServiceIncidentTask `json:"task,omitempty"`
}

type ServiceIncidentRecord struct {
	Revision int64                    `json:"revision"`
	At       int64                    `json:"at"`
	Action   string                   `json:"action"`
	Actor    string                   `json:"actor"`
	Previous string                   `json:"previous,omitempty"`
	Owner    string                   `json:"owner,omitempty"`
	Note     string                   `json:"note,omitempty"`
	Task     *ServiceIncidentActivity `json:"task,omitempty"`
}

type ServiceIncidentCase struct {
	ServiceIncidentRef
	Revision    int64                   `json:"revision"`
	State       string                  `json:"state"`
	Owner       string                  `json:"owner,omitempty"`
	RecoveredAt int64                   `json:"recoveredAt,omitempty"`
	ReviewedAt  int64                   `json:"reviewedAt,omitempty"`
	CanClaim    bool                    `json:"canClaim"`
	CanManage   bool                    `json:"canManage"`
	CanHost     bool                    `json:"canHost"`
	Candidates  []Recipient             `json:"candidates"`
	TaskSources []string                `json:"taskSources"`
	History     []ServiceIncidentRecord `json:"history"`
}

type ServiceIncidentQuery struct {
	ServiceIncidentRef
	Minutes int    `json:"minutes"`
	Host    bool   `json:"host"`
	EventAt int64  `json:"eventAt,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
}

type ServiceIncidentEvidence struct {
	At      int64  `json:"at"`
	Action  string `json:"action"`
	Outcome string `json:"outcome"`
}

// Project and node identifiers are resolved by the source, never passed
// through from an editor. No commands, payloads or raw audit traces.
type ServiceIncidentActivity struct {
	ServiceIncidentTask
	Object     string                    `json:"object,omitempty"`
	Service    string                    `json:"service,omitempty"`
	Kind       string                    `json:"kind"`
	Relation   string                    `json:"relation"`
	Origin     string                    `json:"origin"`
	Name       string                    `json:"name"`
	Status     string                    `json:"status"`
	Actor      string                    `json:"actor,omitempty"`
	At         int64                     `json:"at"`
	StartedAt  int64                     `json:"startedAt"`
	FinishedAt int64                     `json:"finishedAt,omitempty"`
	Evidence   []ServiceIncidentEvidence `json:"evidence"`
}

type ServiceIncidentChanges struct {
	From  int64                     `json:"from"`
	To    int64                     `json:"to"`
	Next  string                    `json:"next,omitempty"`
	Items []ServiceIncidentActivity `json:"items"`
}
