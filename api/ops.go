package api

type OpsRef struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type OpsDefinition struct {
	OpsRef
	RestoreRun string           `json:"restoreRun,omitempty"`
	SnapshotID string           `json:"snapshotId,omitempty"`
	Segment    *OpsGroupSegment `json:"segment,omitempty"`
	Name       string           `json:"name"`
	Nodes      []string         `json:"nodes"`
	Batches    []int            `json:"batches"`
	Threshold  int              `json:"threshold"`
	Kind       string           `json:"kind"`
	Command    string           `json:"command"`
	Preset     string           `json:"preset,omitempty"`
	Path       string           `json:"path"`
	Content    string           `json:"content"`
	Validation string           `json:"validation,omitempty"`
	Baseline   string           `json:"baseline"`
	Cron       string           `json:"cron"`
	Zone       string           `json:"zone"`
	Missed     string           `json:"missed"`
}
type OpsFileSource struct {
	Mode      string `json:"mode"`
	Run       OpsRef `json:"run"`
	Path      string `json:"path"`
	Reference string `json:"reference,omitempty"`
}
type OpsFileAction struct {
	Node   string `json:"node"`
	Mode   string `json:"mode"`
	Reason string `json:"reason"`
}
type OpsChange struct {
	Session     string         `json:"session,omitempty"`
	FileSource  *OpsFileSource `json:"fileSource,omitempty"`
	SavedTarget *OpsRef        `json:"savedTarget,omitempty"`
	RequestID   string         `json:"requestId,omitempty"`
	Action      string         `json:"action"`
	Definition  OpsDefinition  `json:"definition"`
	Run         OpsRef         `json:"run"`
	Node        string         `json:"node"`
	Outcome     string         `json:"outcome"`
	Evidence    string         `json:"evidence"`
}
type OpsTarget struct {
	SourceDigest      string   `json:"sourceDigest,omitempty"`
	RestoreDigest     string   `json:"restoreDigest,omitempty"`
	Node              string   `json:"node"`
	Name              string   `json:"name"`
	SSHUser           string   `json:"sshUser,omitempty"`
	NodeRevision      int64    `json:"nodeRevision"`
	BindingRevision   int64    `json:"bindingRevision"`
	CredentialVersion int64    `json:"credentialVersion"`
	Batch             int      `json:"batch"`
	Services          []string `json:"services"`
	Plans             []string `json:"plans"`
	Before            string   `json:"before"`
	Changed           bool     `json:"changed"`
}
type OpsGroupRequest struct {
	RoundID    string   `json:"roundId,omitempty"`
	Nodes      []string `json:"nodes,omitempty"`
	Command    string   `json:"command,omitempty"`
	Preset     string   `json:"preset,omitempty"`
	SnapshotID string   `json:"snapshotId"`
	Kind       string   `json:"kind"`
	Scheduled  bool     `json:"scheduled"`
}
type OpsCandidate struct {
	Node         string `json:"node"`
	Name         string `json:"name"`
	NodeRevision int64  `json:"nodeRevision"`
	Reason       string `json:"reason,omitempty"`
	DuplicateOf  string `json:"duplicateOf,omitempty"`
}

// A segment is a complete slice of a single authorized expansion. RoundID
// is the first manual run ID when explicitly continuing its other segments.
type OpsGroupSegment struct {
	GroupID  string `json:"groupId"`
	RoundID  string `json:"roundId,omitempty"`
	Index    int    `json:"index"`
	Count    int    `json:"count"`
	Size     int    `json:"size"`
	Eligible int    `json:"eligible"`
	Stamp    string `json:"stamp"`
}
type OpsGroupSubmission struct {
	Index int        `json:"index"`
	Run   OpsSummary `json:"run"`
}
type OpsExpansion struct {
	Segments  []OpsGroupSegment    `json:"segments,omitempty"`
	Submitted []OpsGroupSubmission `json:"submitted,omitempty"`
	Commands  []OpsCommand         `json:"commands,omitempty"`
	Group     string               `json:"group"`
	Revision  int64                `json:"revision"`
	Targets   []OpsCandidate       `json:"targets"`
	Excluded  []OpsCandidate       `json:"excluded"`
	TooMany   bool                 `json:"tooMany"`
}
type OpsSchedule struct {
	Name   string   `json:"name"`
	Nodes  []string `json:"nodes"`
	Cron   string   `json:"cron"`
	Zone   string   `json:"zone"`
	Missed string   `json:"missed"`
}

