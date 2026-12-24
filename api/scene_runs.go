package api

type SceneInvoke struct {
	Operation       OperationRef `json:"operation"`
	BindingRevision int64        `json:"bindingRevision"`
	InputsJSON      string       `json:"inputsJson"`
	Key             string       `json:"key"`
}

type SceneTarget struct {
	ID           string `json:"id"`
	NodeID       string `json:"nodeId"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Ordinal      int64  `json:"ordinal"`
	Action       string `json:"action"`
	State        string `json:"state"`
	Reason       string `json:"reason"`
	SentAt       int64  `json:"sentAt"`
	ReceivedAt   int64  `json:"receivedAt"`
	FinishedAt   int64  `json:"finishedAt"`
	Confirmation string `json:"confirmation"`
	ConfirmedAt  int64  `json:"confirmedAt"`
	LateOutcome  string `json:"lateOutcome"`
	Finding      string `json:"finding"`
}

type SceneCall struct {
	ID              string        `json:"id"`
	Parent          string        `json:"parent"`
	Operation       OperationRef  `json:"operation"`
	ProjectID       string        `json:"projectId"`
	Environment     string        `json:"environment"`
	BindingRevision int64         `json:"bindingRevision"`
	Source          string        `json:"source"`
	Kind            string        `json:"kind"`
	RunID           string        `json:"runId"`
	State           string        `json:"state"`
	Reason          string        `json:"reason"`
	Deadline        int64         `json:"deadline"`
	OutputsJSON     string        `json:"outputsJson"`
	Targets         []SceneTarget `json:"targets"`
}

type SceneInvocation struct {
	ID         string      `json:"id"`
	Source     string      `json:"source"`
	AppID      string      `json:"appId"`
	Subject    string      `json:"subject"`
	EventID    string      `json:"eventId"`
	State      string      `json:"state"`
	Reason     string      `json:"reason"`
	AcceptedAt int64       `json:"acceptedAt"`
	FinishedAt int64       `json:"finishedAt"`
	Calls      []SceneCall `json:"calls"`
}

type SceneHistory struct {
	InstanceID string `json:"instanceId"`
	Before     int64  `json:"before"`
}

type ScenePage struct {
	Items []SceneInvocation `json:"items"`
	Next  int64             `json:"next"`
}
