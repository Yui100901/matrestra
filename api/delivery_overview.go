package api

// AccessOnly is used by the delivery workspace to resolve the exact project
// before it chooses a panel. The project page can also request recent items.
type DeliveryOverviewQuery struct {
	ProjectID   string `json:"projectId"`
	Environment string `json:"environment,omitempty"`
	AccessOnly  bool   `json:"accessOnly"`
}

type DeliveryActivity struct {
	Name   string       `json:"name,omitempty"`
	Run    *DeliveryRun `json:"run,omitempty"`
	ID     string       `json:"id"`
	Status string       `json:"status"`
	At     int64        `json:"at"`
}

// DeliveryRun is optional. A missing link must not disclose a graph which
// is unavailable, belongs to a different project, or has inaccessible inputs.
type DeliveryRun struct {
	GraphID string `json:"graphId"`
	RunID   string `json:"runId"`
	Version int64  `json:"version"`
}

type DeployTargetsQuery struct {
	ID          string `json:"id"`
	Releases    bool   `json:"releases,omitempty"`
	Environment string `json:"environment,omitempty"`
}

type ServiceRelease struct {
	TargetID string            `json:"targetId"`
	Revision int64             `json:"revision"`
	Active   *ActivatedRelease `json:"active,omitempty"`
	Latest   *DeliveryActivity `json:"latest,omitempty"`
}

type ActivatedRelease struct {
	ID         string `json:"id"`
	ArtifactID string `json:"artifactId"`
	At         int64  `json:"at"`
	Health     string `json:"health"`
}

type DeliveryOverview struct {
	ProjectID        string             `json:"projectId"`
	CanBuild         bool               `json:"canBuild"`
	CanReadArtifacts bool               `json:"canReadArtifacts"`
	Builds           []DeliveryActivity `json:"builds"`
	Deployments      []DeliveryActivity `json:"deployments"`
}
