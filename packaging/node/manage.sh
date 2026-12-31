#!/bin/bash
# Explicit, local administration. Never install or elevate on invocation of
# the agent itself. A dedicated unprivileged account must already exist.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
name=matrestra-node
home=/opt/$name
state=/var/lib/$name
unit=/etc/systemd/system/$name.service
bin=$home/$name
fail() { printf '%s\n' "$1" >&2; exit 1; }
[[ $EUID == 0 ]] || fail 'Run as an administrator'
[[ ! -L $home && ! -L $state && ! -L $unit ]] || fail 'Unexpected link'
if [[ -e $home ]]; then
  [[ $(stat -c %u:%a "$home") == 0:755 && -f $home/managed-v1 ]] || fail 'Unmanaged installation directory'
fi
if [[ -e $unit ]]; then
  [[ -f $home/unit && -f $unit ]] && cmp -s "$unit" "$home/unit" || fail 'Existing unit is not managed by this installer'
fi
verify() {
  [[ $2 =~ ^[0-9a-f]{64}$ && -f $1 && ! -L $1 ]] || fail 'Missing binary or expected SHA-256'
  install -m 0755 "$1" "$home/candidate"
  [[ $(sha256sum "$home/candidate" | cut -d' ' -f1) == "$2" ]] || fail 'Binary digest mismatch'
  case $(uname -m) in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; *) fail 'Unsupported architecture' ;; esac
  local version
  version=$("$home/candidate" version)
  [[ $version =~ ^matrestra-node\ 1\.[0-9]+\.[0-9]+\ linux/$arch\ device-v1\ state-v1$ ]] || fail 'Incompatible release'
}
installed() { [[ -f $unit && -x $bin ]] || fail 'Install first'; }
start() {
  systemctl start "$name" || return 1
  sleep 2
  systemctl is-active --quiet "$name"
}
case ${1:-} in
  install)
    [[ $# -ge 3 && $# -le 5 ]] || fail 'install BINARY SHA256 [--metrics] [--diagnostics]'
    options=
    for option in "${@:4}"; do
      [[ $option == --metrics || $option == --diagnostics ]] || fail 'Unknown install option'
      [[ $options != *"$option"* ]] || fail 'Duplicate install option'
      options+=" $option"
    done
    [[ $(id -u "$name") != 0 && $(id -gn "$name") == "$name" ]] || fail 'Create the dedicated service account first'
    if [[ ! -e $home ]]; then
      [[ ! -e $unit ]] && ! systemctl cat "$name" >/dev/null 2>&1 || fail 'Service name already used'
      install -d -m 0755 "$home"
      touch "$home/managed-v1"
    fi
    verify "$2" "$3"
    if [[ -e $bin ]] && ! cmp -s "$bin" "$home/candidate"; then fail 'Use upgrade for a different binary'; fi
    if [[ -e $state ]]; then
      [[ -d $state && $(stat -c %U:%a "$state") == "$name:700" ]] || fail 'Check state ownership'
    else
      install -d -o "$name" -g "$name" -m 0700 "$state"
    fi
    template=$(dirname -- "$0")/$name.service
    sed "/^ExecStart=/s/$/$options/" "$template" > "$home/unit.new"
    if [[ -f $unit ]] && ! cmp -s "$unit" "$home/unit.new"; then fail 'Uninstall retaining state before changing options'; fi
    mv -f "$home/candidate" "$bin"
    mv -f "$home/unit.new" "$home/unit"
    install -m 0644 "$home/unit" "$unit"
    systemctl daemon-reload
    systemctl enable "$name"
    "$bin" version
    ;;
  start) installed; start ;;
  stop) installed; systemctl stop "$name" ;;
  restart) installed; systemctl stop "$name"; start ;;
  status) installed; "$bin" version; systemctl show "$name" -p ActiveState -p SubState -p MainPID -p User ;;
  upgrade|rollback)
    installed
    if [[ $1 == upgrade ]]; then
      [[ $# == 3 ]] || fail 'upgrade BINARY SHA256'
      verify "$2" "$3"
    else
      [[ -f $home/previous && -f $home/previous.sha256 ]] || fail 'No previous release'
      verify "$home/previous" "$(cat "$home/previous.sha256")"
    fi
    running=no
    if systemctl is-active --quiet "$name"; then running=yes; fi
    cp -p "$bin" "$home/previous.new"
    sha256sum "$home/previous.new" | cut -d' ' -f1 > "$home/previous.sha256"
    mv -f "$home/previous.new" "$home/previous"
    systemctl stop "$name"
    mv -f "$home/candidate" "$bin"
    if [[ $running == yes ]] && ! start; then
      systemctl stop "$name"
      cp -p "$home/previous" "$bin"
      start || fail 'Old release restored. Check identity before restarting.'
      fail 'Upgrade failed. Old release restarted.'
    fi
    "$bin" version
    ;;
  uninstall)
    [[ $# == 1 || ( $# == 2 && $2 == --purge-after-revocation ) ]] || fail 'uninstall [--purge-after-revocation]'
    if [[ -f $unit ]]; then
      systemctl disable --now "$name"
      rm -f -- "$unit"
      systemctl daemon-reload
    fi
    if [[ -f $home/managed-v1 ]]; then
      rm -f -- "$bin" "$home"/{unit,unit.new,previous,previous.new,previous.sha256,candidate,managed-v1}
      rmdir "$home" || fail 'Other files retained. Inspect installation directory.'
    fi
    if [[ ${2:-} == --purge-after-revocation && -d $state ]]; then
      [[ $(stat -c %U:%a "$state") == "$name:700" ]] || fail 'Unmanaged state directory'
      rm -f -- "$state/identity.json" "$state/diagnostic.json" "$state/node.lock" "$state"/.identity-*
      rmdir "$state" || fail 'Unrecognized state files retained'
    fi
    ;;
  *) fail 'install | start | stop | restart | status | upgrade | rollback | uninstall' ;;
esac
