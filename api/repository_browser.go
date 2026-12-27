package api

// RepoBrowse addresses only a saved source in the current project revision.
// A nonempty Commit must still match the selected reference when browsing.
type RepoBrowse struct {
	RefType   string `json:"refType,omitempty"`
	ProjectID string `json:"projectId"`
	Revision  int64  `json:"revision"`
	Alias     string `json:"alias"`
	Action    string `json:"action"`
	Kind      string `json:"kind,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Path      string `json:"path,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Query     string `json:"query,omitempty"`
}

// Names and paths are relative to the saved origin. No URL, credential,
// raw Git errors, or local scratch paths are exposed.
type RepoBrowser struct {
	DefaultBranch string            `json:"defaultBranch,omitempty"`
	Branches      int               `json:"branches"`
	Tags          int               `json:"tags"`
	Commit        string            `json:"commit"`
	Refs          []RepoBrowserRef  `json:"refs"`
	Entries       []RepoBrowserFile `json:"entries"`
	Commits       []RepoCommit      `json:"commits"`
	More          bool              `json:"more"`
	Content       string            `json:"content"`
	Binary        bool              `json:"binary"`
	Truncated     bool              `json:"truncated"`
	Failure       string            `json:"failure,omitempty"`
}

type RepoBrowserRef struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Commit string `json:"commit"`
}

type RepoBrowserFile struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

type RepoCommit struct {
	Commit  string `json:"commit"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	At      int64  `json:"at"`
}
