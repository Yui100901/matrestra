// Package contract describes stable node permission coordinates. Caller
// modules must obtain the node from the provider in the current transaction.
package contract

import "github.com/Yui100901/matrestra/api"

func Scope(node api.Node) api.Scope {
	return api.Scope{Project: "inventory", Environment: node.Kind, Node: node.ID, Object: node.ID}
}
