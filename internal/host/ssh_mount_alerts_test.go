package host

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
)

func mountObservationHost(t *testing.T) (chan<- string, string, string, string) {
	t.Helper()
	observations := make(chan string, 1)
	addr, password, pin := systemHost(t, func(ch ssh.NewChannel) {
		stream, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		req := <-reqs
		var exec struct{ Command string }
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil ||
			!strings.HasPrefix(exec.Command, "# matrestra-linux-info-v1\n") || req.Reply(true, nil) != nil {
			return
		}
		select {
		case body := <-observations:
			_, _ = io.WriteString(stream, body)
			_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		default:
			return
		}
	})
	return observations, addr, password, pin
}

// Serve more mounts than fit in the chart or the closed event history.
// Samples use the same SSH command and persistence as scheduled probes.
func TestSSHMountMonitoring(t *testing.T) {
	observations, addr, password, pin := mountObservationHost(t)
	lab := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect")
	lab.observe(t, pin)
	lab.applySSH(t, api.SSHChange{Action: "trust", Identity: lab.binding.Observed})
	lab.probe(t, "connected")
	target := lab.binding.SSHRef
	node := api.NodeRef{ID: target.NodeID}
	read := func() api.SSHMetrics {
		t.Helper()
		data, err := lab.svc.Metrics(lab.actor, node)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	config := read().Settings
	config.Enabled, config.Consecutive = true, 2
	if _, err := lab.svc.MetricsSettings(lab.actor, config); err != nil {
		t.Fatal(err)
	}
	var headers, disks strings.Builder
	headers.WriteString("linux\nkernel fixture\nboot 9d629f29-86e1-4d66-a42c-ed730a1e8546\n")
	const others = 101
	for i := 1; i <= others; i++ {
		fmt.Fprintf(&headers, "mount_id %d 8:%d /mnt/%d\n", i, i, i)
		fmt.Fprintf(&disks, "dev 100 90 10 90%% /mnt/%d\n", i)
	}
	probe := func(used, identity int, extra string) api.SSHMetrics {
		t.Helper()
		observations <- headers.String() + fmt.Sprintf("mount_id %d 8:102 /data\nmounts\n", identity) +
			disks.String() + fmt.Sprintf("dev 100 %d %d %d%% /data\n", used, 100-used, used) + extra
		lab.now = lab.now.Add(time.Minute)
		if _, err := lab.svc.Collect(lab.actor, target); err != nil {
			t.Fatal(err)
		}
		return read()
	}
	if v := probe(95, 102, ""); len(v.Events) != 0 || len(v.MountAlerts) != others+1 || v.MountAlerts[others].Count != 1 {
		t.Fatal("expected per-disk pending counters", len(v.Events), len(v.MountAlerts))
	}
	v := probe(86, 102, "")
	if len(v.Events) != others+1 || v.MountAlerts[others].Status != "open" || v.Events[0].Mount != "/data" {
		t.Fatal("alerts must include mounts outside chart history", len(v.Events))
	}
	if v = probe(20, 102, ""); v.MountAlerts[others].Status != "recovering" {
		t.Fatal("lost pending recovery")
	}
	if v = probe(20, 102, "disk_error\n"); v.MountAlerts[others].Status != "unknown" || v.Events[0].ClosedAt != 0 {
		t.Fatal("partial disk list should interrupt pending recovery")
	}
	if v = probe(20, 102, ""); v.Events[0].ClosedAt != 0 {
		t.Fatal("recovered with too few samples")
	}
	v = probe(10, 102, "")
	last := v.Events[len(v.Events)-1]
	if len(v.Events) != others+1 || last.Mount != "/data" || last.ClosedAt == 0 || last.Recovered == nil || *last.Recovered != 10 {
		t.Fatal("expected only one recovery", last)
	}
	probe(91, 102, "")
	probe(92, 102, "")
	v = probe(10, 103, "")
	closed := v.Events[len(v.Events)-2]
	if closed.Mount != "/data" || closed.EndReason != "mount_changed" || closed.ClosedAt == 0 || closed.Recovered != nil {
		t.Fatal("replacement must end without a recovery", closed)
	}
	lab.now = lab.now.Add(6 * time.Minute)
	if read().MountAlerts[0].Status != "unknown" {
		t.Fatal("expired observation still displayed as fresh")
	}
	next, err := lab.svc.MetricsSettings(lab.actor, v.Settings)
	if err != nil || next.MountAlerts[0].Status != "unknown" || len(next.Events) != 100 || next.Events[0].ClosedAt == 0 {
		t.Fatal("editing policy must end episodes and reset counters", err)
	}
}
