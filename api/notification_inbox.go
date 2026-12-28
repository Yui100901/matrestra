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
	Source string `json:"source,omitempty"`
	Level  string `json:"level,omitempty"`
	State  string `json:"state,omitempty"`
}

type NotificationRead struct {
	IDs   []string               `json:"ids"`
	Query NotificationInboxQuery `json:"query"`
}

type NotificationSubscription struct {
	Revision     int64  `json:"revision"`
	Minimum      string `json:"minimum"`
	Connection   bool   `json:"connection"`
	Mounts       bool   `json:"mounts"`
	Operations   bool   `json:"operations"`
	Incidents    bool   `json:"incidents"`
	ExternalJobs bool   `json:"externalJobs"`
}

type NotificationInboxPage struct {
	Items        []NotificationItem       `json:"items"`
	Subscription NotificationSubscription `json:"subscription"`
	Sources      []string                 `json:"sources"`
	Unread       int                      `json:"unread"`
	Total        int                      `json:"total"`
}
