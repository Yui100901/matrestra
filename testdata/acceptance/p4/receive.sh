#!/bin/sh
# Fixed command for the isolated legacy writer. No shell supplied by the job.
set -eu
umask 077
service=$(cat /etc/p4-service)
case "$service" in ''|*[!a-z0-9_]*) exit 1;; esac
cd "/srv/bridge/$service"
exec 9<.
flock -xn 9
stage=$(mktemp .legacy.XXXXXXXX)
trap 'rm -f -- "$stage"' EXIT
cat >"$stage"
grep -Fx 'A catalog-ready canary true' "$stage" >/dev/null
mv -T "$stage" legacy
sha256sum legacy
