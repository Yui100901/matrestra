// Package wire is the private one-operation protocol between an authorized
// controller and the SSH executor. No HTTP request is decoded as a Request.
package wire

type Request struct {
	ReloadPath                                    string `json:",omitempty"`
	Validation                                    string `json:",omitempty"`
	ContentDigest                                 string `json:",omitempty"`
	BackupRun                                     string `json:",omitempty"`
	RestoreRun                                    string `json:",omitempty"`
	RestoreDigest                                 string `json:",omitempty"`
	Kind, Root, Path, Content, Expected, Baseline string
	Check                                         bool
	Args                                          []string
	Timeout                                       int
}
