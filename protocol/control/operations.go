package control

import "encoding/json"

// Field contains the public part of a scalar contract. The platform narrows
// this to the exact ranges and choices allowed by the grant.
type Field struct {
	Key       string   `json:"key"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Unit      string   `json:"unit,omitempty"`
	Minimum   *float64 `json:"minimum,omitempty"`
	Maximum   *float64 `json:"maximum,omitempty"`
	MaxLength int      `json:"maxLength,omitempty"`
	Choices   []string `json:"choices,omitempty"`
}

type Operation struct {
	Key            string  `json:"key"`
	Version        int64   `json:"version"`
	Name           string  `json:"name"`
	TimeoutSeconds int64   `json:"timeoutSeconds"`
	Inputs         []Field `json:"inputs"`
	Outputs        []Field `json:"outputs"`
}

type Catalog struct {
	InstanceID string      `json:"instanceId"`
	Operations []Operation `json:"operations"`
}

// Accepted acknowledges a durable request, not delivery or execution.
type Accepted struct {
	ID         string `json:"id"`
	StatusURL  string `json:"statusUrl"`
	AcceptedAt int64  `json:"acceptedAt"`
}

// Target is local to a role in the root instance. All timestamps use Unix
// milliseconds. The ordinal is one-based and is stable for this binding.
type Target struct {
	Role         string `json:"role"`
	Index        int64  `json:"index"`
	State        string `json:"state"`
	Reason       string `json:"reason,omitempty"`
	SentAt       int64  `json:"sentAt,omitempty"`
	ReceivedAt   int64  `json:"receivedAt,omitempty"`
	FinishedAt   int64  `json:"finishedAt,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
	ConfirmedAt  int64  `json:"confirmedAt,omitempty"`
	LateOutcome  string `json:"lateOutcome,omitempty"`
}

type Invocation struct {
	ID         string                     `json:"id"`
	InstanceID string                     `json:"instanceId"`
	Key        string                     `json:"key"`
	Version    int64                      `json:"version"`
	State      string                     `json:"state"`
	Reason     string                     `json:"reason,omitempty"`
	AcceptedAt int64                      `json:"acceptedAt"`
	Deadline   int64                      `json:"deadline"`
	FinishedAt int64                      `json:"finishedAt,omitempty"`
	Outputs    map[string]json.RawMessage `json:"outputs"`
	Targets    []Target                   `json:"targets"`
}
