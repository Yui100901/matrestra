package api

type OpsSessionQuery struct {
	Run   string `json:"run"`
	After int    `json:"after"`
}
type OpsCommandStop struct {
	Run  string `json:"run"`
	Node string `json:"node,omitempty"`
}
type OpsStopReceipt struct {
	Accepted int `json:"accepted"`
}
type OpsSessionTarget struct {
	Node     string `json:"node"`
	Status   string `json:"status"`
	Stopping bool   `json:"stopping"`
	Exit     int    `json:"exit"`
}
type OpsEcho struct {
	Node   string `json:"node"`
	At     int64  `json:"at"`
	Output string `json:"output,omitempty"`
	Stderr string `json:"stderr,omitempty"`
}
type OpsSessionRound struct {
	ID      string `json:"id"`
	Command string `json:"command"`
	Preset  string `json:"preset,omitempty"`
	Count   int    `json:"count"`
	Status  string `json:"status"`
	At      int64  `json:"at"`
}
type OpsSessionBusy struct {
	Node string `json:"node"`
	Run  string `json:"run"`
}
type OpsCommandSession struct {
	Queued     bool               `json:"queued,omitempty"`
	Busy       []OpsSessionBusy   `json:"busy,omitempty"`
	Hold       string             `json:"hold,omitempty"`
	Session    string             `json:"session"`
	Run        string             `json:"run"`
	Status     string             `json:"status"`
	Definition OpsDefinition      `json:"definition"`
	Targets    []OpsSessionTarget `json:"targets"`
	Rounds     []OpsSessionRound  `json:"rounds"`
	After      int                `json:"after"`
	Echo       []OpsEcho          `json:"echo"`
	Limited    bool               `json:"limited"`
}
