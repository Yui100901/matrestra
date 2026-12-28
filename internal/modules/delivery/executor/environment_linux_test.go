package executor

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
)

func TestEnvironmentBuild(t *testing.T) {
	const value = "$(exit 7) | \\ \" ' # data"
	r := wire.Build{Timeout: 5, Variables: map[string]string{"APP_NAME": value}, Script: "printf '%s' \"$APP_NAME\" > \"$MATRESTRA_OUTPUT\""}
	run := func() wire.Reply {
		t.Helper()
		var input, output bytes.Buffer
		if err := json.NewEncoder(&input).Encode(r); err != nil {
			t.Fatal(err)
		}
		if err := Build(&input, &output); err != nil {
			t.Fatal(err)
		}
		var reply wire.Reply
		if err := json.Unmarshal(output.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	if reply := run(); reply.Status != "success" || reply.Output != value || reply.Log != "" {
		t.Fatal(reply)
	}
	r.Variables["MATRESTRA_OUTPUT"] = "/tmp/x"
	if reply := run(); reply.Status != "failed" || reply.Failure != "invalid_variable" {
		t.Fatal(reply)
	}
}

func TestPrivateEnvironmentBuild(t *testing.T) {
	const value = "private-test-value"
	request := wire.Build{PrivateEnvironment: true, Timeout: 5, Variables: map[string]string{"CHANNEL": value},
		Script:   "printf '%s' \"$CHANNEL\"; printf '%s' \"$CHANNEL\" >&2; printf '%s' \"$CHANNEL\" > \"$MATRESTRA_OUTPUT\"; printf 'normal-product' > result",
		Products: []api.BuildProduct{{Name: "result", Kind: "file", Path: "result"}}}
	var in, out bytes.Buffer
	if err := json.NewEncoder(&in).Encode(request); err != nil {
		t.Fatal(err)
	}
	if err := Build(&in, &out); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte(value)) || !bytes.Contains(out.Bytes(), []byte("normal-product")) {
		t.Fatal("private data leaked or missing product")
	}
	var reply wire.Reply
	if err := header(bufio.NewReader(&out), &reply); err != nil || reply.Status != "success" || reply.Log != "" || reply.Output != "" || reply.ProductCount != 1 {
		t.Fatal(err, reply.Status)
	}
}

func TestEnvironmentDeployment(t *testing.T) {
	r := attempt(t.TempDir())
	r.Probe = filepath.Join(r.Root, "probe")
	// A probe receives the file path, never a project-defined process environment.
	probe := "#!/bin/sh\nset -eu\ntest -z \"${APP_NAME-}\"\ngrep -Fxq 'APP_NAME=\"example\"' \"$MATRESTRA_ENV_FILE\"\n"
	if err := os.WriteFile(r.Probe, []byte(probe), 0700); err != nil {
		t.Fatal(err)
	}
	r.Variables = map[string]string{"APP_NAME": "example"}
	raw := []byte("APP_NAME=\"example\"\n")
	r.EnvironmentSize, r.EnvironmentDigest = int64(len(raw)), domain.EnvironmentDigest(raw)
	step(t, r, "stage", "staged", payload())
	r.Variables = nil
	env := filepath.Join(r.Root, r.Service, "versions", r.ID, ".env")
	if st, err := os.Stat(env); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("permissions", err)
	}
	if err := os.WriteFile(env, []byte("APP_NAME=\"changed\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	step(t, r, "activate", "mismatch", nil)
	if err := os.WriteFile(env, raw, 0600); err != nil {
		t.Fatal(err)
	}
	step(t, r, "activate", "healthy", nil)
	step(t, r, "reconcile", "healthy", nil)
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	step(t, r, "reconcile", "mismatch", nil)
}
