package api

type ServerDockerConfig struct {
	ServerID    string `json:"serverId"`
	Revision    int64  `json:"revision"`
	Enabled     bool   `json:"enabled"`
	Socket      string `json:"socket"`
	RuntimeUser string `json:"runtimeUser"`
	Control     bool   `json:"control"`
	Images      bool   `json:"images"`
	Transfer    bool   `json:"transfer"`
	ProjectID   string `json:"projectId"`
}

type ServerDocker struct {
	CanWriteArchive bool               `json:"canWriteArchive,omitempty"`
	CanArchive      bool               `json:"canArchive"`
	Config          ServerDockerConfig `json:"config"`
	Engine          string             `json:"engine"`
	Platform        string             `json:"platform"`
	User            string             `json:"user"`
	Fingerprint     string             `json:"fingerprint"`
	CanBind         bool               `json:"canBind"`
	CanControl      bool               `json:"canControl"`
	CanImage        bool               `json:"canImage"`
	Ready           bool               `json:"ready"`
	Target          ContainerTarget    `json:"target"`
	Preset          bool               `json:"preset"`
}

type ServerDockerReview struct {
	Config      ServerDockerConfig `json:"config"`
	Engine      string             `json:"engine"`
	Platform    string             `json:"platform"`
	User        string             `json:"user"`
	Fingerprint string             `json:"fingerprint"`
	Token       string             `json:"token"`
}

type ServerDockerQuery struct {
	ServerID string `json:"serverId"`
	ID       string `json:"id"`
	Offset   int    `json:"offset"`
}
