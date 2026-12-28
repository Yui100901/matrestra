package executor

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
)

// This subprocess is the complete fixture. No shell, network target,
// credentials or external command is required.
func TestSessionProducer(t *testing.T) {
	n := len(os.Args)
	if n < 4 || os.Args[n-3] != "--" {
		return
	}
	action, file := os.Args[n-2], os.Args[n-1]
	switch action {
	case "child":
		time.Sleep(1500 * time.Millisecond)
		if err := os.WriteFile(file, []byte("not stopped"), 0600); err != nil {
			t.Fatal(err)
		}
	case "stop":
		child := exec.Command(os.Args[0], "-test.run=^TestSessionProducer$", "--", "child", file)
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(os.Stdout, "started\n")
		time.Sleep(5 * time.Second)
	case "output":
		fmt.Fprint(os.Stdout, "line one\npass")
		fmt.Fprint(os.Stderr, "warning\n")
		time.Sleep(950 * time.Millisecond)
		fmt.Fprint(os.Stdout, "word=sample\nline two\n")
		time.Sleep(600 * time.Millisecond)
	}
}

func TestSessionLiveFramesAndGroupStop(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"output", "stop", "disconnect", "timeout"} {
		t.Run(action, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "child")
			req := wire.Request{Kind: "command", Args: []string{exe, "-test.run=^TestSessionProducer$", "--", action, marker}, Timeout: 6}
			if action != "output" {
				req.Args[3] = "stop"
			}
			if action == "timeout" {
				req.Timeout = 1
			}
			raw, _ := json.Marshal(req)
			r, w := io.Pipe()
			reader, writer := io.Pipe()
			defer r.Close()
			defer w.Close()
			defer reader.Close()
			defer writer.Close()
			done := make(chan error, 1)
			go func() {
				err := Invoke(r, writer)
				_ = writer.Close()
				done <- err
			}()
			if _, err := fmt.Fprintf(w, "!%s\n", raw); err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(reader)
			var output, stderr string
			var sibling *exec.Cmd
			for {
				var frame wire.SessionFrame
				if err := decoder.Decode(&frame); err != nil {
					t.Fatal(err)
				}
				if frame.Result != nil {
					_ = w.Close()
					if action != "output" {
						want := "stopped"
						if action == "timeout" {
							want = "timeout"
						}
						if sibling == nil || frame.Result.Status != want || frame.Result.Exit != -1 || frame.Result.DurationMs > 3500 {
							t.Fatal("not stopped", frame.Result)
						}
					} else if frame.Result.Status != "success" || !strings.HasPrefix(output, "line one\npassword=sample\nline two\n") || stderr != "warning\n" {
						t.Fatal("incomplete stream")
					}
					break
				}
				if frame.Output != "" && !strings.HasSuffix(frame.Output, "\n") {
					t.Fatal("partial line exposed")
				}
				output += frame.Output
				stderr += frame.Stderr
				if action != "output" && sibling == nil && strings.Contains(output, "started") {
					// A second job on this host must survive all three exits.
					sibling = exec.Command(exe, "-test.run=^TestSessionProducer$", "--", "child", marker+".other")
					if err := sibling.Start(); err != nil {
						t.Fatal(err)
					}
					switch action {
					case "stop":
						if _, err := w.Write([]byte("!")); err != nil {
							t.Fatal(err)
						}
					case "disconnect":
						_ = w.Close()
					}
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if sibling != nil {
				if err := sibling.Wait(); err != nil {
					t.Fatal("unrelated job interrupted", err)
				}
				if _, err := os.Stat(marker + ".other"); err != nil {
					t.Fatal("unrelated job did not finish", err)
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatal("child outlived stopped command")
				}
			}
		})
	}
}

func TestSessionRejectsOtherActions(t *testing.T) {
	for _, v := range []string{
		`{"Kind":"restart","Args":["/usr/bin/systemctl","--no-block","reboot"],"Timeout":3}`,
		`{"Kind":"command","Check":true,"Args":["/usr/bin/date"],"Timeout":1}`,
		`{"Kind":"command","ReloadPath":"service.ini","Args":["/usr/bin/date"],"Timeout":1}`,
		`{"Kind":"command","Validation":"json","Args":["/usr/bin/date"],"Timeout":1}`,
		`{"Kind":"command","Args":["date"],"Timeout":1}`,
		`{"Kind":"command","Args":["/usr/bin/date"],"Timeout":9}`,
		`{"Kind":"command","Args":["/usr/bin/date"],"Timeout":1,"Input":"extra"}`,
	} {
		if err := Invoke(strings.NewReader("!"+v+"\n"), io.Discard); err == nil {
			t.Fatal("invalid session was accepted")
		}
	}
}
