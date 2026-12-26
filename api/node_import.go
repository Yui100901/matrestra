package api

// Content is a bounded base64-encoded UTF-8 table or single-sheet XLSX.
// It is used only for the current request, not retained as an attachment.
type NodeTable struct {
	Source  string `json:"source"`
	Format  string `json:"format"`
	Content string `json:"content"`
}
type NodeImportRow struct {
	Referenced bool   `json:"referenced,omitempty"`
	Frozen     bool   `json:"frozen,omitempty"`
	Line       int    `json:"line"`
	Action     string `json:"action"`
	Column     string `json:"column"`
	Problem    string `json:"problem"`
	Key        string `json:"key"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prior      string `json:"prior"`
	Revision   int64  `json:"revision"`
	TypeID     string `json:"typeId"`
	Version    int64  `json:"version"`
}
type NodeSelection struct {
	Table NodeTable `json:"table"`
	Lines []int     `json:"lines"`
}
type NodeImportReview struct {
	Selection NodeSelection `json:"selection"`
	Proof     Proof         `json:"proof,omitempty"`
}
type NodeImportApply struct {
	Selection NodeSelection `json:"selection"`
	Token     string        `json:"token"`
}
type NodeImportReport struct {
	ID     string          `json:"id"`
	Source string          `json:"source"`
	At     int64           `json:"at"`
	Rows   []NodeImportRow `json:"rows"`
}
type NodeTableExport struct {
	IDs []string `json:"ids"`
}
