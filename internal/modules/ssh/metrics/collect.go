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
network() {
  awk -v phase="$1" 'NR==FNR {t=$1; next} FNR>2 && FNR<=67 && $1 ~ /:$/ {
    sub(/:$/, "", $1); printf "net_%s %s %s %s %s\n", phase, t, $1, $2, $10
  }' /proc/uptime /proc/net/dev
}
network before
awk 'NR==1 { print "boot", $1; exit }' /proc/sys/kernel/random/boot_id
awk 'NR<=256 && length($5)<=512 && $6 ~ /^rw(,|$)/ {
  print "mount_id", $1, $3, $5
}' /proc/self/mountinfo
awk 'NR==1 && $1=="cpu" {print "before", $0} /^cpu[0-9]+ /{n++} END{if(n) print "cpus", n}' /proc/stat
printf 'kernel %s\n' "$(uname -r)"
printf 'arch %s\n' "$(uname -m)"
awk '/^PRETTY_NAME=/ {sub(/^PRETTY_NAME=/,""); print "system", $0; exit}' /etc/os-release
awk '/^(model name|Hardware|cpu model)[[:space:]]*:/ {sub(/^[^:]*:[[:space:]]*/,""); print "model", $0; exit}' /proc/cpuinfo
awk 'NR==1 {print "uptime", $1}' /proc/uptime
awk 'NR==1 {print "load", $1, $2, $3}' /proc/loadavg
awk '/^(Mem(Total|Available)|Swap(Total|Free)):/ && $3=="kB" {print $1, $2}' /proc/meminfo
stat -f -c %T /sys/fs/cgroup 2>/dev/null | awk 'NR==1 {print "cgroup", $1}'
# Only inspect installed packages. Do not load CLI plugins, contact a
# registry or open the privileged Docker socket during an SSH sample.
package_version() {
  field=$1; shift
  for package_name in "$@"; do
    if command -v dpkg-query >/dev/null 2>&1; then
      value=$(dpkg-query -W -f='${db:Status-Abbrev} ${Version}' "$package_name" 2>/dev/null) || continue
      case "$value" in 'ii '*) value=${value##* };; *) continue;; esac
    elif command -v rpm >/dev/null 2>&1; then
      value=$(rpm -q --qf '%{VERSION}-%{RELEASE}' "$package_name" 2>/dev/null) || continue
    else
      return
    fi
    printf '%s %s\n' "$field" "$value"
    return
  done
}
package_version docker docker-ce docker.io moby-engine
package_version compose docker-compose-plugin docker-compose-v2 docker-compose
if sleep 1; then
  awk 'NR==1 && $1=="cpu" {print "after", $0; exit}' /proc/stat
  network after
fi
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

func Read(c *ssh.Client, detail *Resources) (*api.SSHServerSample, string) {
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
	raw := out.buf.String()
	sample, status := parse(raw)
	if sample != nil {
		*detail = resources(raw)
	}
	return sample, status
}
