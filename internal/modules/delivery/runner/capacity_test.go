package runner

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestLinuxCapacity(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires non-root Linux")
	}
	for _, tc := range []struct {
		kind, script, code string
		used               int64
	}{
		{"file", "truncate -s 8388608 a b", "", 0},
		{"file", "truncate -s 8388608 a; truncate -s 8388609 b", "product_bytes", 16777217},
		{"directory", "touch a; mkdir -p b/sub; i=0; while [ $i -lt 2047 ]; do : > b/sub/f$i; i=$((i+1)); done", "", 0},
		{"directory", "touch a; mkdir -p b/sub; i=0; while [ $i -lt 2048 ]; do : > b/sub/f$i; i=$((i+1)); done", "product_entries", 2049},
	} {
		raw, err := json.Marshal(Request{Script: tc.script, Env: map[string]string{}, Timeout: 15,
			Products: []api.BuildProduct{{Kind: "file", Path: "a"}, {Kind: tc.kind, Path: "b"}}})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", "-I", "-c", program)
		cmd.Stdin = bytes.NewReader(raw)
		data, err := cmd.Output()
		var reply Reply
		if err != nil || json.Unmarshal(data, &reply) != nil {
			t.Fatal("invalid response", tc.kind, len(data), err)
		}
		if tc.code == "" {
			if reply.Status != "success" || len(reply.Products) != 2 || reply.Capacity != nil {
				t.Fatal("inclusive boundary", tc.kind, reply.Status)
			}
			if _, ok := reply.Products[1].Verify(tc.kind); !ok {
				t.Fatal("digest", tc.kind)
			}
			continue
		}
		if reply.Status != "failed" || len(reply.Products) != 0 || reply.Capacity == nil ||
			reply.Capacity.Code != tc.code || reply.Capacity.Product != 2 || reply.Capacity.Used != tc.used {
			t.Fatal("partial sender result", tc.kind, reply.Status, reply.Capacity)
		}
	}
}
