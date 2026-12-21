#!/bin/sh
# Inspect the executable actually included in each distribution package.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
expected=go$(cat "$root/.go-version")
work=$(mktemp -d)
trap 'rm -rf "$work"' 0
trap 'exit 1' HUP INT TERM
[ "$#" -gt 0 ] || { echo "pass at least one release package" >&2; exit 1; }
for asset do
    case "$asset" in
        *.deb)
            bsdtar -xOf "$asset" 'data.tar.*' > "$work/data.tar"
            bsdtar -xOf "$work/data.tar" '*/bin/wlatch' > "$work/wlatch" ;;
        *.rpm) bsdtar -xOf "$asset" '*/bin/wlatch' > "$work/wlatch" ;;
        *.tar.gz) bsdtar -xOf "$asset" '*/wlatch' > "$work/wlatch" ;;
        *) echo "unknown package: $asset" >&2; exit 1 ;;
    esac
    actual=$(go version -m "$work/wlatch" | awk 'NR == 1 { print $NF }')
    [ "$actual" = "$expected" ] || { echo "$asset: expected $expected, found $actual" >&2; exit 1; }
done
