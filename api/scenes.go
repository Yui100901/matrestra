package api

type SceneRole struct {
	Key        string   `json:"key"`
	TypeID     string   `json:"typeId"`
	Capability int64    `json:"capability"`
	Count      int64    `json:"count"`
	Fields     []string `json:"fields"`
}

type SceneTemplate struct {
	ID        string      `json:"id"`
	ProjectID string      `json:"projectId"`
	Name      string      `json:"name"`
	Version   int64       `json:"version"`
	Roles     []SceneRole `json:"roles"`
	Inputs    []FieldSpec `json:"inputs"`
	Outputs   []FieldSpec `json:"outputs"`
}

type SceneBinding struct {
	Role           string `json:"role"`
	Reference      string `json:"reference"`
	Target         string `json:"target"`
	TargetRevision int64  `json:"targetRevision"`
	Entry          string `json:"entry"`
}

type SceneInstance struct {
	ID              string         `json:"id"`
	ProjectID       string         `json:"projectId"`
	Environment     string         `json:"environment"`
	Name            string         `json:"name"`
	TemplateID      string         `json:"templateId"`
	TemplateVersion int64          `json:"templateVersion"`
	Revision        int64          `json:"revision"`
	Bindings        []SceneBinding `json:"bindings"`
	Disabled        bool           `json:"disabled"`
}

type OperationRef struct {
	InstanceID string `json:"instanceId"`
	Key        string `json:"key"`
	Version    int64  `json:"version"`
}

type SceneArgument struct {
	Key         string `json:"key"`
	From        string `json:"from"`
	LiteralJSON string `json:"literalJson"`
}

type SceneEffect struct {
	End    string          `json:"end"`
	Role   string          `json:"role"`
	Action string          `json:"action"`
	Inputs []SceneArgument `json:"inputs"`
}

type SceneChild struct {
	End       string          `json:"end"`
	Operation OperationRef    `json:"operation"`
	Inputs    []SceneArgument `json:"inputs"`
}

type SceneTrigger struct {
	Role  string `json:"role"`
	Field string `json:"field"`
	Kind  string `json:"kind"`
}

type SceneOperation struct {
	Ref             OperationRef  `json:"ref"`
	Name            string        `json:"name"`
	BindingRevision int64         `json:"bindingRevision"`
	Source          string        `json:"source"`
	CallerProject   string        `json:"callerProject"`
	Kind            string        `json:"kind"`
	Entry           string        `json:"entry"`
	GraphID         string        `json:"graphId"`
	GraphVersion    int64         `json:"graphVersion"`
	Trigger         *SceneTrigger `json:"trigger"`
	Inputs          []FieldSpec   `json:"inputs"`
	Outputs         []FieldSpec   `json:"outputs"`
	Effects         []SceneEffect `json:"effects"`
	Children        []SceneChild  `json:"children"`
	TimeoutSeconds  int64         `json:"timeoutSeconds"`
	Concurrency     int64         `json:"concurrency"`
	MaxExpanded     int64         `json:"maxExpanded"`
	Disabled        bool          `json:"disabled"`
}

// SceneAccess describes controls for one already-visible instance.
// It never substitutes for the operation's transactional authorization.
type SceneAccess struct {
	InstanceID string `json:"instanceId"`
	Publish    bool   `json:"publish"`
	Disable    bool   `json:"disable"`
	Run        bool   `json:"run"`
}
type SceneCatalog struct {
	CanDefine  bool             `json:"canDefine"`
	CanBind    bool             `json:"canBind"`
	Access     []SceneAccess    `json:"access"`
	Templates  []SceneTemplate  `json:"templates"`
	Instances  []SceneInstance  `json:"instances"`
	Operations []SceneOperation `json:"operations"`
	Devices    bool             `json:"devices"`
	Flows      bool             `json:"flows"`
}

type SceneChange struct {
	Action    string          `json:"action"`
	Template  *SceneTemplate  `json:"template"`
	Instance  *SceneInstance  `json:"instance"`
	Operation *SceneOperation `json:"operation"`
	Ref       *OperationRef   `json:"ref"`
}

type SceneImpact struct {
	Confirmation bool           `json:"confirmation"`
	Verification bool           `json:"verification"`
	Next         SceneChange    `json:"next"`
	Previous     *SceneChange   `json:"previous"`
	Added        []SceneBinding `json:"added"`
	Removed      []SceneBinding `json:"removed"`
	Affected     []OperationRef `json:"affected"`
}

type SceneReview struct {
	Change SceneChange `json:"change"`
	Proof  Proof       `json:"proof,omitempty"`
}

type SceneApply struct {
	Change    SceneChange `json:"change"`
	Token     string      `json:"token,omitempty"`
	RequestID string      `json:"requestId,omitempty"`
}
