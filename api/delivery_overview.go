package api

// AccessOnly is used by the delivery workspace to resolve the exact project
// before it chooses a panel. The project page can also request recent items.
type DeliveryOverviewQuery struct {
	ProjectID  string `json:"projectId"`
	AccessOnly bool   `json:"accessOnly"`
}

type DeliveryActivity struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	At       int64  `json:"at"`
	Rollback bool   `json:"rollback,omitempty"`
}

type DeliveryOverview struct {
	ProjectID        string             `json:"projectId"`
	CanBuild         bool               `json:"canBuild"`
	CanReadArtifacts bool               `json:"canReadArtifacts"`
	CanReadReleases  bool               `json:"canReadReleases"`
	CanRollback      bool               `json:"canRollback"`
	Builds           []DeliveryActivity `json:"builds"`
	Deployments      []DeliveryActivity `json:"deployments"`
	Releases         []DeliveryActivity `json:"releases"`
}
