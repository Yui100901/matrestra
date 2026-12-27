# matrestra-bootstrap-v1
# Fixed script. Only the binary length, checksum, CPU and fixed operation
# cross this boundary. Job input follows the Go program's ready message.
set -eu
umask 077
PATH=/usr/bin:/bin
export PATH
for tool in uname mktemp head wc sha256sum chmod rm rmdir; do
    command -v "$tool" >/dev/null 2>&1 || exit 1
done
printf 'matrestra-v1 %s %s\n' "$(uname -s)" "$(uname -m)"
IFS=' ' read -r size digest arch action
case "$size" in ''|*[!0-9]*) exit 1 ;; esac
case "$action" in build|deploy|logs|ops) ;; *) exit 1 ;; esac
base="${TMPDIR:-/tmp}"
case "$base" in /*) ;; *) exit 1 ;; esac
dir=$(mktemp -d "$base/matrestra-runner.XXXXXXXXXX")
cleanup() {
    rm -f "$dir/program"
    rmdir "$dir"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
head -c "$size" > "$dir/program"
[ "$(wc -c < "$dir/program")" -eq "$size" ] || exit 1
actual=$(sha256sum < "$dir/program")
[ "${actual%% *}" = "$digest" ] || exit 1
chmod 700 "$dir/program"
"$dir/program" "$arch" "$action"
