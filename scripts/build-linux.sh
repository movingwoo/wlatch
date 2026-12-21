#!/bin/sh
# Build portable Linux server bundles on a Go build host. Production hosts need no compiler.
exec "$(dirname "$0")/build-release.sh" --linux "$@"
