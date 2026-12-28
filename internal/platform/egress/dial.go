// Package egress resolves a destination once, checks every answer, then
// connects to a checked address. Each caller owns its own private allowlist.
package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

type Dialer struct {
	Allowed []netip.Prefix
	Lookup  func(context.Context, string, string) ([]netip.Addr, error)
}

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func (h Dialer) permits(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	if ip.IsGlobalUnicast() && !ip.IsPrivate() {
		return true
	}
	for _, p := range h.Allowed {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

var ErrDenied = errors.New("destination denied")

func (h Dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return h.DialPinned(ctx, network, address, netip.Addr{})
}

// DialPinned verifies every DNS answer as usual and, if supplied, connects
// only to the previously approved address. Never redial the hostname.
func (h Dialer) DialPinned(ctx context.Context, network, address string, pinned netip.Addr) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrDenied
	}
	lookup := h.Lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, ErrDenied
	}
	found := !pinned.IsValid()
	for _, ip := range ips {
		if !h.permits(ip) {
			return nil, ErrDenied
		}
		if pinned.IsValid() && ip.Unmap() == pinned.Unmap() {
			found = true
		}
	}
	if !found {
		return nil, ErrDenied
	}
	if pinned.IsValid() {
		ips = []netip.Addr{pinned.Unmap()}
	}
	var d net.Dialer
	for _, ip := range ips {
		var c net.Conn
		c, err = d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
	}
	return nil, err
}
