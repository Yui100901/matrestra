package api

type ServiceNetworks struct {
	Revision  int64    `json:"revision"`
	Networks  []string `json:"networks"`
	Installed int      `json:"installed"`
}
type ServiceNetworkImpact struct {
	Token     string                   `json:"token"`
	Networks  []string                 `json:"networks"`
	Added     []string                 `json:"added"`
	Removed   []string                 `json:"removed"`
	Overlaps  []string                 `json:"overlaps"`
	Locations []ServiceNetworkLocation `json:"locations"`
}

type ServiceNetworkLocation struct {
	ID        string `json:"id"`
	Service   string `json:"service"`
	Revision  int64  `json:"revision"`
	AddressID string `json:"addressId"`
	Label     string `json:"label"`
	Host      string `json:"host"`
	Effect    string `json:"effect"`
}

type ServiceNetworkChange struct {
	Token    string   `json:"token,omitempty"`
	Revision int64    `json:"revision"`
	Networks []string `json:"networks"`
}

type ServiceAddress struct {
	SourceRevision int64  `json:"sourceRevision"`
	ID             string `json:"id"`
	Label          string `json:"label"`
	Source         string `json:"source"`
	Target         string `json:"target"`
	TimeoutMS      int    `json:"timeoutMs"`
	ExpectedStatus int    `json:"expectedStatus"`
	LatencyMS      int    `json:"latencyMs"`
	WarnDays       int    `json:"warnDays"`
}
type ServicePolicy struct {
	ID              string           `json:"id"`
	Revision        int64            `json:"revision"`
	Name            string           `json:"name"`
	Owner           string           `json:"owner"`
	Enabled         bool             `json:"enabled"`
	IntervalSeconds int              `json:"intervalSeconds"`
	Failures        int              `json:"failures"`
	WindowStart     int64            `json:"windowStart"`
	WindowEnd       int64            `json:"windowEnd"`
	Addresses       []ServiceAddress `json:"addresses"`
}
type ServiceRef struct {
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	AddressID string `json:"addressId,omitempty"`
}
type ServiceIncidentChange struct {
	Current       ServiceIncident `json:"current"`
	Next          string          `json:"next"`
	Notify        bool            `json:"notify"`
	WindowChanged bool            `json:"windowChanged"`
}
type ServiceImpact struct {
	Before               *ServicePolicy          `json:"before,omitempty"`
	After                ServicePolicy           `json:"after"`
	Incidents            []ServiceIncidentChange `json:"incidents"`
	RequiresConfirmation bool                    `json:"requiresConfirmation"`
}
type ServiceReview struct {
	Policy    ServicePolicy `json:"policy"`
	RequestID string        `json:"requestId,omitempty"`
	Proof     Proof         `json:"proof,omitempty"`
}
type ServiceApply struct {
	Policy    ServicePolicy `json:"policy"`
	RequestID string        `json:"requestId,omitempty"`
	Token     string        `json:"token,omitempty"`
}
type ServiceObservation struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	At          int64  `json:"at"`
	Unit        string `json:"unit"`
	Value       int64  `json:"value"`
	Quality     string `json:"quality"`
	Stage       string `json:"stage"`
	Cause       string `json:"cause"`
	Status      int    `json:"status"`
	Certificate string `json:"certificate"`
	ExpiresAt   int64  `json:"expiresAt"`
}
type ServiceIncident struct {
	ID       string `json:"id"`
	Target   string `json:"target"`
	Cause    string `json:"cause"`
	OpenedAt int64  `json:"openedAt"`
	ClosedAt int64  `json:"closedAt"`
	Count    int    `json:"count"`
	State    string `json:"state"`
	Notified bool   `json:"notified"`
}
type ServiceEvent struct {
	IncidentID string `json:"incidentId"`
	Target     string `json:"target"`
	At         int64  `json:"at"`
	Kind       string `json:"kind"`
	Cause      string `json:"cause"`
	Muted      bool   `json:"muted"`
}
type ServiceAddressFilter struct {
	Target  string   `json:"target,omitempty"`
	Targets []string `json:"targets,omitempty"`
}
type ServiceAddressSummary struct {
	// Only set for a batch of caller-supplied targets. The URL stays private.
	MatchIndex *int                `json:"matchIndex,omitempty"`
	ID         string              `json:"id"`
	Label      string              `json:"label"`
	Source     string              `json:"source"`
	Health     string              `json:"health"`
	Latest     *ServiceObservation `json:"latest,omitempty"`
}
type ServiceSummary struct {
	ID              string                  `json:"id"`
	Revision        int64                   `json:"revision"`
	Name            string                  `json:"name"`
	Owner           string                  `json:"owner"`
	Enabled         bool                    `json:"enabled"`
	Addresses       int                     `json:"addresses"`
	Alerts          int                     `json:"alerts"`
	Health          string                  `json:"health"`
	LastAt          int64                   `json:"lastAt"`
	Locations       []ServiceAddressSummary `json:"locations"`
	IntervalSeconds int                     `json:"intervalSeconds"`
	CanProbe        bool                    `json:"canProbe"`
	CanManage       bool                    `json:"canManage"`
}
type ServicesPage struct {
	Items   []ServiceSummary `json:"items"`
	Sources []string         `json:"sources"`
}
type ServiceDetail struct {
	Policy    ServicePolicy        `json:"policy"`
	Latest    []ServiceObservation `json:"latest"`
	History   []ServiceObservation `json:"history"`
	Incidents []ServiceIncident    `json:"incidents"`
	Events    []ServiceEvent       `json:"events"`
	CanManage bool                 `json:"canManage"`
	CanProbe  bool                 `json:"canProbe"`
}
