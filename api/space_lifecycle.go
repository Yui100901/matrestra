package api

// Counts describe one authorized space. No task, device or principal
// identifiers are required to approve a lifecycle change.
type SpaceWork struct {
	Queued        int `json:"queued"`
	Leased        int `json:"leased"`
	Events        int `json:"events"`
	Receipts      int `json:"receipts"`
	Review        int `json:"review"`
	Running       int `json:"running"`
	Approvals     int `json:"approvals"`
	Subscriptions int `json:"subscriptions"`
	Plans         int `json:"plans"`
	Devices       int `json:"devices"`
}

type SpaceLifecycle struct {
	ID         string    `json:"id"`
	State      string    `json:"state"`
	Revision   int64     `json:"revision"`
	ChangedAt  int64     `json:"changedAt"`
	Primary    bool      `json:"primary"`
	CanPause   bool      `json:"canPause"`
	CanArchive bool      `json:"canArchive"`
	CanResume  bool      `json:"canResume"`
	Work       SpaceWork `json:"work"`
	Stamp      string    `json:"stamp"`
}

type SpaceTransition struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Stamp  string `json:"stamp"`
}

type SpaceImpact struct {
	Before SpaceLifecycle `json:"before"`
	After  string         `json:"after"`
	Action string         `json:"action"`
}

type SpaceTransitionReview struct {
	Change SpaceTransition `json:"change"`
	Proof  Proof           `json:"proof"`
}

type SpaceTransitionApply struct {
	Change SpaceTransition `json:"change"`
	Token  string          `json:"token"`
}
