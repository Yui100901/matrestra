//go:build delivery || containers || complete

package host

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/egress"
	"golang.org/x/crypto/ssh"
)

func gitTransport(private string) (*gitstore.SSHTransport, error) {
	var presets []netip.Prefix
	if private != "" {
		var err error
		presets, err = gitstore.PrivateNetworks(strings.Split(private, ","))
		if err != nil {
			return nil, errors.New("invalid Git SSH network")
		}
	}
	return gitTransportFor(presets), nil
}

// Git uses the same pre-authentication host check as managed SSH. It never
// acquires a managed server session. Resolve once, check every address and
// connect to the address whose host identity the administrator reviewed.
func gitTransportFor(presets []netip.Prefix) *gitstore.SSHTransport {
	dialer := func(policy gitstore.SSHPolicy, pin netip.Addr, observed *string) transport.Dialer {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			ranges, err := policy.Private()
			if err != nil {
				return nil, egress.ErrDenied
			}
			d := egress.Dialer{Allowed: slices.Concat(presets, ranges)}
			conn, err := d.DialPinned(ctx, network, addr, pin)
			if err != nil {
				return nil, err
			}
			tcp, ok := conn.RemoteAddr().(*net.TCPAddr)
			if !ok {
				conn.Close()
				return nil, egress.ErrDenied
			}
			if observed != nil {
				*observed = tcp.AddrPort().Addr().Unmap().String()
			}
			return conn, nil
		}
	}
	return &gitstore.SSHTransport{
		Installed: presets,
		Observe: func(ctx context.Context, addr string, policy gitstore.SSHPolicy) (gitstore.SSHIdentity, error) {
			var ip string
			seen, err := dialer(policy, netip.Addr{}, &ip).Observe(ctx, addr)
			if err != nil || ip == "" {
				return gitstore.SSHIdentity{}, gitstore.ErrSource
			}
			return gitstore.SSHIdentity{Algorithm: seen.Algorithm, Fingerprint: seen.Fingerprint, Address: ip}, nil
		},
		Connect: func(ctx context.Context, addr gitstore.SSHAddress, pin gitstore.SSHIdentity, policy gitstore.SSHPolicy, key []byte, run func(*ssh.Client) error) error {
			ip, err := netip.ParseAddr(pin.Address)
			if err != nil || ip.Zone() != "" || ip.Is4In6() {
				return gitstore.ErrSSHIdentity
			}
			_, err = dialer(policy, ip, nil).Connect(ctx, transport.Target{Address: addr.Address, User: addr.User, Method: "key", Trusted: transport.Identity{Algorithm: pin.Algorithm, Fingerprint: pin.Fingerprint}}, key, run)
			switch {
			case err == nil:
				return nil
			case errors.Is(err, transport.ErrHost):
				return gitstore.ErrSSHIdentity
			case errors.Is(err, transport.ErrAuth):
				return gitstore.ErrSSHAuth
			default:
				return gitstore.ErrSource
			}
		},
	}
}
