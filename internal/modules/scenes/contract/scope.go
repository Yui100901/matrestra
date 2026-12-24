// Package contract defines the instance scope shared with trusted adapters.
package contract

import "github.com/Yui100901/matrestra/api"

func Scope(v api.SceneInstance) api.Scope {
	return api.Scope{Project: v.ProjectID, Environment: v.Environment, Node: v.ID, Object: v.ID}
}
