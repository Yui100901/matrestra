package api

type SystemUnit struct {
	Unit        string `json:"unit"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}
type SystemUnits struct {
	Items      []SystemUnit `json:"items"`
	CanControl bool         `json:"canControl"`
}
type UnitCommand struct {
	NodeID string `json:"nodeId"`
	Unit   string `json:"unit"`
	Action string `json:"action"`
}
type UnitApply struct {
	Command UnitCommand `json:"command"`
	Token   string      `json:"token"`
}
