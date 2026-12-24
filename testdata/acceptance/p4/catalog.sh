#!/bin/sh
set -eu
version=$(cat "$1/version")
case "$version" in A|B) ;; *) exit 1;; esac
test "$FLAVOR" = canary
test "$VERBOSE" = true
printf '%s catalog-ready %s %s\n' "$version" "$FLAVOR" "$VERBOSE"