// OpsTiming is read-only. Previewing the next occurrences never inspects a host.
// Cron uses the same format as OpsDefinition: five cron fields, @every Ns
// (elapsed seconds from save), or @once YYYY-MM-DDTHH:MM in the given zone.
type OpsTiming struct {
	Cron string `json:"cron"`
	Zone string `json:"zone"`
}
type OpsOccurrences struct {
	Starts []int64 `json:"starts"`
}

// OpsVersion describes a saved definition. A one-off run may override a
// definition and does not create a version. Imported plans have no save time.
type OpsVersion struct {
	OpsRef
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Targets   int    `json:"targets"`
	Scheduled bool   `json:"scheduled"`
	CreatedAt int64  `json:"createdAt"`
}

// For older pages, send the last visible revision as the exclusive cursor.
type OpsVersionPage struct {
	Items []OpsVersion `json:"items"`
	More  bool         `json:"more"`
}

type OpsAffectedRun struct {
	OpsRef
	Name         string   `json:"name"`
	PlanRevision int64    `json:"planRevision"`
	Status       string   `json:"status"`
	Nodes        []string `json:"nodes"`
}
type OpsPreview struct {
	// Prospective command-session receipt. Its existence still requires a successful apply.
	ExpectedRunID        string           `json:"expectedRunId,omitempty"`
	FileSource           *OpsFileSource   `json:"fileSource,omitempty"`
	RequiresConfirmation bool             `json:"requiresConfirmation"`
	Affected             []OpsAffectedRun `json:"affected,omitempty"`
	PlanRevision         int64            `json:"planRevision,omitempty"`
	RequiresProof        bool             `json:"requiresProof"`
	Previous             *OpsSchedule     `json:"previous,omitempty"`
	Replacement          *OpsPlan         `json:"replacement,omitempty"`
	Run                  *OpsRef          `json:"run,omitempty"`
	Outcome              string           `json:"outcome,omitempty"`
	Evidence             string           `json:"evidence,omitempty"`
	Excluded             []OpsCandidate   `json:"excluded,omitempty"`
	ID                   string           `json:"id"`
	Action               string           `json:"action"`
	Definition           OpsDefinition    `json:"definition"`
	Targets              []OpsTarget      `json:"targets"`
	ExpiresAt            int64            `json:"expiresAt"`
}
type OpsReview struct {
	ID    string `json:"id"`
	Proof Proof  `json:"proof,omitempty"`
}
type OpsApply struct {
	ID    string `json:"id"`
	Token string `json:"token,omitempty"`
}
type OpsReceipt struct {
	PlanID string `json:"planId"`
	RunID  string `json:"runId"`
}
type OpsPlan struct {
	Definition   OpsDefinition `json:"definition"`
	Member       string        `json:"member"`
	NextAt       int64         `json:"nextAt"`
	EarlierPause *OpsRef       `json:"earlierPause,omitempty"`
}
type OpsResult struct {
	Backup     bool   `json:"backup,omitempty"`
	Node       string `json:"node"`
	Batch      int    `json:"batch"`
	Status     string `json:"status"`
	Attempt    int    `json:"attempt"`
	Exit       int    `json:"exit"`
	Retryable  bool   `json:"retryable"`
	Output     string `json:"output"`
	Stderr     string `json:"stderr,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Before     string `json:"before"`
	After      string `json:"after"`
	Changed    bool   `json:"changed"`
	Evidence   string `json:"evidence"`
}
type OpsSummary struct {
	OpsRef
	CommandStops int    `json:"commandStops,omitempty"`
	Session      string `json:"session,omitempty"`
	HostNode     string `json:"hostNode,omitempty"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Status       string `json:"status"`
	StartedAt    int64  `json:"startedAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	Member       string `json:"member"`
	Failed       int    `json:"failed"`
	Unconfirmed  int    `json:"unconfirmed"`
	Pending      int    `json:"pending"`
	Stopped      int    `json:"stopped,omitempty"`
	PlanID       string `json:"planId"`
	Due          int64  `json:"due"`
}
type OpsDetail struct {
	OutputHidden bool             `json:"outputHidden,omitempty"`
	FileActions  []OpsFileAction  `json:"fileActions,omitempty"`
	FileSource   *OpsFileSource   `json:"fileSource,omitempty"`
	Host         *OpsHostIdentity `json:"host,omitempty"`
	Summary      OpsSummary       `json:"summary"`
	Definition   OpsDefinition    `json:"definition"`
	Targets      []OpsTarget      `json:"targets"`
	Results      []OpsResult      `json:"results"`
	History      []OpsResult      `json:"history"`
}
type OpsTick struct {
	Revision int64  `json:"revision,omitempty"`
	PlanID   string `json:"planId"`
	Name     string `json:"name"`
	Due      int64  `json:"due"`
	At       int64  `json:"at"`
	Status   string `json:"status"`
	RunID    string `json:"runId"`
}
type OpsTickQuery struct {
	Plan   OpsRef `json:"plan"`
	Before int64  `json:"before"`
}
type OpsTickPage struct {
	Items []OpsTick `json:"items"`
	More  bool      `json:"more"`
}
type OpsPlanQuery struct {
	Plan   OpsRef `json:"plan"`
	Before int64  `json:"before"`
	ID     string `json:"id"`
}
type OpsPlanPage struct {
	Items []OpsSummary `json:"items"`
	More  bool         `json:"more"`
}

// OpsSavedTarget is a personal selection rule, never a dispatch request.
// Every use resolves to explicit live nodes before the ordinary preflight.
type OpsSavedTarget struct {
	OpsRef
	Confirmed             []string `json:"confirmed,omitempty"`
	ConfirmedAt           int64    `json:"confirmedAt,omitempty"`
	ComparisonUnavailable bool     `json:"comparisonUnavailable,omitempty"`
	Name                  string   `json:"name"`
	Tags                  []string `json:"tags"`
	Include               []string `json:"include"`
	Exclude               []string `json:"exclude"`
	RequestID             string   `json:"requestId,omitempty"`
	Remove                bool     `json:"remove,omitempty"`
}

type OpsPage struct {
	SavedTargets []OpsSavedTarget `json:"savedTargets,omitempty"`
	Plans        []OpsPlan        `json:"plans"`
	Runs         []OpsSummary     `json:"runs"`
	// Latest visible batch for each visible plan missing from the recent runs.
	EarlierRuns []OpsSummary `json:"earlierRuns,omitempty"`
	Ticks       []OpsTick    `json:"ticks"`
	Commands    []string     `json:"commands"`
	Lifecycle   bool         `json:"lifecycle"`
}

// Host commands reference administrator-owned argument lists by ID. Neither
// the executable nor any raw arguments are part of the HTTP contract.
type OpsCommandPreset struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type OpsCommand struct {
	ID             string             `json:"id"`
	Description    string             `json:"description"`
	ReadOnly       bool               `json:"readOnly"`
	TimeoutSeconds int                `json:"timeoutSeconds"`
	Presets        []OpsCommandPreset `json:"presets"`
}
type OpsHostQuery struct {
	NodeID string `json:"nodeId"`
	Page   int    `json:"page"`
}
type OpsHostPage struct {
	Commands []OpsCommand `json:"commands"`
	Version  string       `json:"version,omitempty"`
	Blocked  string       `json:"blocked,omitempty"`
	Target   *SSHRef      `json:"target,omitempty"`
	Runs     []OpsSummary `json:"runs"`
	More     bool         `json:"more"`
}
type OpsHostCommand struct {
	Target    SSHRef `json:"target"`
	Command   string `json:"command"`
	Preset    string `json:"preset,omitempty"`
	Version   string `json:"version"`
	RequestID string `json:"requestId"`
}
type OpsHostApply struct {
	Change OpsHostCommand `json:"change"`
	Token  string         `json:"token,omitempty"`
}
type OpsHostIdentity struct {
	User        string `json:"user"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Cause       string `json:"cause"`
}

// Only policy administrators receive argument vectors. Runners select a
// policy by node and use immutable IDs for commands and parameter presets.
type OpsPresetRule struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Args  []string `json:"args"`
}
type OpsCommandRule struct {
	ID             string          `json:"id"`
	Description    string          `json:"description"`
	Args           []string        `json:"args"`
	TimeoutSeconds int             `json:"timeoutSeconds"`
	Presets        []OpsPresetRule `json:"presets"`
}
type OpsServerPolicy struct {
	NodeID    string           `json:"nodeId"`
	Revision  int64            `json:"revision"`
	Root      string           `json:"root"`
	Lifecycle bool             `json:"lifecycle"`
	Disabled  []string         `json:"disabled"`
	Commands  []OpsCommandRule `json:"commands"`
}
type OpsSettings struct {
	Name          string          `json:"name"`
	Policy        OpsServerPolicy `json:"policy"`
	Base          []OpsCommand    `json:"base"`
	BaseRoot      string          `json:"baseRoot"`
	BaseLifecycle bool            `json:"baseLifecycle"`
}
type OpsSettingsApply struct {
	Policy OpsServerPolicy `json:"policy"`
	Token  string          `json:"token"`
}
