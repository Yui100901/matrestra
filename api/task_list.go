package api

// TaskSummary contains only a pointer and progress. A source module must
// resolve the viewer's own current scope again before opening the detail.
type TaskSummary struct {
	Batch     *BatchProgress `json:"batch,omitempty"`
	ID        string         `json:"id"`
	Object    string         `json:"object"`
	Name      string         `json:"name"`
	Actor     string         `json:"actor"`
	Status    string         `json:"status"`
	State     string         `json:"state"`
	UpdatedAt int64          `json:"updatedAt"`
}

type TaskQuery struct {
	State  string `json:"state"`
	Before int64  `json:"before"`
	ID     string `json:"id"`
}

type TaskPage struct {
	Items []TaskSummary `json:"items"`
	More  bool          `json:"more"`
}

type ProjectBuildRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}
