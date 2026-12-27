package api

type GraphSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
	Latest   int64  `json:"latest"`
}
type SaveGraph struct {
	RequestID string     `json:"requestId,omitempty"`
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Revision  int64      `json:"revision"`
	Draft     GraphDraft `json:"draft"`
}
type GraphRef struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}
type GraphVersion struct {
	Version     int64  `json:"version"`
	Revision    int64  `json:"revision"`
	PublishedAt int64  `json:"publishedAt"`
	Author      string `json:"author"`
	Digest      string `json:"digest"`
	Name        string `json:"name"`
}
type ReplacedDraft struct {
	OperationID string     `json:"operationId"`
	Revision    int64      `json:"revision"`
	Draft       GraphDraft `json:"draft"`
}
type GraphRecord struct {
	Replaced *ReplacedDraft `json:"replaced,omitempty"`
	Actions  []string       `json:"actions"`
	GraphSummary
	Draft    GraphDraft     `json:"draft"`
	Versions []GraphVersion `json:"versions"`
}
type GraphPreview struct {
	Issues []GraphIssue `json:"issues"`
	Plan   *GraphPlan   `json:"plan"`
}
type PublishGraph struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
}
type PublishedGraph struct {
	Release   GraphVersion `json:"release"`
	Plan      GraphPlan    `json:"plan"`
	Available bool         `json:"available"`
}
