// Standalone loopback fixture for the browser suite. It never opens a
// shell, reads system files or contacts any other host.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/ops/runner"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

type fixture struct {
	config                     atomic.Pointer[ssh.ServerConfig]
	mode                       atomic.Value
	collections                atomic.Int32
	commands, uploads          atomic.Int32
	deny, stall                atomic.Bool
	attempts, channels, probes atomic.Int32
}

// No shell is launched. Only a recognized request gets canned data.
func (f *fixture) session(c ssh.NewChannel) {
	if c.ChannelType() != "session" {
		_ = c.Reject(ssh.Prohibited, "no forwarding")
		return
	}
	ch, requests, err := c.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for r := range requests {
		var req struct{ Command string }
		if r.Type != "exec" || ssh.Unmarshal(r.Payload, &req) != nil {
			_ = r.Reply(false, nil)
			return
		}
		if req.Command == runner.Diagnostic().Command() {
			_ = r.Reply(true, nil)
			f.diagnostic(ch)
			return
		}
		if strings.Contains(req.Command, "echo matrestra-incident-v1") {
			_ = r.Reply(true, nil)
			_, _ = ch.Write([]byte("matrestra-incident-v1\n"))
			var input json.RawMessage
			if json.NewDecoder(ch).Decode(&input) != nil || string(input) != "[]" {
				return
			}
			_, _ = ch.Write([]byte(`{"intervalMs":710,"cpu":[{"pid":24,"name":"app","rss":1024,"cpu":15},{"pid":80,"name":"watcher","unit":"watch.service","cpu":1}],"memory":[],"ports":[{"protocol":"tcp","address":"127.0.0.1","port":9000,"pid":24,"process":"app"}],"notes":[]}`))
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		}
		if strings.Contains(req.Command, "echo matrestra-mount-v1") && !strings.Contains(req.Command, "/run/ops") {
			_ = r.Reply(true, nil)
			_, _ = ch.Write([]byte("matrestra-mount-v1\n"))
			var q struct {
				Boot, Identity, Mount string
				Total                 int64
				Rows                  []struct{ Paths []string }
			}
			if json.NewDecoder(ch).Decode(&q) != nil || q.Boot != "9d629f29-86e1-4d66-a42c-ed730a1e8546" || q.Identity != "22 8:2" ||
				q.Mount != "/run" || q.Total != 1048576 || len(q.Rows) != 1 || len(q.Rows[0].Paths) != 1 || q.Rows[0].Paths[0] != "/run/ops" {
				return
			}
			_, _ = ch.Write([]byte(`{"boot":"9d629f29-86e1-4d66-a42c-ed730a1e8546","identity":"22 8:2","total":1048576,"used":983040,"rows":[{"state":"measured","bytes":655360}]}`))
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		}
		if req.Command == remote.Bootstrap() {
			f.uploads.Add(1)
			_ = r.Reply(true, nil)
			if acceptProgram(ch) {
				f.operation(ch)
			}
			return
		}
		if !strings.HasPrefix(req.Command, "# matrestra-linux-info-v1\n") {
			_ = r.Reply(false, nil)
			return
		}
		f.collections.Add(1)
		mode, _ := f.mode.Load().(string)
		_ = r.Reply(true, nil)
		body := `linux
before cpu 30 1 5 50 5 3 4 2 0 0
kernel 6.5.2-fixture
arch arm64
system "Example OS 22.04"
model Example 8 core processor
cpus 8
uptime 90060.02
load 0 2.35 3.2
MemTotal: 16777216
MemAvailable: 4194304
SwapTotal: 0
cgroup cgroup2fs
docker 5:28.4.0-1
compose 2.40.1
net_before 40 eth0 1024 1024
net_after 41 eth0 2048 4096
net_before 40 ens1 1024 1024
net_after 41 ens1 5120 3072
after cpu 40 2 10 115 15 6 8 4 9 1
boot 9d629f29-86e1-4d66-a42c-ed730a1e8546
mount_id 21 8:1 /srv/build\040area
mount_id 22 8:2 /run
mounts
Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/large 8589934592 4294967296 4294967296 50% /srv/build area
tmpfs 1024 0 1024 0% /run
`
		switch mode {
		case "full-disks", "recover-data":
			body = strings.Replace(body, "1024 0 1024 0%", "1024 960 64 94%", 1)
			if mode == "full-disks" {
				body = strings.Replace(body, "8589934592 4294967296 4294967296 50%", "8589934592 8053063680 536870912 94%", 1)
			}
		case "partial":
			body = "linux\nkernel 6.5.2-fixture\nMemTotal: 16777216\nmounts\ndisk_error\n"
		case "unsupported":
			body = "unsupported\n"
		case "timeout":
			for range requests {
			}
			return
		case "hold":
			until := time.Now().Add(9 * time.Second)
			for f.mode.Load() == "hold" && time.Now().Before(until) {
				time.Sleep(20 * time.Millisecond)
			}
		}
		_, _ = ch.Write([]byte(body))
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return
	}
}

func (f *fixture) rotate(password string) string {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		panic(err)
	}
	config := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		f.attempts.Add(1)
		if !f.deny.Load() && m.User() == "fixture" && string(p) == password {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	config.AddHostKey(key)
	f.config.Store(config)
	return ssh.FingerprintSHA256(key.PublicKey())
}

func (f *fixture) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if f.stall.Load() {
		_, _ = conn.Read(make([]byte, 2048))
		_, _ = conn.Read(make([]byte, 2048))
		return
	}
	server, channels, requests, err := ssh.NewServerConn(conn, f.config.Load())
	if err != nil {
		return
	}
	defer server.Close()
	go func() {
		for c := range channels {
			f.channels.Add(1)
			go f.session(c)
		}
	}()
	for r := range requests {
		if r.Type == "keepalive@openssh.com" {
			f.probes.Add(1)
		}
		_ = r.Reply(false, nil)
	}
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() || len(in.Text()) < 20 {
		return
	}
	password := in.Text()
	var f fixture
	pin := f.rotate(password)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		switch in.Text() {
		case "rotate":
			pin = f.rotate(password)
		case "deny":
			f.deny.Store(true)
		case "stall":
			f.stall.Store(true)
		case "resume":
			f.deny.Store(false)
			f.stall.Store(false)
			f.mode.Store("")
		case "partial", "timeout", "unsupported", "hold", "disconnect", "nonzero", "full-disks", "recover-data":
			f.mode.Store(in.Text())
		case "state":
		default:
			return
		}
		if err := out.Encode(map[string]any{
			"port": listener.Addr().(*net.TCPAddr).Port, "pin": pin, "attempts": f.attempts.Load(),
			"channels": f.channels.Load(), "probes": f.probes.Load(), "collections": f.collections.Load(), "commands": f.commands.Load(), "uploads": f.uploads.Load(),
		}); err != nil {
			return
		}
	}
}
