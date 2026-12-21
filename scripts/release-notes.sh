#!/bin/sh
set -eu
tag=${1:?expected a release tag}
repo=${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-movingwoo/wlatch}
docs="$repo/blob/$tag/docs"
download="$repo/releases/download/$tag"
package="$download/wlatch-$tag"

case "$tag" in
    v0.2.0|v0.2.0-*)
        cat <<EOF
The CLI, Linux packages, and systemd service now use the name \`wlatch\`. Linux downloads share the same filename prefix across distributions.

- Run \`wlatch doctor\` to check configuration, database permissions, gateway health, proxy routes, and the systemd backup timer.
- The CLI finds the installed configuration on Linux and macOS. Relative database paths resolve from the configuration directory. Listing users, invitations, or passkeys no longer creates a database.
- Set a passkey label with \`wlatch passkey rename 3 "Office key"\` and view it with \`wlatch passkeys\`.

**Upgrading from v0.1.0?** Back up your configuration and database, stop the old service and backup timer, then remove the old package before reinstalling. This release does not migrate data automatically. See the [reinstallation guide]($docs/operations.md#업그레이드).

EOF
        ;;
esac

cat <<EOF
## Installation

| Platform | x86-64 (amd64) | ARM64 (arm64) |
| --- | --- | --- |
| [Ubuntu 24.04]($docs/install.md#ubuntu) | [DEB]($package-linux-amd64.deb) | [DEB]($package-linux-arm64.deb) |
| [Rocky Linux 8–10]($docs/install.md#rocky-linux) | [RPM]($package-linux-amd64.rpm) | [RPM]($package-linux-arm64.rpm) |
| [macOS]($docs/install.md#macos) | [Intel]($package-macos-amd64.tar.gz) | [Apple silicon]($package-macos-arm64.tar.gz) |

Download [SHA256SUMS]($download/SHA256SUMS) alongside your package. Follow the linked platform guide to verify the checksum before installation. Run \`wlatch version\` to confirm \`$tag\`.
EOF
