package contract

import "github.com/Yui100901/matrestra/api"

// MountSource is built by an owning module after checking the viewer's
// grants. Paths are private capabilities and never cross the HTTP boundary.
type MountSource struct {
	Item         api.SSHMountObject
	Paths        []string
	WorkspaceRun string
}

type MountSources struct {
	Objects []MountSource
	Limited bool
}
