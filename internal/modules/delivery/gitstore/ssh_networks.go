package gitstore

import (
	"net/netip"
	"slices"
	"strings"
)

// Only canonical RFC 1918 and ULA subnets can be managed from the console.
// Never cover the IPv6 metadata endpoint, even through a broader ULA prefix.
func PrivateNetworks(values []string) ([]netip.Prefix, error) {
	if values == nil || len(values) > 128 {
		return nil, ErrSource
	}
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !strings.Contains(value, "/") {
			ip, err := netip.ParseAddr(value)
			if err != nil || ip.Zone() != "" {
				return nil, ErrSource
			}
			value = netip.PrefixFrom(ip, ip.BitLen()).String()
		}
		n, err := netip.ParsePrefix(value)
		if err != nil || n.Masked() != n || !n.Addr().IsPrivate() || n.Addr().Is4In6() || n.Contains(netip.MustParseAddr("fd00:ec2::254")) || slices.ContainsFunc(out, n.Overlaps) {
			return nil, ErrSource
		}
		bits := 7
		if n.Addr().Is4() {
			bits = map[byte]int{10: 8, 172: 12, 192: 16}[n.Addr().As4()[0]]
		}
		if bits == 0 || n.Bits() < bits {
			return nil, ErrSource
		}
		out = append(out, n)
	}
	return out, nil
}

func (p SSHPolicy) Private() ([]netip.Prefix, error) {
	if p.Networks == "" {
		return []netip.Prefix{}, nil
	}
	return PrivateNetworks(strings.Split(p.Networks, ","))
}

func Covers(ranges []netip.Prefix, ip netip.Addr) bool {
	return slices.ContainsFunc(ranges, func(n netip.Prefix) bool { return n.Contains(ip) })
}

// Check a revoked private address before releasing a key and when a pending
// operation returns. DNS is checked independently immediately before dialing.
func (o Origin) AdmittedAddress() bool {
	if o.Fingerprint == "" {
		return true
	}
	ip, err := netip.ParseAddr(o.Address)
	if err != nil || ip.Zone() != "" || ip.Is4In6() || o.Transport == nil {
		return false
	}
	if Covers(o.Transport.Installed, ip) {
		return true
	}
	if !ip.IsPrivate() {
		return ip.IsGlobalUnicast()
	}
	ranges, err := o.Policy.Private()
	return err == nil && Covers(ranges, ip)
}
