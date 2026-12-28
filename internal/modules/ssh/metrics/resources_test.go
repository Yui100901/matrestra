package metrics

import (
	"strings"
	"testing"
)

func TestResourceAccounting(t *testing.T) {
	const readings = `linux
boot 9d629f29-86e1-4d66-a42c-ed730a1e8546
mount_id 31 179:3 /srv/build\040area
net_before 99.5 eth0 9007199254740993 9007199254740991
net_after 101.5 eth0 9007199254740999 9007199254740991
SwapTotal: 4096
SwapFree: 1024
mounts
net_after 102.5 eth0 0 0`
	v := resources(readings)
	eth := v.Network["eth0"]
	if v.Partial || eth.RX == nil || *eth.RX != 3 || eth.TX == nil || *eth.TX != 0 ||
		len(v.Network) != 1 || v.Mounts["/srv/build area"] != "31 179:3" || v.Boot == "" ||
		v.SwapTotal == nil || *v.SwapTotal != 4096*1024 || v.SwapFree == nil || *v.SwapFree != 1024*1024 {
		t.Fatal("invalid resource values", v)
	}
	for _, invalid := range []string{
		strings.Replace(readings, "99.5", "101.5", 1),
		strings.Replace(readings, "9007199254740999", "0", 1),
		strings.Replace(readings, "net_before", "ignored", 1),
		strings.Replace(readings, "101.5", "Inf", 1),
	} {
		s := resources(invalid)
		if !s.Partial || s.Network["eth0"].RX != nil || s.Network["eth0"].TX != nil {
			t.Fatal("counter reset or missing sample reported as a rate", s)
		}
	}
	if s := resources("SwapTotal: 100\nSwapFree: 200\nmount_id 30 8:1 /\nmount_id 10 12:1 /"); s.SwapFree != nil || s.SwapTotal != nil || s.Mounts["/"] != "" {
		t.Fatal("ambiguous disk or inconsistent swap accepted", s)
	}
}
