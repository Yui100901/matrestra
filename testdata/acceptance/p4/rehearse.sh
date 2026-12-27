#!/usr/bin/env bash
# Recreate the five-account B1 rehearsal on an isolated Linux test host.
# Usage: bash rehearse.sh /absolute/path/to/host.test [streams]
set -euo pipefail
umask 077
if [[ $# == 2 && $2 == streams && -x $1 ]]; then
  mode=streams
elif [[ $EUID == 0 && $# == 1 && -x $1 ]]; then
  mode=pilot
else
  echo "Supply a host.test binary and either run the pilot as root or select streams" >&2
  exit 2
fi
suite=$(realpath "$1")
source_dir=$(cd "$(dirname "$0")" && pwd -P)
for tool in openssl docker ssh-keygen git curl; do command -v "$tool" >/dev/null; done
if [[ $mode == pilot ]]; then python3 -c 'import requests'; fi
[[ $(docker context inspect --format '{{.Endpoints.docker.Host}}') == unix://* ]]
[[ -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix://* ]]
docker info >/dev/null
root=$(mktemp -d /tmp/matrestra-p4-XXXXXXXXXX)
cd "$root"
export LAB="${root##*/}"
LAB=${LAB,,}
image="matrestra-p4-ssh:$LAB"
labels=(--label matrestra.p4=fixture --label "matrestra.rehearsal=$LAB")

cleanup() {
  result=$?
  set +e
  for key in jenkins gitea test build prod1 prod2; do
    name="$LAB-$key"
    if [[ $(docker inspect --type container -f '{{index .Config.Labels "matrestra.rehearsal"}}' "$name" 2>/dev/null) == "$LAB" ]]; then
      docker rm -fv "$name" >/dev/null || result=1
    fi
  done
  if [[ $(docker network inspect -f '{{index .Labels "matrestra.rehearsal"}}' "$LAB" 2>/dev/null) == "$LAB" ]]; then
    docker network rm "$LAB" >/dev/null || result=1
  fi
  if [[ $(docker image inspect -f '{{index .Config.Labels "matrestra.rehearsal"}}' "$image" 2>/dev/null) == "$LAB" ]]; then
    docker image rm "$image" >/dev/null || result=1
  fi
  for kind in container network image volume; do
    left=$(docker "$kind" ls --filter "label=matrestra.rehearsal=$LAB" -q) || result=1
    [[ -z $left ]] || { echo "Leftover rehearsal $kind" >&2; result=1; }
  done
  cd / || exit 1
  [[ $root =~ ^/tmp/matrestra-p4-[[:alnum:]]{10}$ && -d $root && ! -L $root ]] || exit 1
  rm -rf -- "$root" || result=1
  if [[ $result == 0 && ! -e $root ]]; then echo "Removed isolated fixture $LAB"; fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir pilot
for name in Dockerfile jobs.groovy receive.sh site.sh catalog.sh pilot.py; do
  sed 's/\r$//' "$source_dir/$name" >"pilot/$name"
done

docker build --build-arg SSH_BASE=debian:bookworm-slim "${labels[@]}" -t "$image" - <pilot/Dockerfile
docker network create --internal "${labels[@]}" "$LAB" >/dev/null
targets=(build test prod1 prod2)
for target in "${targets[@]}"; do
  openssl rand -hex 24 >"${target}.pwd"
  mounts=()
  if [[ $mode == streams && $target == test ]]; then
    mounts=(--tmpfs /srv/limited:rw,nosuid,nodev,noexec,size=2m,mode=0700)
  fi
  docker run --detach "${mounts[@]}" --name "$LAB-$target" --hostname "$target" --network "$LAB" --network-alias "$target" "${labels[@]}" --cpus=1 --memory 512m --pids-limit 100 "$image" sh -ec 'ssh-keygen -A; exec /usr/sbin/sshd -D -e -o PermitRootLogin=no -o AllowUsers=ci -o DisableForwarding=yes -o PasswordAuthentication=yes -o UsePAM=no -o HostKey=/etc/ssh/ssh_host_ed25519_key' >/dev/null
  docker exec "$LAB-$target" sh -ec 'for program in python python3 go; do if command -v "$program"; then exit 1; fi; done'
  printf 'ci:%s\n' "$(cat "${target}.pwd")" | docker exec -i "$LAB-$target" chpasswd
  if (( ${#mounts[@]} )); then
    docker exec "$LAB-$target" chown ci:ci /srv/limited
  fi
  docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}:22' "$LAB-$target" >"$target.addr"
  for attempt in {1..50}; do
    docker exec "$LAB-$target" test -f /etc/ssh/ssh_host_ed25519_key.pub && break
    sleep 0.2
  done
  docker exec "$LAB-$target" ssh-keygen -lE sha256 -f /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}' >"$target.pin"
  grep -q '^SHA256:' "$target.pin"
done
for key in prod1 prod2; do
  docker exec -i "$LAB-$key" sh -ec 'cat >/usr/local/bin/check-release;chmod 755 /usr/local/bin/check-release' <<'PROBE'
#!/bin/sh
set -eu
test -f "$1"
grep -q '^A' "$1"
PROBE
done
if [[ $mode == streams ]]; then
  export MATRESTRA_P4_FIXTURE="$root"
  "$suite" -test.v -test.run '^TestOptInP4(Build|Artifacts|Deploy|Release|LargeSource|LargeProducts|NamedProducts|TargetFull)$' -test.count=1 -test.timeout=10m | tee result.log
  for case_name in Build Artifacts Deploy Release LargeSource LargeProducts NamedProducts TargetFull; do
    grep -q "^--- PASS: TestOptInP4$case_name " result.log
  done
  exit 0
fi

test "$(docker network inspect -f '{{.Internal}}' "$LAB")" = true
gw=$(docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' "$LAB")
test -n "$gw";printf '%s' "$gw" >bridge
docker run -d "${labels[@]}" --name "$LAB-gitea" --network "$LAB" --network-alias p4-git --cpus=1 --memory=768m \
  -e GITEA__security__INSTALL_LOCK=true -e GITEA__service__DISABLE_REGISTRATION=true -e GITEA__database__DB_TYPE=sqlite3 \
  -e GITEA__server__ROOT_URL=http://p4-git:3000/ -e GITEA__server__DISABLE_SSH=true -e GITEA__actions__ENABLED=false \
  -e GITEA__webhook__ALLOWED_HOST_LIST="$gw" -e GITEA__mailer__ENABLED=false gitea/gitea:1.22.3 >/dev/null
host=$(docker inspect -f '{{range.NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$LAB-gitea");test -n "$host";printf 'http://%s:3000' "$host" >git.url
curl -fsS --noproxy '*' --retry 12 --retry-connrefused --retry-delay 1 "$(cat git.url)/api/v1/version"
docker exec -u git "$LAB-gitea" gitea admin user create --username drill --email drill@example.test --must-change-password=false --random-password >/dev/null
docker exec -u git "$LAB-gitea" gitea admin user generate-access-token --username drill --token-name isolated --scopes write:repository,write:user --raw >git.token
test -s git.token && test -s git.url
python3 pilot/pilot.py provision
cat >p4-askpass <<'ASK'
#!/bin/sh
case "$1" in
*Username*) printf drill;;
*) cat "$MATRESTRA_P4_FIXTURE/git.token";;
esac
ASK
chmod 700 p4-askpass
for job in site-check catalog-package; do openssl rand -hex 32 >"hook.$job.key"; done

test "$(docker network inspect -f '{{.Internal}}' "$LAB")" = true
test "$(docker inspect -f '{{index .Config.Labels "matrestra.p4"}}' "$LAB-test")" = fixture
test ! -e seed
mkdir -m 755 seed
touch seed/isolated
printf '%s' "$LAB-test" >seed/target
openssl rand -hex 28 >seed/login
ssh-keygen -t ed25519 -C pilot -q -N '' -f seed/key
printf '%s ' "$LAB-test" >seed/known_hosts
docker exec "$LAB-test" cat /etc/ssh/ssh_host_ed25519_key.pub >>seed/known_hosts
chown 1000:1000 seed/key seed/login
chmod 400 seed/key seed/login
chmod 644 seed/known_hosts seed/target seed/isolated pilot/jobs.groovy
docker exec "$LAB-test" sh -ec 'useradd -m -s /bin/sh legacy;install -d -o legacy -g legacy -m 700 /home/legacy/.ssh;install -d -o root -g root -m 755 /srv/bridge;command -v flock'
printf 'legacy:%s\n' "$(openssl rand -hex 24)"|docker exec -i "$LAB-test" chpasswd
{ printf 'restrict,command="/usr/local/bin/p4-receive" '; cat seed/key.pub; } | docker exec -i -u legacy "$LAB-test" sh -ec 'umask 077;cat >/home/legacy/.ssh/authorized_keys'
docker exec -i "$LAB-test" sh -ec 'cat >/usr/local/bin/p4-receive;chmod 755 /usr/local/bin/p4-receive' <pilot/receive.sh
docker exec -i "$LAB-test" sh -ec 'cat >/etc/ssh/sshd_config.d/90-pilot.conf; /usr/sbin/sshd -t; kill -HUP 1' <<'SSH'
AllowUsers legacy
Match User legacy
  AuthenticationMethods publickey
  ForceCommand /usr/local/bin/p4-receive
  DisableForwarding yes
  PermitTTY no
Match all
SSH

docker run -d --name "$LAB-jenkins" "${labels[@]}" --network "$LAB" --cpus=2 --memory=1500m -e JAVA_OPTS="-Xmx900m -Djenkins.install.runSetupWizard=false" \
 --mount "type=bind,src=$PWD/seed,dst=/run/pilot,readonly" --mount "type=bind,src=$PWD/pilot/jobs.groovy,dst=/usr/share/jenkins/ref/init.groovy.d/p4.groovy,readonly" jenkins/jenkins@sha256:adc071b4c1ef3ae1642491f787f7f29f677c228b8dd1deac1365b88c4f8e3407 >/dev/null
host=$(docker inspect -f '{{range.NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$LAB-jenkins");test -n "$host";printf 'http://%s:8080' "$host" >jenkins.url

curl --noproxy '*' -fsS --retry 45 --retry-connrefused --retry-delay 2 "$(cat jenkins.url)/login" >/dev/null
export MATRESTRA_P4_FIXTURE="$root" MATRESTRA_P4_REHEARSAL=1
"$suite" -test.v -test.run '^TestOptInP4Pilot$' -test.count=1 -test.timeout=8m | tee result.log
grep -q '^--- PASS: TestOptInP4Pilot ' result.log
