#!/bin/sh
set -eu
tag=${1:?expected a release tag}
repo=${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-movingwoo/wlatch}
docs="$repo/blob/$tag/docs"
download="$repo/releases/download/$tag"
package="$download/wlatch-$tag"

# Prereleases share the base version's notes but keep their own download links.
version=${tag#v}
version=${version%%-*}
changes=$(awk -v version="$version" '
    /^##[[:space:]]/ {
        if (selected) exit
        selected = ($2 == version)
        next
    }
    selected && (started || NF) { print; started = 1 }
' "$(dirname "$0")/../CHANGELOG.md")
if [ -n "$changes" ]; then
    printf '%s\n\n' "$changes"
fi

cat <<EOF
## Installation

| Platform | x86-64 (amd64) | ARM64 (arm64) |
| --- | --- | --- |
| [Ubuntu 24.04]($docs/install.md#ubuntu) | [DEB]($package-linux-amd64.deb) | [DEB]($package-linux-arm64.deb) |
| [Rocky Linux 8–10]($docs/install.md#rocky-linux) | [RPM]($package-linux-amd64.rpm) | [RPM]($package-linux-arm64.rpm) |
| [macOS]($docs/install.md#macos) | [Intel]($package-macos-amd64.tar.gz) | [Apple silicon]($package-macos-arm64.tar.gz) |

Download [SHA256SUMS]($download/SHA256SUMS) alongside your package. In the linked platform guide, set \`tag=$tag\` to verify the checksum before installation. Confirm that \`wlatch version\` on Linux or \`"\$HOME/.local/bin/wlatch" version\` on macOS prints \`$tag\`.
EOF
