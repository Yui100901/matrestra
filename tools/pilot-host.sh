#!/usr/bin/env bash
# One disposable loopback SSH target. No access to a host's system journal.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
unset DOCKER_HOST DOCKER_CONTEXT DOCKER_TLS DOCKER_TLS_VERIFY DOCKER_CERT_PATH
local_docker() { docker --host=unix:///var/run/docker.sock "$@"; }
image=${MATRESTRA_TEST_JOURNAL_IMAGE:-matrestra-pilot:journal}
[[ $image =~ ^[a-z0-9][a-z0-9./:_-]*$ ]]
go run ./tools/executors
target=
cleanup() {
  if [[ $target =~ ^[0-9a-f]{64}$ ]]; then
    local_docker stop --time=1 "$target" >/dev/null || true
  fi
}
trap cleanup EXIT
target=$(local_docker run --rm --pull=never -d --label matrestra.pilot=host \
  -p 127.0.0.1::22 "$image" sh -ec '
    ssh-keygen -q -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key
    exec /usr/sbin/sshd -D -e -o PermitRootLogin=no -o AllowUsers=ci -o DisableForwarding=yes \
      -o PasswordAuthentication=yes -o UsePAM=no -o HostKey=/etc/ssh/ssh_host_ed25519_key')
[[ $target =~ ^[0-9a-f]{64}$ ]]
local_docker exec -i "$target" sh -eu <<'SETUP'
for bin in python python3 go; do
    if command -v "$bin"; then exit 1; fi
done
id=$(cat /etc/machine-id)
test "${#id}" = 32
mkdir -p "/run/log/journal/$id"
chown ci:ci "/run/log/journal/$id"
chmod 1777 /var/log
cat >/usr/local/bin/matrestra-test-journal <<'IMPORT'
#!/bin/sh
set -eu
id=$(cat /etc/machine-id)
at=$(date +%s%6N)
emit() {
    printf '__REALTIME_TIMESTAMP=%s\n_BOOT_ID=%s\n_MACHINE_ID=%s\n_SYSTEMD_UNIT=%s\nMESSAGE=test-%s\n\n' \
        "$at" "$id" "$id" "$1" "$2"
}
if [ "$2" = burst ]; then
    i=0
    while [ "$i" -lt 300 ]; do
        emit "$1" "burst-$i"
        at=$((at+1))
        i=$((i+1))
    done
else
    emit "$1" "$2"
fi |
    /lib/systemd/systemd-journal-remote --output="/run/log/journal/$id/system.journal" -
IMPORT
chmod 755 /usr/local/bin/matrestra-test-journal
SETUP
local_docker exec "$target" bash -ec '
  for ((i=0;i<60;i++)); do
    if (exec 3<>/dev/tcp/127.0.0.1/22) 2>/dev/null; then exit 0; fi
    sleep 0.1
  done
  exit 1'
address=$(local_docker port "$target" 22/tcp)
[[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]]
pin=$(local_docker exec "$target" ssh-keygen -lE sha256 -f /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}')
[[ $pin == SHA256:* ]]
password=$(openssl rand -hex 24)
printf 'ci:%s\n' "$password" | local_docker exec -i "$target" chpasswd
MATRESTRA_TEST_SSH_ADDRESS="$address" MATRESTRA_TEST_SSH_USER=ci \
  MATRESTRA_TEST_SSH_PASSWORD="$password" MATRESTRA_TEST_SSH_PIN="$pin" \
  MATRESTRA_TEST_SSH_LOGS=1 MATRESTRA_TEST_SSH_JOURNAL_FIXTURE=1 \
  MATRESTRA_TEST_SSH_OPS=1 MATRESTRA_TEST_SSH_ASSISTANT=1 \
  go test -count=1 -tags complete -v ./internal/host \
    -run '^TestOptIn(AssistantHostDiagnostics|HostLogs|HostOps)$'
local_docker exec "$target" sh -ec 'test -z "$(find /tmp /var/log -name "matrestra-*" -print -quit)"'
