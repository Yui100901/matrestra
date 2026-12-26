package api

type Project struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
	Retired  bool   `json:"retired"`
}
type ProjectQuery struct {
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
