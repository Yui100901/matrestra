#!/usr/bin/env bash
# One disposable SSH builder. No existing host, user key or exposed LAN port.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
unset DOCKER_HOST DOCKER_CONTEXT DOCKER_TLS DOCKER_TLS_VERIFY DOCKER_CERT_PATH
local_docker() { docker --host=unix:///var/run/docker.sock "$@"; }
image=${MATRESTRA_TEST_RELEASE_IMAGE:-matrestra-pilot:batch3}
[[ $image =~ ^[a-z0-9][a-z0-9./:_-]*$ ]]
root=$(mktemp -d)
builder=
cleanup() {
  if [[ $builder =~ ^[0-9a-f]{64}$ ]]; then
    local_docker stop --time=1 "$builder" >/dev/null || true
  fi
  rm -rf -- "$root"
}
trap cleanup EXIT
builder=$(local_docker run --rm --pull=never -d --label matrestra.pilot=retry \
  --hostname build -p 127.0.0.1::22 "$image" sh -ec '
    ssh-keygen -q -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key
    exec /usr/sbin/sshd -D -e -o PermitRootLogin=no -o AllowUsers=ci -o DisableForwarding=yes \
      -o PasswordAuthentication=yes -o UsePAM=no -o HostKey=/etc/ssh/ssh_host_ed25519_key')
[[ $builder =~ ^[0-9a-f]{64}$ ]]
local_docker port "$builder" 22/tcp >"$root/build.addr"
grep -Eq '^127\.0\.0\.1:[0-9]+$' "$root/build.addr"
openssl rand -hex 24 >"$root/build.pwd"
{ printf 'ci:'; cat "$root/build.pwd"; } | local_docker exec -i "$builder" chpasswd
local_docker exec "$builder" python3 -c '
import socket, time
for attempt in range(60):
    try:
        with socket.create_connection(("127.0.0.1", 22), timeout=0.2):
            break
    except OSError:
        if attempt == 59:
            raise
        time.sleep(0.1)
'
local_docker exec "$builder" ssh-keygen -lE sha256 -f /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}' >"$root/build.pin"
grep -q '^SHA256:' "$root/build.pin"
MATRESTRA_P4_FIXTURE="$root" go test -tags complete ./internal/host -run '^TestOptInP4RetryExit75$' -count=1 -v
