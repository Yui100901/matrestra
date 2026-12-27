package app

import (
	"net/netip"
	"testing"
)

func TestPrivateMonitorDestinations(t *testing.T) {
	for _, input := range [][]string{
		nil, {""}, {"0.0.0.0/0"}, {"10.0.0.0/7"}, {"10.0.0.1/24"}, {"172.16.0.0/11"}, {"192.168.0.0/15"},
		{"192.168.4.0/24", "192.168.4.3"}, {"192.168.4.3", "192.168.4.3/32"},
		{"127.0.0.1"}, {"169.254.169.254"}, {"100.100.100.200"}, {"8.8.8.8"}, {"::1"},
		{"::ffff:192.168.0.1/128"}, {"fd00:ec2::254"}, {"224.0.0.0/4"}, {"example.org"},
	} {
		if _, err := approvedNetworks(input); err == nil {
			t.Fatalf("unexpected grant %v", input)
		}
	}
	p, err := approvedNetworks([]string{"10.10.0.4", "172.16.1.0/24", "192.168.0.0/16"})
	if err != nil || len(p) != 3 || p[0].String() != "10.10.0.4/32" || !p[1].Contains(netip.MustParseAddr("172.16.1.42")) {
		t.Fatalf("invalid private targets %v, %v", p, err)
	}
}
