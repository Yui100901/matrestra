#!/usr/bin/env bash
# Run the simulated service only on this script's disposable containers.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
go run ./tools/executors
test -f web/dist-complete/index.html || { echo "Build the complete console first" >&2; exit 1; }
unset DOCKER_HOST DOCKER_CONTEXT DOCKER_TLS DOCKER_TLS_VERIFY DOCKER_CERT_PATH
local_docker() { docker --host=unix:///var/run/docker.sock "$@"; }
image=${MATRESTRA_TEST_RELEASE_IMAGE:-matrestra-pilot:batch3}
[[ $image =~ ^[a-z0-9][a-z0-9./:_-]*$ ]]
root=$(mktemp -d)
containers=()
cleanup() {
  if ((${#containers[@]})); then
    local_docker stop --time=1 "${containers[@]}" >/dev/null || true
  fi
  rm -rf -- "$root"
}
trap cleanup EXIT
CGO_ENABLED=0 GOOS=linux GOARCH="$(local_docker image inspect "$image" --format '{{.Architecture}}')" \
  go build -trimpath -o "$root/check-quote" testdata/acceptance/p4/quote.go
wait_port() {
  local_docker exec "$1" bash -ec '
    for ((i=0;i<60;i++)); do
      if (exec 3<>/dev/tcp/127.0.0.1/"$1") 2>/dev/null; then exit 0; fi
      sleep 0.1
    done
    exit 1' bash "$2"
}
for host in build test prod1 prod2; do
  id=$(local_docker run --rm --pull=never -d --label matrestra.pilot=release \
    --hostname "$host" -p 127.0.0.1::22 "$image" sh -ec '
      ssh-keygen -q -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key
      exec /usr/sbin/sshd -D -e -o PermitRootLogin=no -o AllowUsers=ci -o DisableForwarding=yes \
        -o PasswordAuthentication=yes -o UsePAM=no -o HostKey=/etc/ssh/ssh_host_ed25519_key')
  [[ $id =~ ^[0-9a-f]{64}$ ]]
  containers+=("$id")
  local_docker port "$id" 22/tcp >"$root/$host.addr"
  grep -Eq '^127\.0\.0\.1:[0-9]+$' "$root/$host.addr"
  openssl rand -hex 24 >"$root/$host.pwd"
  { printf 'ci:'; cat "$root/$host.pwd"; } | local_docker exec -i "$id" chpasswd
  wait_port "$id" 22
  local_docker exec "$id" ssh-keygen -lE sha256 -f /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}' >"$root/$host.pin"
  grep -q '^SHA256:' "$root/$host.pin"
  local_docker exec -i "$id" sh -ec 'cat >/usr/local/bin/check-quote; chmod 755 /usr/local/bin/check-quote' <"$root/check-quote"
  if [[ $host != build ]]; then
    local_docker exec -d -u ci "$id" /usr/local/bin/check-quote serve
    wait_port "$id" 8181
  fi
done
[[ $(sort -u "$root"/*.pin | wc -l) == 4 ]]
MATRESTRA_P4_FIXTURE="$root" MATRESTRA_TEST_QUOTE=1 \
  go test -tags complete ./internal/host -run '^TestOptInQuote(GateStops|Release)$' -count=1 -v
