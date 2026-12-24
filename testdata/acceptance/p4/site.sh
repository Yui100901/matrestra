#!/bin/sh
set -eu
test "$(cat "$1/title")" = site-ready
printf '<title>%s</title>\n' "$(cat "$1/title")"
