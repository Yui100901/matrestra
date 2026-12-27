# Only the three built-in read-only diagnostics. No argument splitting,
# evaluation or policy text. Read the whole frame before executing anything.
printf 'matrestra-sh-v1 diagnostic\n'
IFS=' ' read -r verb name
if IFS= read -r extra || [ -n "$extra" ]; then exit 125; fi
case "$name" in
    uptime) set -- /usr/bin/uptime ;;
    kernel) set -- /usr/bin/uname -sr ;;
    disk)   set -- /usr/bin/df -Pk / ;;
    *) exit 125 ;;
esac
[ -x "$1" ] || exit 126
case "$verb" in
    check) exit 0 ;;
    run) env -i PATH=/usr/bin:/bin LANG=C.UTF-8 timeout -s KILL 8 "$@" </dev/null || exit $? ;;
    *) exit 125 ;;
esac
