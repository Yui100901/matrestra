// Package contract carries the immutable coordinates of an admitted SSH
// operation. Only the host can turn a validated snapshot into a connection.
package contract

import "github.com/Yui100901/matrestra/api"

type Target struct {
	Binding   api.SSHBinding
	Reference api.VaultUse
}
