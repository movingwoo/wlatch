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
The CLI, Linux packages, and systemd service have been renamed from \`passkey-gate\` to \`wlatch\`. Both DEB and RPM filenames now include \`linux\`.

**Upgrading from v0.1.0?** Back up your configuration and database before installing. On Linux, stop the old service and backup timer and remove the old package. The default database filename has changed to \`wlatch.db\`. Follow the [upgrade guide]($docs/operations.md#업그레이드) to keep your existing users and passkeys. Data is not migrated automatically.

- After setup, run \`sudo -u wlatch wlatch doctor\` on Linux or \`"\$HOME/.local/bin/wlatch" doctor\` on macOS. It checks configuration, database permissions, gateway health, proxy routes, and the systemd backup timer where applicable.
- The CLI finds the installed configuration on Linux and macOS. Relative database paths resolve from the directory containing the actual configuration file. Listing users, invitations, or passkeys no longer creates a database.
- The new \`wlatch passkey rename\` command sets a [passkey label]($docs/operations.md#사용자-관리) that appears in \`wlatch passkeys\`.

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

Download [SHA256SUMS]($download/SHA256SUMS) alongside your package. In the linked platform guide, set \`tag=$tag\` to verify the checksum before installation. Confirm that \`wlatch version\` on Linux or \`"\$HOME/.local/bin/wlatch" version\` on macOS prints \`$tag\`.
EOF
