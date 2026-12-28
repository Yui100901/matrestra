//go:build (delivery || containers || complete) && !gitsshfixture

package host

import "github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"

func installedGitSSH(private string) (*gitstore.SSHTransport, error) {
	return gitTransport(private)
}
