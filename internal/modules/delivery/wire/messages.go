// Package wire defines the control messages shared by the controller and
// the standalone Linux executor. Source and product bytes are separate streams.
package wire

import (
	"io"

	"github.com/Yui100901/matrestra/api"
)

type Build struct {
	ExcludePaths       []string `json:",omitempty"`
	SourceWorkspace    bool     `json:",omitempty"`
	SourceExcludes     []string `json:",omitempty"`
	PrivateEnvironment bool     `json:",omitempty"`
	WorkspaceRoot      string
	Products           []api.BuildProduct
	Env                map[string]string
	Variables          map[string]string
	Parameters         map[string]any
	Pins               []api.RepoPin
	Script             string
	Timeout            int
	Archive            io.Reader `json:"-"`
	WorkspaceDigest    string    `json:",omitempty"`
	ArchiveSize        int64
	ArchiveDigest      string
	Secret             []byte
}

type Reply struct {
	Platform                    string
	ProductCount, FailedProduct int
	Status, Failure             string
	Exit                        int
	Output, Log                 string
}

type Transfer struct {
	Variables                        map[string]string
	EnvironmentDigest                string
	EnvironmentSize                  int64
	Action, ID, Root, Service, Probe string
	Before, Expected                 api.DeployBaseline
	Content                          io.Reader `json:"-"`
}

type Receipt struct {
	State, Reason string
	Actual        api.DeployBaseline
}
