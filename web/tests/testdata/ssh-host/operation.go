package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Decode the host-owned helper's stdin only. The fixture never executes argv.
func (f *fixture) operation(ch ssh.Channel) {
	reader := bufio.NewReader(ch)
	if v, err := reader.Peek(1); err == nil && v[0] == '!' {
		f.commandSession(ch, reader)
		return
	}
	var input struct {
		Kind    string
		Args    []string
		Timeout int
		Check   bool
	}
	if err := json.NewDecoder(io.LimitReader(reader, 8192)).Decode(&input); err != nil || input.Kind != "command" {
		return
	}
	output := ""
	switch strings.Join(input.Args, " ") {
	case "/usr/bin/date -u":
		if input.Timeout != 3 {
			return
		}
		output = "2026-12-26 UTC"
	case "/usr/bin/date":
		output = "2026-12-26 local"
	default:
		return
	}
	result := map[string]any{"status": "success", "exit": 0, "durationMs": 123}
	if !input.Check {
		f.commands.Add(1)
		result["output"] = output + "\npassword=fixture-hidden"
		result["stderr"] = "fixture note\ntoken=not-public"
	}
	_ = json.NewEncoder(ch).Encode(result)
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
}

// Only the exact fixed script and a closed stdin request receive a reply.
// A disconnect after output must never trigger a second dispatch.
func (f *fixture) diagnostic(ch ssh.Channel) {
	_, _ = fmt.Fprintln(ch, "matrestra-sh-v1 diagnostic")
	data, err := io.ReadAll(io.LimitReader(ch, 64))
	if err != nil {
		return
	}
	var status uint32
	switch string(data) {
	case "check kernel\n":
	case "run kernel\n":
		f.commands.Add(1)
		_, _ = io.WriteString(ch, "Linux 6.5.2-fixture\npassword=fixture-hidden")
		_, _ = io.WriteString(ch.Stderr(), "fixture note\ntoken=not-public")
		switch f.mode.Load() {
		case "disconnect":
			return
		case "nonzero":
			status = 7
		case "timeout":
			status = 137
		case "hold":
			until := time.Now().Add(9 * time.Second)
			for f.mode.Load() == "hold" && time.Now().Before(until) {
				time.Sleep(20 * time.Millisecond)
			}
		}
	default:
		return
	}
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
}

// Consume and verify the program framing only. Never write or execute the
// received bytes. The controller waits for this reply before sending JSON.
func acceptProgram(ch ssh.Channel) bool {
	if _, err := fmt.Fprintln(ch, "matrestra-v2 Linux x86_64"); err != nil {
		return false
	}
	r := bufio.NewReader(ch)
	header, err := r.ReadSlice('\n')
	if err != nil {
		return false
	}
	var size int64
	var digest, arch, mode string
	if _, err = fmt.Sscan(string(header), &size, &digest, &arch, &mode); err != nil || size <= 0 || size > 16<<20 || arch != "amd64" || mode != "ops" {
		return false
	}
	if _, err := fmt.Fprintln(ch, "matrestra-v2 upload", digest); err != nil {
		return false
	}
	sum := sha256.New()
	if _, err = io.CopyN(sum, r, size); err != nil || fmt.Sprintf("%x", sum.Sum(nil)) != digest {
		return false
	}
	_, err = fmt.Fprintln(ch, "matrestra-v1 amd64 ops")
	return err == nil
}
