// Package contract exposes graph scope for host adapters.
package contract

import "github.com/Yui100901/matrestra/api"

func Scope(id string) api.Scope {
	return api.Scope{Project: "engine", Environment: "graph", Node: id, Object: id}
}
