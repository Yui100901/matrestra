package device

import (
	"regexp"
)

// Diagnostics are a fixed, parameter-free vocabulary. A command is offered
// once, and requires a second, current authorization before its local read.
func DiagnosticCommand(command string) bool {
	return command == "kernel" || command == "disk" || command == "uptime"
}

type DiagnosticRequest struct {
	Mode   string            `json:"mode"`
	ID     string            `json:"id,omitempty"`
	Result *DiagnosticResult `json:"result,omitempty"`
}

type DiagnosticReply struct {
	ID       string `json:"id,omitempty"`
	Status   string `json:"status"`
	Command  string `json:"command,omitempty"`
	Deadline int64  `json:"deadline,omitempty"`
}

// Only typed readings can cross the device boundary. No raw output, paths,
// errors, arguments or scripts are carried by this operation.
type DiagnosticResult struct {
	Status  string   `json:"status"`
	Seconds *int64   `json:"seconds,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	System  string   `json:"system,omitempty"`
	Release string   `json:"release,omitempty"`
}

var numericRelease = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,8}){1,4}$`)
var diagnosticID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func (q DiagnosticRequest) Valid() bool {
	switch q.Mode {
	case "pull":
		return q.ID == "" && q.Result == nil
	case "start", "query":
		return diagnosticID.MatchString(q.ID) && q.Result == nil
	case "result":
		return diagnosticID.MatchString(q.ID) && q.Result != nil
	}
	return false
}

func (r DiagnosticResult) Valid(command string) bool {
	if !DiagnosticCommand(command) {
		return false
	}
	if r.Status != "success" {
		return (r.Status == "failed" || r.Status == "timeout") && r.Seconds == nil && r.Percent == nil && r.System == "" && r.Release == ""
	}
	switch command {
	case "kernel":
		return r.Seconds == nil && r.Percent == nil && (r.System == "linux" || r.System == "windows") && numericRelease.MatchString(r.Release)
	case "uptime":
		return r.Seconds != nil && *r.Seconds >= 0 && *r.Seconds <= 1<<40 && r.Percent == nil && r.System == "" && r.Release == ""
	case "disk":
		return r.Percent != nil && *r.Percent >= 0 && *r.Percent <= 100 && r.Seconds == nil && r.System == "" && r.Release == ""
	}
	return false
}
