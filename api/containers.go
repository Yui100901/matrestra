package api

// BinaryFile indicates an octet stream in the request or response body.
type BinaryFile struct{}

type ImageArchiveInput struct {
	Target ContainerTarget `json:"target"`
	File   BinaryFile      `json:"file"`
}

type ContainerTarget struct {
	ProjectID string `json:"projectId"`
	TargetID  string `json:"targetId"`
	Revision  int64  `json:"revision"`
}

type ContainerHost struct {
	ContainerTarget
	CanWriteArchive   bool   `json:"canWriteArchive,omitempty"`
	DisabledControl   bool   `json:"disabledControl,omitempty"`
	DisabledImages    bool   `json:"disabledImages,omitempty"`
	DisabledTransfer  bool   `json:"disabledTransfer,omitempty"`
	Name              string `json:"name"`
	Stage             string `json:"stage"`
	Fingerprint       string `json:"fingerprint"`
	Platform          string `json:"platform"`
	Engine            string `json:"engine"`
	PolicyRevision    int64  `json:"policyRevision"`
	CredentialVersion int64  `json:"credentialVersion"`
	Registry          string `json:"registry"`
	RegistryVersion   int64  `json:"registryVersion"`
}

type ContainerMount struct {
	SourceName  string `json:"sourceName"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Destination string `json:"destination"`
	Access      string `json:"access"`
}

// ContainerConfig exposes configuration keys and display-safe metadata only.
type ContainerConfig struct {
	ImageRef        string   `json:"imageRef"`
	Project         string   `json:"project"`
	Service         string   `json:"service"`
	Entry           string   `json:"entry"`
	PortBindings    []string `json:"portBindings"`
	Networks        []string `json:"networks"`
	Environment     []string `json:"environment"`
	Labels          []string `json:"labels"`
	TTY             bool     `json:"tty"`
	OpenStdin       bool     `json:"openStdin"`
	Memory          int64    `json:"memory"`
	NanoCPUs        int64    `json:"nanoCpus"`
	Healthcheck     bool     `json:"healthcheck"`
	RestartMaxRetry int      `json:"restartMaxRetry,omitempty"`
	Blocked         string   `json:"blocked"`
}

type ContainerItem struct {
	Standalone   bool             `json:"standalone,omitempty"`
	Config       *ContainerConfig `json:"config,omitempty"`
	Ports        []string         `json:"ports"`
	RestartCount int              `json:"restartCount"`
	StartedAt    int64            `json:"startedAt"`
	FinishedAt   int64            `json:"finishedAt"`
	ExitCode     int              `json:"exitCode"`
	AutoRemove   bool             `json:"autoRemove"`
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Image        string           `json:"image"`
	State        string           `json:"state"`
	Health       string           `json:"health"`
	User         string           `json:"user"`
	WorkingDir   string           `json:"workingDir"`
	Network      string           `json:"network"`
	Restart      string           `json:"restart"`
	ReadOnly     bool             `json:"readOnly"`
	Privileged   bool             `json:"privileged"`
	Arguments    int              `json:"arguments"`
	Environment  int              `json:"environment"`
	Mounts       []ContainerMount `json:"mounts"`
}

type ContainerImage struct {
	References []string `json:"references,omitempty"`
	Protected  bool     `json:"protected,omitempty"`
	Layers     []string `json:"layers,omitempty"`
	Size       int64    `json:"size"`
	CreatedAt  int64    `json:"createdAt"`
	ID         string   `json:"id"`
	Platform   string   `json:"platform"`
	Tags       []string `json:"tags"`
	Digests    []string `json:"digests"`
}

type ContainerVolume struct {
	References []string `json:"references,omitempty"`
	Managed    bool     `json:"managed,omitempty"`
	Identity   string   `json:"identity,omitempty"`
	Protected  bool     `json:"protected,omitempty"`
	Name       string   `json:"name"`
	Driver     string   `json:"driver"`
	Local      bool     `json:"local"`
}

type DockerNetwork struct {
	Name    string   `json:"name"`
	Driver  string   `json:"driver"`
	Subnets []string `json:"subnets"`
}

type DockerUsage struct {
	ID         string `json:"id"`
	Bytes      int64  `json:"bytes"`
	References int64  `json:"references"`
	Shared     int64  `json:"shared"`
}

type DockerReport struct {
	Version     string          `json:"version"`
	ObservedAt  int64           `json:"observedAt"`
	Networks    []DockerNetwork `json:"networks"`
	Images      []DockerUsage   `json:"images"`
	Volumes     []DockerUsage   `json:"volumes"`
	Unavailable []string        `json:"unavailable"`
}

type ContainerInventory struct {
	Report     *DockerReport     `json:"report,omitempty"`
	Host       ContainerHost     `json:"host"`
	Containers []ContainerItem   `json:"containers"`
	Images     []ContainerImage  `json:"images"`
	Volumes    []ContainerVolume `json:"volumes"`
}

type ContainerRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
}

type ContainerRecreation struct {
	Original      string   `json:"original"`
	PreviousImage string   `json:"previousImage"`
	BackupName    string   `json:"backupName"`
	Candidate     string   `json:"candidate"`
	CandidateName string   `json:"candidateName"`
	Running       bool     `json:"running"`
	Restored      bool     `json:"restored"`
	Ports         []string `json:"ports"`
	Networks      []string `json:"networks"`
}

// DockerfileReceipt contains only relative paths, digests and structured
// progress. No command, context bytes or raw daemon output are returned.
type DockerfileReceipt struct {
	Arguments     []string `json:"arguments,omitempty"`
	Context       string   `json:"context"`
	Dockerfile    string   `json:"dockerfile"`
	ContextDigest string   `json:"contextDigest"`
	FileDigest    string   `json:"fileDigest"`
	Entries       int      `json:"entries"`
	Log           []string `json:"log"`
}

type ContainerOperation struct {
	Registration *ImageRegistration `json:"registration,omitempty"`
	Compose      *ComposeRelease    `json:"compose,omitempty"`
	ContainerRef
	Dockerfile    *DockerfileReceipt    `json:"dockerfile,omitempty"`
	Transfer      *ImageTransferReceipt `json:"transfer,omitempty"`
	BatchID       string                `json:"batchId,omitempty"`
	Recreation    *ContainerRecreation  `json:"recreation,omitempty"`
	ArtifactID    string                `json:"artifactId,omitempty"`
	Create        *ContainerCreate      `json:"create,omitempty"`
	BeforeState   string                `json:"beforeState,omitempty"`
	AfterState    string                `json:"afterState,omitempty"`
	OriginHost    string                `json:"originHost"`
	OriginEngine  string                `json:"originEngine"`
	OriginName    string                `json:"originName"`
	Host          ContainerHost         `json:"host"`
	Kind          string                `json:"kind"`
	State         string                `json:"state"`
	Reason        string                `json:"reason"`
	Comment       string                `json:"comment"`
	Applicant     string                `json:"applicant"`
	Approver      string                `json:"approver"`
	ContainerID   string                `json:"containerId"`
	Name          string                `json:"name"`
	Image         string                `json:"image"`
	Manifest      string                `json:"manifest"`
	RegistryTag   string                `json:"registryTag"`
	Stop          bool                  `json:"stop"`
	Configuration string                `json:"configuration"`
	Health        string                `json:"health"`
	Mounts        []ContainerMount      `json:"mounts"`
	PackageID     string                `json:"packageId"`
	Digest        string                `json:"digest"`
	Bytes         int64                 `json:"bytes"`
	RunID         string                `json:"runId"`
	CreatedAt     int64                 `json:"createdAt"`
	ExpiresAt     int64                 `json:"expiresAt"`
	FinishedAt    int64                 `json:"finishedAt"`
	Outcome       string                `json:"outcome"`
	Actions       []string              `json:"actions"`
}

type ContainerQuery struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
}

type ContainerPage struct {
	CanControl bool                 `json:"canControl"`
	Targets    []ContainerHost      `json:"targets"`
	Items      []ContainerOperation `json:"items"`
	More       bool                 `json:"more"`
	CanCapture bool                 `json:"canCapture"`
	CanRestore bool                 `json:"canRestore"`
	CanImage   bool                 `json:"canImage"`
}

// ContainerCreate is accepted for the create action only. Operation replies
// contain environment variable names, never their values.
type ContainerCreate struct {
	Start       bool     `json:"start"`
	Ports       []string `json:"ports"`
	Volumes     []string `json:"volumes"`
	Environment []string `json:"environment"`
}

type ContainerPreview struct {
	Location       *RuntimeLocation `json:"location,omitempty"`
	VolumeIdentity string           `json:"volumeIdentity,omitempty"`
	BatchID        string           `json:"batchId,omitempty"`
	Create         *ContainerCreate `json:"create,omitempty"`
	Image          string           `json:"image,omitempty"`
	Tag            string           `json:"tag,omitempty"`
	Manifest       string           `json:"manifest,omitempty"`
	Target         ContainerTarget  `json:"target"`
	Kind           string           `json:"kind"`
	ContainerID    string           `json:"containerId"`
	PackageID      string           `json:"packageId"`
	Name           string           `json:"name"`
	Reason         string           `json:"reason"`
}

type ContainerDecision struct {
	ContainerRef
	Action  string `json:"action"`
	Comment string `json:"comment"`
}

type ContainerImpact struct {
	RequiresProof bool   `json:"requiresProof"`
	User          string `json:"user,omitempty"`
}

type ContainerReview struct {
	Change ContainerDecision `json:"change"`
	Proof  Proof             `json:"proof,omitempty"`
}

type ContainerApply struct {
	Change ContainerDecision `json:"change"`
	Token  string            `json:"token,omitempty"`
}

type RegistryQuery struct {
	PolicyRevision int64           `json:"policyRevision,omitempty"`
	Target         ContainerTarget `json:"target"`
	Tag            string          `json:"tag"`
}

type RegistryPin struct {
	Digest   string `json:"digest"`
	Platform string `json:"platform"`
}
