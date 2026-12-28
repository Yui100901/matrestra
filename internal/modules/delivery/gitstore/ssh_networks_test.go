package gitstore

import "testing"

func TestSSHGitPrivateAddresses(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::1", "0.0.0.0/0", "169.254.169.254", "100.100.100.200", "fd00:ec2::254", "fd00::/8", "10.0.0.0/7", "172.16.0.0/11", "192.168.0.0/15", "10.0.0.4/24", "::ffff:10.0.0.1", "192.0.2.1", "fd00::1%lo", "git.example.test"} {
		if _, err := PrivateNetworks([]string{address}); err == nil {
			t.Fatal("accepted unsafe range", address)
		}
	}
	for _, bad := range [][]string{nil, {"10.2.0.0/24", "10.2.0.1"}, {"fd11::/64", "fd11::2"}} {
		if _, err := PrivateNetworks(bad); err == nil {
			t.Fatal("overlap", bad)
		}
	}
	good := []string{"10.2.3.4", "172.16.0.0/12", "192.168.4.2/32", "fd12:3456::/64", "fd13::1"}
	if ranges, err := PrivateNetworks(good); err != nil || len(ranges) != len(good) {
		t.Fatal("private networks", err)
	}
}
