# matrestra-bootstrap-v2
# Only the image size, checksum, CPU and fixed operation cross this boundary.
# Job input follows the Go program's ready message and never enters the cache.
set -eu
umask 077
PATH=/usr/bin:/bin
export PATH
unset CDPATH
for tool in uname mktemp head wc sha256sum chmod rm rmdir; do
    command -v "$tool" >/dev/null 2>&1 || exit 1
done
printf 'matrestra-v2 %s %s\n' "$(uname -s)" "$(uname -m)"
IFS=' ' read -r size digest arch action
case "$size" in ''|*[!0-9]*|0) exit 1 ;; esac
case "$digest" in *[!0-9a-f]*) exit 1 ;; esac
[ "${#digest}" = 64 ] || exit 1
case "$arch" in amd64|arm64|arm|386|riscv64|ppc64le|s390x) ;; *) exit 1 ;; esac
case "$action" in
    build|deploy) family=delivery ;;
    logs|ops|archive) family=ops ;;
    *) exit 1 ;;
esac
base="${TMPDIR:-/tmp}"
case "$base" in /*) ;; *) exit 1 ;; esac
dir=$(mktemp -d "$base/matrestra-runner.XXXXXXXXXX")
program=$dir/program
cleanup() {
    rm -f "$program"
    rmdir "$dir"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

verified() {
    [ "$(wc -c < "$program")" -eq "$size" ] || return 1
    actual=$(sha256sum < "$program") || return 1
    [ "${actual%% *}" = "$digest" ]
}
upload() {
    printf 'matrestra-v2 upload %s\n' "$digest"
    head -c "$size" > "$program"
    verified
}

# Anchor relative operations in private, account-owned directories. A
# read-only home or a minimal system may only support one-shot execution.
private_dir() {
    mkdir "$1" 2>/dev/null || :
    [ ! -L "$1" ] && cd -P "$1" &&
        [ "$(stat -c '%u:%a' .)" = "$uid:700" ]
}
cache() {
    case "${HOME:-}" in /*) ;; *) return 1 ;; esac
    for tool in stat id mkdir mv flock; do
        command -v "$tool" >/dev/null 2>&1 || return 1
    done
    uid=$(id -u) || return 1
    cd -P "$HOME" && [ "$(pwd -P)" = "$HOME" ] || return 1
    case "$(stat -c '%u:%a' .)" in
        "$uid":[0-7][0145][0145]) ;;
        *) return 1 ;;
    esac
    private_dir .matrestra-executors-v1 && private_dir "$family-$arch" || return 1
    [ -w . ] || return 1
    exec 9<.
    flock -x 9
}
regular() {
    [ ! -L "$1" ] && [ -f "$1" ] && [ "$(stat -c '%u:%a:%h' "$1")" = "$uid:600:1" ]
}
# Use two slots for rolling upgrades. A digest is the version, never trust
# a name, an mtime or an earlier connection's verdict. Execute only the
# independently verified private copy, even on a noexec home filesystem.
prepare() (
    if ! cache 2>/dev/null; then
        upload
        exit
    fi
    for slot in current previous; do
        if regular "$slot" && [ "$(stat -c %s "$slot")" = "$size" ] &&
           head -c "$size" < "$slot" > "$program" && verified; then
            printf 'matrestra-v2 cached %s\n' "$digest"
            exit
        fi
    done
    upload
    # Publication is optional. Never overwrite unexpected files or follow
    # links. The lock belongs to this subshell, not to the business job.
    for slot in current previous; do
        if [ -L "$slot" ] || { [ -e "$slot" ] && ! regular "$slot"; }; then exit 0; fi
    done
    stage=$(mktemp .image.XXXXXXXXXX) || exit 0
    trap 'rm -f "$stage"' EXIT
    head -c "$size" < "$program" > "$stage" || exit 0
    if [ -f current ]; then mv -fT current previous || exit 0; fi
    mv -fT "$stage" current || exit 0
)
prepare
chmod 700 "$program"
"$program" "$arch" "$action"
