// Package contract defines stable project and resource permission tuples.
package contract

import "github.com/Yui100901/matrestra/api"

// ServiceQuery contains only readable, non-retired workspaces. A true
// value means the keyword already matched the project itself.
type ServiceQuery struct {
	Projects  map[string]bool
	Keyword   string
	Unhealthy bool
}

func Scope(id string) api.Scope {
	return api.Scope{Project: id, Environment: "workspace", Node: "workspace", Object: id}
}
func Reference(project, environment, target, id string) api.Scope {
	return api.Scope{Project: project, Environment: environment, Node: target, Object: id}
}

// Facts is supplied by the resource owner, never by the browser.
type Facts struct {
	Capability   int64
	Fields       []string
	GroupsDigest string
}

// SceneUse is supplied by the scene provider for deletion and unlink previews.
// Name is exposed only after the same scope checks as the scene identifier.
type SceneUse struct {
	Name       string
	Scope      api.Scope
	Revision   int64
	Operations []api.OperationRef
}
