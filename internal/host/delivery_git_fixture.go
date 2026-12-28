//go:build gitsshfixture && delivery

package host

import (
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"net/netip"
)

// Only the browser test binary talks to the disposable loopback fixture.
// Neither production installation settings nor console input can grant it.
func installedGitSSH(_ string) (*gitstore.SSHTransport, error) {
	return gitTransportFor([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}), nil
}
