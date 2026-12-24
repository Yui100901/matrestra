package api

type AssistantAsk struct {
	Plan            *AssistantPlan    `json:"plan,omitempty"`
	Sources         []AssistantSource `json:"sources"`
	ContextRevision string            `json:"contextRevision"`
	SessionID       string            `json:"sessionId"`
	Revision        int64             `json:"revision"`
	RequestID       string            `json:"requestId"`
	Mode            string            `json:"mode"`
	Question        string            `json:"question"`
}

type AssistantSessionRef struct {
	ID string `json:"id"`
}

type AssistantTurn struct {
	Suggestion *AssistantDraft     `json:"suggestion,omitempty"`
	Citations  []AssistantCitation `json:"citations"`
	ID         string              `json:"id"`
	SessionID  string              `json:"sessionId"`
	Revision   int64               `json:"revision"`
	Mode       string              `json:"mode"`
	Question   string              `json:"question"`
	State      string              `json:"state"`
	Text       string              `json:"text"`
	Attempts   []AssistantAttempt  `json:"attempts"`
	CreatedAt  int64               `json:"createdAt"`
}
type AssistantSession struct {
	ID       string          `json:"id"`
	Revision int64           `json:"revision"`
	Turns    []AssistantTurn `json:"turns"`
}
