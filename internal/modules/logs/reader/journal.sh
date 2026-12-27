# Use a private checkpoint, never a browser cursor. Older journalctl
# implementations without field projection can use the verified reader.
command -v head >/dev/null || unavailable
case "$(env -i PATH=/usr/bin:/bin LANG=C timeout -s KILL 1 journalctl --help 2>/dev/null)" in
    *--output-fields*) ;;
    *) unavailable ;;
esac
printf 'matrestra-sh-v1 journal\n'
IFS= read -r unit
IFS= read -r cursor
if IFS= read -r extra || [ -n "$extra" ]; then exit 1; fi
case "$unit" in
    *[!a-zA-Z0-9_.@-]*|[!a-zA-Z0-9]*) exit 1 ;;
    *.service) ;;
    *) exit 1 ;;
esac
[ "${#unit}" -le 109 ] && [ "${#cursor}" -le 1024 ] || exit 1
if [ -n "$cursor" ]; then set -- --cursor "$cursor"; else set -- --lines 64; fi

# 128 rows plus the inclusive cursor and one lookahead. Keep journalctl's
# exit status distinct from head's, including SIGPIPE at the page boundary.
exec 3>&1
status=$(
    {
        {
            code=0
            env -i PATH=/usr/bin:/bin LANG=C.UTF-8 timeout -s KILL 5 journalctl \
                --no-pager --quiet --output=json --output-fields=MESSAGE --unit "$unit" "$@" </dev/null || code=$?
            printf '%s\n' "$code" >&4
        } | head -n 130 >&3
    } 4>&1
)
case "$status" in 0|141) exit "$status" ;; *) exit 1 ;; esac
