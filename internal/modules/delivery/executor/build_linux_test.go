package executor

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"golang.org/x/sys/unix"
)

func TestKernelSeals(t *testing.T) {
	f, err := seal("fixture", []byte("abc"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.WriteAt([]byte("d"), 0); !errors.Is(err, unix.EPERM) {
		t.Fatal("unsealed write", err)
	}
	for _, n := range []int64{2, 4} {
		if err = f.Truncate(n); !errors.Is(err, unix.EPERM) {
			t.Fatal("unsealed resize", err)
		}
	}
	if data, err := io.ReadAll(f); err != nil || string(data) != "abc" {
		t.Fatal("content", err)
	}
}

func TestNoExecutionWithoutSeals(t *testing.T) {
	for _, refuse := range []string{"manifest", "input", "step"} {
		t.Run(refuse, func(t *testing.T) {
			base := t.TempDir()
			if err := os.Mkdir(filepath.Join(base, "work"), 0700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(base, "ran")
			r := wire.Build{Secret: []byte("fixture"), Script: "touch \"$HOME/ran\"", Timeout: 3}
			result := execute(r, base, func(name string, data []byte) (*os.File, error) {
				if name == refuse {
					return nil, unix.EPERM
				}
				return seal(name, data)
			})
			if result.Status != "failed" || result.Failure != "seal_unavailable" || result.Log != "" || result.Output != "" {
				t.Fatal(result)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("executed", err)
			}
		})
	}
}

func TestPrivateBuildIsolation(t *testing.T) {
	r := wire.Build{Secret: []byte("fixture-only"), Timeout: 3, Script: "test \"$(cat \"$MATRESTRA_SECRET_FILE\")\" = fixture-only\ncat \"$MATRESTRA_SECRET_FILE\"; cat \"$MATRESTRA_SECRET_FILE\" >&2; cat \"$MATRESTRA_SECRET_FILE\" > \"$MATRESTRA_OUTPUT\""}
	var input, output bytes.Buffer
	if err := json.NewEncoder(&input).Encode(r); err != nil {
		t.Fatal(err)
	}
	if err := Build(&input, &output); err != nil {
		t.Fatal(err)
	}
	var reply wire.Reply
	if bytes.Contains(output.Bytes(), r.Secret) || json.Unmarshal(output.Bytes(), &reply) != nil || reply.Status != "success" || reply.Output != "" || reply.Log != "" {
		t.Fatal("private result")
	}
	r.Products = []api.BuildProduct{{Name: "x", Kind: "file", Path: "a"}}
	output.Reset()
	_ = json.NewEncoder(&input).Encode(r)
	if Build(&input, &output) == nil || output.Len() != 0 {
		t.Fatal("accepted both secret and product")
	}
}

func TestManifestNumbersAndOutputLimit(t *testing.T) {
	r := wire.Build{Timeout: 5, Parameters: map[string]any{"exact": json.Number("9007199254740993")}, Script: strings.Join([]string{
		"grep -q 9007199254740993 \"$MATRESTRA_MANIFEST\"",
		"i=0; while [ \"$i\" -lt 3000 ]; do echo 123456789; i=$((i+1)); done",
		"printf 'ok\\n' > \"$MATRESTRA_OUTPUT\"",
	}, "\n")}
	var input, output bytes.Buffer
	if err := json.NewEncoder(&input).Encode(r); err != nil {
		t.Fatal(err)
	}
	if err := Build(&input, &output); err != nil {
		t.Fatal(err)
	}
	var reply wire.Reply
	if json.Unmarshal(output.Bytes(), &reply) != nil || reply.Output != "ok" || !strings.HasSuffix(reply.Log, "[truncated]") || len(reply.Log) > 16400 {
		t.Fatalf("unexpected result %s, size %d", reply.Status, len(reply.Log))
	}
}
