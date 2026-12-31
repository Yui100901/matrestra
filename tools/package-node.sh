#!/bin/bash
# Build independent offline bundles. No publication, install or service changes.
set -euo pipefail
version=${1:-1.0.0}
[[ $version =~ ^1\.[0-9]+\.[0-9]+$ ]] || exit 2
out="out/node/$version"
mkdir -p "$out"
for os in linux windows; do
  for arch in amd64 arm64; do
    name=matrestra-node-$version-$os-$arch
    dir="$out/$name"
    mkdir "$dir"
    binary=matrestra-node
    if [[ $os == windows ]]; then
      binary+=.exe
      cp packaging/node/manage.ps1 "$dir"
    else
      cp packaging/node/manage.sh packaging/node/matrestra-node.service "$dir"
    fi
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-X main.version=$version" -o "$dir/$binary" ./cmd/matrestra-node
    cp LICENSE docs/node-{agent,service}.md "$dir"
    (cd "$dir" && sha256sum ./* > SHA256SUMS && sha256sum -c SHA256SUMS)
    (cd "$out" && python3 -m zipfile -c "$name.zip" "$name" && sha256sum "$name.zip" > "$name.zip.sha256")
  done
done
