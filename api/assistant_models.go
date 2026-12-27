package api

type AssistantModel struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	Host      string `json:"host"`
	Target    string `json:"target"`
	TimeoutMS int    `json:"timeoutMs"`
}

type AssistantOrder struct {
	Revision int64    `json:"revision"`
	Catalog  string   `json:"catalog"`
	IDs      []string `json:"ids"`
	BudgetMS int      `json:"budgetMs"`
}
type AssistantAttempt struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	DurationMS int64  `json:"durationMs"`
}
type AssistantModels struct {
	Available []AssistantModel `json:"available"`
	Catalog   string           `json:"catalog"`
	State     string           `json:"state"`
	Order     AssistantOrder   `json:"order"`
}
type AssistantOrderReview struct {
	Order AssistantOrder `json:"order"`
	Proof Proof          `json:"proof,omitempty"`
}
type AssistantOrderImpact struct {
	Current       []AssistantModel `json:"current"`
	Next          []AssistantModel `json:"next"`
	BudgetMS      int              `json:"budgetMs"`
	RequiresProof bool             `json:"requiresProof"`
}
type AssistantOrderApply struct {
	Order AssistantOrder `json:"order"`
	Token string         `json:"token"`
}
