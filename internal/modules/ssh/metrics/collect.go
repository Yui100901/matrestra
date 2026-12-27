// Package metrics samples Linux hosts using a single fixed, read-only SSH exec.
// The program has no client-controlled input, arguments, environment or stdin.
package metrics

import (
	"bytes"
	"errors"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
)

// Never source os-release. Remote file contents are data, not shell input.
// Keep df last so that mount names cannot introduce additional metric keys.
const program = `# matrestra-linux-info-v1
export LC_ALL=C
if [ "$(uname -s)" != Linux ]; then printf 'unsupported\n'; exit 0; fi
printf 'linux\n'
awk 'NR==1 && $1=="cpu" {print "before", $0} /^cpu[0-9]+ /{n++} END{if(n) print "cpus", n}' /proc/stat
printf 'kernel %s\n' "$(uname -r)"
printf 'arch %s\n' "$(uname -m)"
awk '/^PRETTY_NAME=/ {sub(/^PRETTY_NAME=/,""); print "system", $0; exit}' /etc/os-release
awk '/^(model name|Hardware|cpu model)[[:space:]]*:/ {sub(/^[^:]*:[[:space:]]*/,""); print "model", $0; exit}' /proc/cpuinfo
awk 'NR==1 {print "uptime", $1}' /proc/uptime
awk 'NR==1 {print "load", $1, $2, $3}' /proc/loadavg
awk '/^Mem(Total|Available):/ && $3=="kB" {print $1, $2}' /proc/meminfo
if sleep 1; then awk 'NR==1 && $1=="cpu" {print "after", $0; exit}' /proc/stat; fi
printf 'mounts\n'
df -Pk || printf 'disk_error\n'
`

const maxOutput = 256 << 10

// Drain all bytes until completion or the SSH deadline. Do not let a peer
// allocate an unbounded buffer or leak its diagnostic text to users or audit.
type bounded struct {
	buf  bytes.Buffer
	full bool
}

func (w *bounded) Write(p []byte) (int, error) {
	n := len(p)
	if left := maxOutput - w.buf.Len(); n > left {
		p = p[:left]
		w.full = true
	}
	_, _ = w.buf.Write(p)
	return n, nil
}

func Read(c *ssh.Client) (*api.SSHServerSample, string) {
	s, err := c.NewSession()
	if err != nil {
		return nil, "session_denied"
	}
	defer s.Close()
	var out bounded
	s.Stdout = &out
	if err = s.Run(program); err != nil {
		var missing *ssh.ExitMissingError
		if errors.As(err, &missing) {
			return nil, "interrupted"
		}
		return nil, "exec_failed"
	}
	if out.full {
		return nil, "too_large"
	}
	return parse(out.buf.String())
}
