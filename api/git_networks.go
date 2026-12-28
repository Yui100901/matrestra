package api

type GitNetworks struct {
	Revision  int64    `json:"revision"`
	Networks  []string `json:"networks"`
	Installed []string `json:"installed"`
}
type GitNetworkChange struct {
	Revision int64    `json:"revision"`
	Networks []string `json:"networks"`
	Token    string   `json:"token,omitempty"`
}
type GitNetworkSource struct {
	Name    string `json:"name"`
	Project string `json:"project"`
	Address string `json:"address"`
	Effect  string `json:"effect"`
}
type GitNetworkImpact struct {
	Networks []string           `json:"networks"`
	Added    []string           `json:"added"`
	Removed  []string           `json:"removed"`
	Overlaps []string           `json:"overlaps"`
	Sources  []GitNetworkSource `json:"sources"`
	Token    string             `json:"token"`
}
