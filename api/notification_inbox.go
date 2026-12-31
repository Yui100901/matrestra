package api

// NotificationItem is the portion of a currently visible source record that
// can be shown in the inbox. Target is a node, service or run ID, never a URL.
type NotificationItem struct {
	ID          string  `json:"id"`
	Source      string  `json:"source"`
	Kind        string  `json:"kind"`
	Level       string  `json:"level"`
	Target      string  `json:"target"`
	IncidentID  string  `json:"incidentId,omitempty"`
	ProjectID   string  `json:"projectId,omitempty"`
	GraphID     string  `json:"graphId,omitempty"`
	Service     string  `json:"service,omitempty"`
	Due         int64   `json:"due,omitempty"`
	TimeZone    string  `json:"timeZone,omitempty"`
	Name        string  `json:"name"`
	At          int64   `json:"at"`
	ReadAt      int64   `json:"readAt"`
	Mount       string  `json:"mount,omitempty"`
	Usage       float64 `json:"usage,omitempty"`
	Threshold   int     `json:"threshold,omitempty"`
	Targets     int     `json:"targets,omitempty"`
	Failed      int     `json:"failed,omitempty"`
	Unconfirmed int     `json:"unconfirmed,omitempty"`
	Pending     int     `json:"pending,omitempty"`
	Stopped     int     `json:"stopped,omitempty"`
}

type NotificationInboxQuery struct {
	WorkflowChoices bool   `json:"workflowChoices,omitempty"`
	Source          string `json:"source,omitempty"`
	Level           string `json:"level,omitempty"`
	State           string `json:"state,omitempty"`
}

type NotificationRead struct {
	IDs   []string               `json:"ids"`
	Query NotificationInboxQuery `json:"query"`
}

type NotificationSubscription struct {
	// Omitting workflows keeps existing preferences for older clients.
	Workflows    []NotificationWorkflowRule `json:"workflows,omitempty"`
	Revision     int64                      `json:"revision"`
	Minimum      string                     `json:"minimum"`
	Connection   bool                       `json:"connection"`
	Mounts       bool                       `json:"mounts"`
	Operations   bool                       `json:"operations"`
	Incidents    bool                       `json:"incidents"`
	ExternalJobs bool                       `json:"externalJobs"`
}

type NotificationWorkflowRule struct {
	ProjectID string `json:"projectId"`
	GraphID   string `json:"graphId,omitempty"`
	Mode      string `json:"mode"`
}

type NotificationWorkflowOption struct {
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	GraphID     string `json:"graphId"`
	GraphName   string `json:"graphName"`
}

type NotificationInboxPage struct {
	WorkflowChoices []NotificationWorkflowOption `json:"workflowChoices,omitempty"`
	Items           []NotificationItem           `json:"items"`
	Subscription    NotificationSubscription     `json:"subscription"`
	Sources         []string                     `json:"sources"`
	Unread          int                          `json:"unread"`
	Total           int                          `json:"total"`
}
