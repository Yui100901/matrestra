package api

type SystemUnit struct {
	Unit        string `json:"unit"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}
type SystemUnits struct {
	Items      []SystemUnit `json:"items"`
	CanControl bool         `json:"canControl"`
}

// RuntimeLocation pins the named service instance used to reach a control.
// The referenced log source supplies no authority to operate a host.
type RuntimeLocation struct {
	SourceID           string `json:"sourceId"`
	SourceRevision     int64  `json:"sourceRevision"`
	ProjectID          string `json:"projectId"`
	DeploymentID       string `json:"deploymentId"`
	DeploymentRevision int64  `json:"deploymentRevision"`
	Name               string `json:"name"`
}

type UnitCommand struct {
	Location *RuntimeLocation `json:"location,omitempty"`
	NodeID   string           `json:"nodeId"`
	Unit     string           `json:"unit"`
	Action   string           `json:"action"`
}
type UnitApply struct {
	Command UnitCommand `json:"command"`
	Token   string      `json:"token"`
}
