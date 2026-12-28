package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestPinnedDestination(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	addr := net.JoinHostPort("git.example.test", port)
	pin := netip.MustParseAddr("127.0.0.1")
	ip2 := netip.MustParseAddr("127.0.0.2")
	for _, test := range []struct {
		answers []netip.Addr
		ok      bool
	}{
		{[]netip.Addr{pin}, true},
		{[]netip.Addr{ip2, pin}, true},
		{[]netip.Addr{ip2}, false},
		{[]netip.Addr{pin, netip.MustParseAddr("169.254.169.254")}, false},
		{[]netip.Addr{pin, netip.MustParseAddr("10.0.0.1")}, false},
		{nil, false},
	} {
		count := 0
		d := Dialer{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/24")}, Lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			count++
			return test.answers, nil
		}}
		conn, err := d.DialPinned(t.Context(), "tcp", addr, pin)
		if count != 1 {
			t.Fatal("DNS queried more than once")
		}
		if !test.ok {
			if !errors.Is(err, ErrDenied) {
				t.Fatal("changed or disallowed address", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		accepted.Close()
		conn.Close()
	}
}
