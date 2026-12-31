#!/usr/bin/env bash
# Run from the repository root. All executable artifacts are disposable.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
python3 -B -m unittest discover -s tools
go mod verify
go generate ./api ./internal/host
git diff --exit-code HEAD -- internal/host/assembly_*_gen.go web/assemblies
sqlc generate
git diff --exit-code HEAD -- ':(glob)internal/**/dbgen/*.go'
git diff --exit-code HEAD -- web/src/api/generated.ts
test -z "$(gofmt -l cmd internal tools api protocol sdk examples)"
export CGO_ENABLED=0
go list -deps ./examples/... > "$tmp/client-deps"
if grep -q '^github.com/Yui100901/matrestra/internal/' "$tmp/client-deps"; then
  echo "The public example depends on server internals" >&2
  exit 1
fi
go vet ./...
go vet -tags license ./cmd/matrestra ./internal/host
go vet -tags containers ./cmd/matrestra ./internal/host
go vet -tags notifications ./cmd/matrestra ./internal/host
go vet -tags complete ./cmd/matrestra ./internal/host
go vet -tags resources ./cmd/matrestra ./internal/host
go test -count=1 ./...
for tag in license complete; do
  go test -count=1 -tags "$tag" ./internal/host -run '^TestInstallationRootPackage$'
done
for tag in resources license sensors wss mqtt iot complete; do
  go test -count=1 -tags "$tag" ./internal/host -run '^TestHTTPS|^TestWSS|^TestMQTT|^TestBatch|^TestSeatsLiveHooks'
done
for tag in flows iot rooms complete; do
  go test -count=1 -tags "$tag" ./internal/host -run '^TestScene|^TestClient|^TestOpen'
done
go test -tags complete -count=1 -run '^TestRecoverySnapshotDeliveryFiles$|^TestAssistantDiagnostics$|^TestHostConfigurationSummary$|^TestNotificationSources|^TestGraph(DeviceLogSignals|PropertyQuality|SignalCatalog)$' ./internal/host
GOOS=linux GOARCH=amd64 go build -trimpath -o "$tmp/matrestra-node" ./cmd/matrestra-node
GOOS=windows GOARCH=amd64 go build -trimpath -o "$tmp/matrestra-node.exe" ./cmd/matrestra-node
GOOS=linux GOARCH=amd64 go build -trimpath -o "$tmp/matrestra" ./cmd/matrestra
GOOS=windows GOARCH=amd64 go build -trimpath -o "$tmp/matrestra.exe" ./cmd/matrestra
if [[ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" == linux/amd64 ]]; then
  python3 tools/smoke.py "$tmp/matrestra"
  python3 -B tools/backup_limits.py "$tmp/matrestra"
fi
python3 -B tools/packages.py
