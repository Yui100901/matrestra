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
	var input struct {
		Kind    string
		Args    []string
		Timeout int
		Check   bool
	}
	if err := json.NewDecoder(io.LimitReader(ch, 8192)).Decode(&input); err != nil || input.Kind != "command" {
		return
	}
	output := ""
	switch strings.Join(input.Args, " ") {
	case "/usr/bin/uname -sr":
		output = "Linux 6.5.2-fixture"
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
		switch f.mode.Load() {
		case "disconnect":
			return
		case "nonzero":
			result["status"], result["exit"] = "failed", 7
		case "timeout":
			result["status"], result["exit"] = "timeout", -1
		case "hold":
			until := time.Now().Add(9 * time.Second)
			for f.mode.Load() == "hold" && time.Now().Before(until) {
				time.Sleep(20 * time.Millisecond)
			}
		}
	}
	_ = json.NewEncoder(ch).Encode(result)
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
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
