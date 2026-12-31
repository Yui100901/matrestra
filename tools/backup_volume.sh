#!/usr/bin/env bash
# A separate, empty 8 MiB tmpfs per attempt. No host volume is shared.
set -euo pipefail
test "$#" = 1 && test -x "$1" || { echo 'usage: tools/backup_volume.sh <Linux CLI>' >&2; exit 2; }
image='python:3.12-slim@sha256:df5f432ededef71dda688441d1e57f631b2427541ac6cce5cf65da41745d3f76'
work=$(mktemp -d)
trap 'rm -r -- "$work"' EXIT
install -m 0755 "$1" "$work/matrestra"
install -m 0644 tools/backup_{limits,space}.py "$work"
for kind in database managed; do
  tar -C "$work" -cf - matrestra backup_limits.py backup_space.py |
    docker run -i --rm --network none --read-only --user 1000:1000 --cap-drop ALL \
      --security-opt no-new-privileges --memory 256m --pids-limit 96 \
      --tmpfs /tmp:rw,noexec,nosuid,nodev,size=32m,mode=0700,uid=1000,gid=1000 \
      --tmpfs /runner:rw,exec,nosuid,nodev,size=64m,mode=0700,uid=1000,gid=1000 \
      --tmpfs /pressure:rw,noexec,nosuid,nodev,size=8m,mode=0700,uid=1000,gid=1000 \
      -w /runner "$image" sh -ec '
        tar --no-same-owner -xf -
        exec python3 -B -c "$1" "$2"
      ' test '
import os, sys, tempfile
from pathlib import Path
from backup_space import SIZE, available, exercise, require, reserve
volume = Path("/pressure")
require(os.geteuid() != 0 and volume.is_mount() and available(volume) == SIZE
        and not any(volume.iterdir()), "expected an empty isolated 8 MiB tmpfs")
with tempfile.TemporaryDirectory(dir="/tmp") as folder:
    root = Path(folder)
    require(root.stat().st_dev != volume.stat().st_dev, "source volume not isolated")
    exercise(Path("/runner/matrestra"), root, sys.argv[1] == "managed",
             destination=volume, reserve=reserve)
' "$kind"
done
