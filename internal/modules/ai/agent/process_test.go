package agent

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol"
)

func TestStrictResponseFrames(t *testing.T) {
	const prefix = `{"version":1,"requestId":"a","sessionId":"b",`
	for _, s := range []string{
		prefix + `"kind":"ready","kind":"ready"}`,
		prefix + `"kind":"ready","extra":true}`,
		prefix + `"kind":"ready","Kind":"ready"}`,
		prefix + `"kind":"ready","version":1}`,
		prefix + `"kind":"ready"}{}`,
		prefix + `"kind":"ready"}` + string([]byte{0xff}),
		prefix + `"kind":null}`, prefix + `"kind":"ready","nested":[]}`,
		prefix + `"kind":"ready","requestId":"a"}`,
		`{"version":1,"kind":"ready","requestId":"a","sessionID":"b"}`,
	} {
		w := wire{id: protocol.AgentEnvelope{Version: 1, SessionID: "b", RequestID: "a"}, in: bufio.NewReader(strings.NewReader(s + "\n"))}
		if _, e := w.receive("ready"); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}

func TestLocalBoundaries(t *testing.T) {
	d := New(filepath.Join(t.TempDir(), "absent-node"), "")
	if err := d.Probe(t.Context()); !errors.Is(err, ErrNode) {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d = New(exe, "relative.js")
	if err = d.Probe(t.Context()); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if _, err = d.Run(t.Context(), Input{Mode: "execute", Question: "x"}, nil); !errors.Is(err, ErrProtocol) {
		t.Fatal(err)
	}
	if _, err = d.Run(t.Context(), Input{Mode: "chat", Question: strings.Repeat("x", 16385)}, func(context.Context, Prompt) (string, error) { panic("unreachable") }); !errors.Is(err, ErrProtocol) {
		t.Fatal(err)
	}
}

func installed(t *testing.T) *Driver {
	t.Helper()
	file := os.Getenv("MATRESTRA_TEST_AGENT")
	if file == "" {
		t.Skip("set MATRESTRA_TEST_AGENT to the installed worker.js")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	return New(node, file)
}

func TestInstalledAdapter(t *testing.T) {
	d := installed(t)
	if err := d.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"chat", "diagnosis", "draft"} {
		calls := 0
		input := Input{Mode: mode, Question: "请解释 “事件”\n明细", Context: `{"source":"run-1"}`}
		out, err := d.Run(t.Context(), input, func(ctx context.Context, p Prompt) (string, error) {
			calls++
			if p.System == "" || !strings.Contains(p.User, "run-1") || !strings.Contains(p.User, "请解释") {
				t.Error("missing prompt")
			}
			if mode == "draft" {
				return `{"title":"示例"}`, nil
			}
			return " 运行已暂停 ", nil
		})
		if err != nil || calls != 1 || mode == "draft" && out.Draft != `{"title":"示例"}` || mode != "draft" && out.Text != "运行已暂停" {
			t.Fatalf("%s %+v %v", mode, out, err)
		}
	}
	failure := errors.New("quota")
	_, err := d.Run(t.Context(), Input{Mode: "chat", Question: "test"}, func(context.Context, Prompt) (string, error) { return "", failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err = d.Run(ctx, Input{Mode: "chat", Question: "test"}, func(ctx context.Context, _ Prompt) (string, error) { cancel(); <-ctx.Done(); return "", ctx.Err() })
	if !errors.Is(err, context.Canceled) || len(d.slots) != 0 {
		t.Fatalf("cancel %v", err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer stop()
	start := time.Now()
	if err = d.Probe(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatalf("timeout %v", err)
	}
	for i := 0; i < cap(d.slots); i++ {
		d.slots <- struct{}{}
	}
	if err := d.Probe(t.Context()); !errors.Is(err, ErrBusy) {
		t.Fatalf("admission: %v", err)
	}
}

func fixture(t *testing.T, body string) *Driver {
	t.Helper()
	d := installed(t)
	script := filepath.Join(t.TempDir(), "worker.cjs")
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return New(d.node, script)
}

const handshake = `
const rl = require('node:readline').createInterface({input:process.stdin})
function send(data){process.stdout.write(JSON.stringify(data)+'\n')}
rl.once('line', line=>{
 const {version,sessionId,requestId}=JSON.parse(line)
 const ready={kind:'ready',version,sessionId,requestId}
`

func TestRejectedWorker(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"version", "send({...ready,version:2})", ErrVersion},
		{"session", "send({...ready,sessionId:'wrong'})", ErrProtocol},
		{"request", "send({...ready,requestId:'wrong'})", ErrProtocol},
		{"order", "send({...ready,kind:'result'})", ErrProtocol},
		{"excess", "process.stdout.write('x'.repeat((1<<20)+1))", ErrProtocol},
		{"garbage", "process.stdout.write('sensitive-debug\\n')", ErrProtocol},
		{"crash", "process.stderr.write('sensitive-debug'); process.exit(42)", ErrFailed},
		{"stderr", "process.stderr.write('x'.repeat(8192))", ErrProtocol},
		{"extra", "send(ready); send(ready)", ErrProtocol},
		{"substitution", `send(ready);send({...ready,kind:'request',system:'x',user:'{"question":"new","context":""}'})`, ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := fixture(t, handshake+tc.body+"\n})")
			begin := time.Now()
			_, err := d.Run(t.Context(), Input{Mode: "chat", Question: "probe"}, func(context.Context, Prompt) (string, error) { t.Fatal("unexpected model"); return "", nil })
			if !errors.Is(err, tc.want) || time.Since(begin) > 6*time.Second || len(d.slots) > 0 {
				t.Fatalf("returned %v", err)
			}
		})
	}
	d := fixture(t, `setInterval(()=>{},1000)`)
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if err := d.Probe(ctx); !errors.Is(err, context.DeadlineExceeded) || len(d.slots) != 0 {
		t.Fatal(err)
	}
}

const echo = `
 send(ready)
 rl.once('line', line=>{
  const {question,context}=JSON.parse(line)
  send({...ready,kind:'request',system:'test',user:JSON.stringify({question,context})})
  rl.once('line', line=>{
   const content=JSON.parse(line).content
`

func TestAgentIsolationAndExit(t *testing.T) {
	for _, k := range []string{"NODE_OPTIONS", "MATRESTRA_DATA", "MATRESTRA_KEY_FILE", "SSH_AUTH_SOCK", "PROVIDER_KEY", "MATRESTRA_SESSION"} {
		t.Setenv(k, "sensitive-fixture")
	}
	d := fixture(t, handshake+`
 if(JSON.stringify([process.env,process.argv,process.execArgv,line]).includes("sensitive-fixture"))process.exit(40)
 if(process.argv.length!==3 || process.argv[2]!=='--stdio'||process.connected)process.exit(41)
 if(process.permission.has("child")||process.permission.has("fs.write")) process.exit(42)
`+echo+`
 send({...ready,kind:'result',text:content})
 })})})`)
	if err := d.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`send({...ready,kind:'result',text:'altered'})`,
		`send({...ready,kind:'result',text:content});send(ready)`,
		`send({...ready,kind:'result',text:content});process.exitCode=27`,
		`send({...ready,kind:'result',text:content,tool:'publish'})`,
	} {
		d := fixture(t, handshake+echo+bad+"})})})")
		if err := d.Probe(t.Context()); err == nil {
			t.Fatal("invalid final accepted")
		}
	}
}
