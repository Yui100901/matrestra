package api

// Sample contracts are for UI layout tests only. They describe no production
// endpoint. The Vite production entry cannot import the sample adapter.
type SamplePermission struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Label string `json:"label"`
	Risk  bool   `json:"risk"`
}
type SampleScope struct {
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Node        string `json:"node"`
}
type SampleRole struct {
	Name        string      `json:"name"`
	Revision    int         `json:"revision"`
	Permissions []string    `json:"permissions"`
	Scope       SampleScope `json:"scope"`
}
type SampleLicense struct {
	ID       string `json:"id"`
	Product  string `json:"product"`
	Owner    string `json:"owner"`
	Seats    int    `json:"seats"`
	Revision int    `json:"revision"`
	Expires  string `json:"expires"`
}
type SampleNode struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Timeout int    `json:"timeout"`
}
type SampleWorkspace struct {
	Permissions []SamplePermission `json:"permissions"`
	Scopes      []SampleScope      `json:"scopes"`
	Role        SampleRole         `json:"role"`
	Licenses    []SampleLicense    `json:"licenses"`
	Nodes       []SampleNode       `json:"nodes"`
}
