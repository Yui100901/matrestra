package api

type Project struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Revision    int64        `json:"revision"`
	Retired     bool         `json:"retired"`
	Description string       `json:"description,omitempty"`
	UpdatedAt   int64        `json:"updatedAt,omitempty"`
	Card        *ProjectCard `json:"card,omitempty"`
}

// Card is requested only by the workspace collection. A missing optional
// provider reveals neither the existence nor the size of its resources.
type ProjectCard struct {
	Environments int                  `json:"environments"`
	Delivery     *ProjectDeliveryCard `json:"delivery,omitempty"`
}
type ProjectDeliveryCard struct {
	Repositories int    `json:"repositories"`
	LatestKind   string `json:"latestKind,omitempty"`
	LatestStatus string `json:"latestStatus,omitempty"`
	LatestAt     int64  `json:"latestAt,omitempty"`
}
type ProjectQuery struct {
	Cards   bool   `json:"cards,omitempty"`
	Filter  string `json:"filter,omitempty"`
	Order   string `json:"order,omitempty"`
	Keyword string `json:"keyword"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
}
type ProjectPage struct {
	Items []Project `json:"items"`
	Total int       `json:"total"`
}
type ProjectRef struct {
	ID string `json:"id"`
}
type ProjectEnvironment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}
type ProjectLink struct {
	ID          string   `json:"id"`
	Environment string   `json:"environment"`
	Resource    Resource `json:"resource"`
	Revision    int64    `json:"revision"`
	Capability  int64    `json:"capability"`
	Entry       string   `json:"entry"`
	Fields      []string `json:"fields"`
	Purposes    []string `json:"purposes"`
}
type ProjectDetail struct {
	Project      Project              `json:"project"`
	Environments []ProjectEnvironment `json:"environments"`
	References   []ProjectLink        `json:"references"`
}
type ProjectChange struct {
	Description         string   `json:"description,omitempty"`
	DistinctName        bool     `json:"distinctName,omitempty"`
	Action              string   `json:"action"`
	ProjectID           string   `json:"projectId"`
	Revision            int64    `json:"revision"`
	Name                string   `json:"name,omitempty"`
	Environment         string   `json:"environment,omitempty"`
	EnvironmentRevision int64    `json:"environmentRevision,omitempty"`
	Reference           string   `json:"reference,omitempty"`
	Target              string   `json:"target,omitempty"`
	TargetRevision      int64    `json:"targetRevision,omitempty"`
	Entry               string   `json:"entry,omitempty"`
	Fields              []string `json:"fields,omitempty"`
}
type ProjectImpact struct {
	NextRevision  int64     `json:"nextRevision"`
	References    []string  `json:"references"`
	Environments  []string  `json:"environments"`
	Grants        int       `json:"grants"`
	Scenes        []string  `json:"scenes"`
	Resource      *Resource `json:"resource"`
	Capability    int64     `json:"capability"`
	RequiresProof bool      `json:"requiresProof"`
}
type ProjectReview struct {
	Change ProjectChange `json:"change"`
	Proof  Proof         `json:"proof,omitempty"`
}
type ApplyProject struct {
	Change ProjectChange `json:"change"`
	Token  string        `json:"token"`
}
type ProjectUse struct {
	ProjectID      string `json:"projectId"`
	Environment    string `json:"environment"`
	Reference      string `json:"reference"`
	Purpose        string `json:"purpose"`
	Target         string `json:"target"`
	TargetRevision int64  `json:"targetRevision"`
	Capability     int64  `json:"capability"`
	Entry          string `json:"entry"`
	Field          string `json:"field"`
}
