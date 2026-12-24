package device

import (
	"bytes"
	"encoding/json"
)

// ActionRef binds a business response to one attempt. These identifiers
// are assigned by the server. The authenticated sender never chooses a route.
type ActionRef struct {
	OperationID string `json:"operationId"`
	Target      string `json:"target"`
	Attempt     string `json:"attempt"`
	Generation  int64  `json:"generation"`
}

func (r ActionRef) Valid() bool {
	return identifier.MatchString(r.OperationID) && identifier.MatchString(r.Target) && identifier.MatchString(r.Attempt) && r.Generation > 0
}

// Command is a single-use instruction. A query only returns ActionState,
// never another executable copy of the command.
type Command struct {
	ActionRef
	DeviceID   string          `json:"deviceId"`
	Capability int64           `json:"capability"`
	Action     string          `json:"action"`
	Inputs     json.RawMessage `json:"inputs"`
	Deadline   int64           `json:"deadline"`
}

const MaxActionValues = 12 << 10

func ActionValues(v json.RawMessage) bool {
	if len(v) == 0 || len(v) > MaxActionValues || !json.Valid(v) {
		return false
	}
	var obj map[string]json.RawMessage
	if bytes.TrimSpace(v)[0] != '{' || Decode(v, &obj) != nil {
		return false
	}
	// encoding/json escapes HTML-sensitive characters when embedding a raw
	// value. Reserve room for that representation before a send is recorded.
	encoded, err := json.Marshal(v)
	return err == nil && len(encoded) <= MaxActionValues
}

func (v Command) Valid() bool {
	return v.ActionRef.Valid() && identifier.MatchString(v.DeviceID) && v.Capability > 0 && observationKey.MatchString(v.Action) && v.Deadline > 0 && ActionValues(v.Inputs)
}

type Execution struct {
	Outcome string          `json:"outcome"`
	Outputs json.RawMessage `json:"outputs,omitempty"`
}

func (e Execution) Valid() bool {
	switch e.Outcome {
	case "succeeded":
		return ActionValues(e.Outputs)
	case "failed", "unknown":
		return len(e.Outputs) == 0
	}
	return false
}

type ActionResult struct {
	ActionRef
	Execution
}

type ActionRequest struct {
	Mode        string        `json:"mode"`
	OperationID string        `json:"operationId,omitempty"`
	Received    *ActionRef    `json:"received,omitempty"`
	Result      *ActionResult `json:"result,omitempty"`
}

func (q ActionRequest) Valid() bool {
	switch q.Mode {
	case "pull":
		return q.OperationID == "" && q.Received == nil && q.Result == nil
	case "query":
		return identifier.MatchString(q.OperationID) && q.Received == nil && q.Result == nil
	case "received":
		return q.OperationID == "" && q.Received != nil && q.Received.Valid() && q.Result == nil
	case "result":
		return q.OperationID == "" && q.Received == nil && q.Result != nil && q.Result.ActionRef.Valid() && q.Result.Execution.Valid()
	}
	return false
}

// ActionState is the server's current decision. Neither a protocol-level
// acknowledgement nor State=="received" establishes business success.
type ActionState struct {
	OperationID  string `json:"operationId"`
	State        string `json:"state"`
	Confirmation string `json:"confirmation"`
}

func (v ActionState) Valid(id string) bool {
	if v.OperationID != id || !identifier.MatchString(id) {
		return false
	}
	switch v.State {
	case "queued", "sent", "received", "failed", "blocked", "unknown", "cancelled":
		return v.Confirmation == "pending" || v.Confirmation == "none"
	case "succeeded":
		return v.Confirmation == "pending" || v.Confirmation == "confirmed" || v.Confirmation == "superseded" || v.Confirmation == "none"
	}
	return false
}

type ActionReply struct {
	Command *Command     `json:"command,omitempty"`
	Status  *ActionState `json:"status,omitempty"`
}
