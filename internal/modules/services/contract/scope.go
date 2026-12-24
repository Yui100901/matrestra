package contract

import "github.com/Yui100901/matrestra/api"

func Scope(id string) api.Scope {
	return api.Scope{Project: "inventory", Environment: "service", Node: id, Object: id}
}
