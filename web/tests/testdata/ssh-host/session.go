package main

import (
	"bufio"
	"encoding/json"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Recognize one reviewed diagnostic only. This fixture never starts a
// process and accepts no shell text or credential through command input.
func (f *fixture) commandSession(ch ssh.Channel, r *bufio.Reader) {
	var req struct {
		Kind    string
		Args    []string
		Check   bool
		Timeout int
	}
	line, err := r.ReadSlice('\n')
	if err != nil || len(line) < 3 || line[0] != '!' || json.Unmarshal(line[1:], &req) != nil || req.Kind != "command" || req.Check ||
		req.Timeout != 8 || strings.Join(req.Args, " ") != "/usr/bin/uname -sr" {
		return
	}
	f.commands.Add(1)
	output := json.NewEncoder(ch)
	control := make(chan byte, 1)
	go func() {
		value, _ := r.ReadByte()
		control <- value
	}()
	_ = output.Encode(map[string]string{"output": "live line one\npassword=fixture-hidden\n"})
	time.Sleep(500 * time.Millisecond)
	_ = output.Encode(map[string]string{"stderr": "live line two\ntoken=not-public\n"})
	status, exit := "success", 0
	if f.mode.Load() == "hold" {
		until := time.Now().Add(7 * time.Second)
		for time.Now().Before(until) && status == "success" {
			select {
			case value := <-control:
				if value != '!' {
					return
				}
				status, exit = "stopped", -1
			case <-time.After(250 * time.Millisecond):
				_ = output.Encode(map[string]string{})
			}
		}
	}
	_ = output.Encode(map[string]any{"result": map[string]any{"status": status, "exit": exit, "output": "Linux session-fixture\npassword=fixture-hidden", "stderr": "notice\ntoken=not-public", "durationMs": 510}})
	if status == "success" {
		select {
		case <-control:
		case <-time.After(time.Second):
			return
		}
	}
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
}
