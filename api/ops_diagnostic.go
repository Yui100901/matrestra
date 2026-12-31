package api

type OpsDiagnosticTarget struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	Channel      string `json:"channel"`
}

type OpsDiagnosticChange struct {
	RequestID string                `json:"requestId"`
	Command   string                `json:"command"`
	Targets   []OpsDiagnosticTarget `json:"targets"`
}

type OpsDiagnosticApply struct {
	Change OpsDiagnosticChange `json:"change"`
	Token  string              `json:"token"`
}

type OpsDiagnosticQuery struct {
	ID     string `json:"id"`
	NodeID string `json:"nodeId,omitempty"`
}

type OpsDiagnosticReceipt struct {
	OpsDiagnosticTarget
	ID              string `json:"id"`
	Name            string `json:"name"`
	Command         string `json:"command"`
	Member          string `json:"member"`
	Capability      int64  `json:"capability"`
	Generation      int64  `json:"generation"`
	PolicyRevision  int64  `json:"policyRevision"`
	BindingRevision int64  `json:"bindingRevision"`
	Status          string `json:"status"`
	Reason          string `json:"reason"`
	CreatedAt       int64  `json:"createdAt"`
	Deadline        int64  `json:"deadline"`
	Output          string `json:"output"`
}

type OpsDiagnosticPage struct {
	Ticket *Ticket                `json:"ticket,omitempty"`
	Items  []OpsDiagnosticReceipt `json:"items"`
}
