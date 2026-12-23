// Package contract describes one software installation and the product scope.
package contract

import "github.com/Yui100901/matrestra/api"

// Product permissions never fall through to a node or to another product.
func Scope(id string) api.Scope {
	return api.Scope{Project: "software", Environment: "product", Node: id, Object: id}
}

type Software struct {
	Product      api.Product
	Installation api.Installation
	Release      api.Release
}

type Grant struct {
	Space, ProductID, InstallationID, DeviceID, ReleaseID string
	KeyVersion, Generation, InstallationRevision          int64
	Entitlements                                          []string
	ExpiresAt, SeatUntil                                  int64
}
