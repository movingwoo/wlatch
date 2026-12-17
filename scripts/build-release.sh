#!/bin/sh
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
usage() { echo "Usage: $0 vMAJOR.MINOR.PATCH[-PRERELEASE] [OUTPUT_DIR]" >&2; exit 2; }
[ "$#" -ge 1 ] && [ "$#" -le 2 ] || usage
mode=$1
if [ "$mode" = --linux ]; then
    version=dev
    out=${2:-"$root/dist"}
else
    version=$1
    case "$version" in *[!a-zA-Z0-9.-]*) usage ;; esac
    printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$' || usage
    command -v nfpm >/dev/null || { echo "nfpm is required for .deb and .rpm packages" >&2; exit 1; }
    out=${2:-"$root/dist/$version"}
fi
mkdir -p "$out"
out=$(CDPATH='' cd "$out" && pwd)
stage=$(mktemp -d "$out/.wlatch-build.XXXXXXXX")
trap 'rm -rf "$stage"' 0
trap 'exit 1' HUP INT TERM
mkdir "$stage/assets"
cd "$root"
GOTOOLCHAIN=go$(cat .go-version)
export GOTOOLCHAIN

build_binary() {
    CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -trimpath -buildvcs=false \
        -ldflags="-s -w -X main.version=$version" -o "$3" ./cmd/passkey-gate
}

copy_examples() {
    mkdir -p "$1/deploy" "$1/docs"
    cp -R deploy/caddy deploy/nginx "$1/deploy/"
    cp docs/install.md docs/proxy.md docs/operations.md "$1/docs/"
    cp LICENSE THIRD_PARTY_NOTICES README.md config.example.yaml "$1/"
}

archive() {
    dest="$stage/$3"
    copy_examples "$dest"
    if [ "$1" = linux ]; then cp -R deploy/systemd "$dest/deploy/"; fi
    build_binary "$1" "$2" "$dest/passkey-gate"
    COPYFILE_DISABLE=1 tar --format=ustar -C "$stage" -czf "$stage/assets/$3.tar.gz" "$3"
}

if [ "$mode" != --linux ]; then
    native="$stage/native"
    copy_examples "$native/examples"
    cp -R deploy/systemd "$native/units"
    cp packaging/*.sh packaging/nfpm.yaml "$native/"
    sed 's|/usr/local/bin/passkey-gate|/usr/bin/passkey-gate|' deploy/systemd/passkey-gate.service > "$native/units/passkey-gate.service"
    sed 's|^db_path: .*|db_path: /var/lib/wlatch/passkey-gate.db|' config.example.yaml > "$native/service-config.yaml"
    export WLATCH_PACKAGE_VERSION="${version#v}"
fi
for arch in amd64 arm64; do
    if [ "$mode" = --linux ]; then
        archive linux "$arch" "passkey-gate-linux-$arch"
    else
        build_binary linux "$arch" "$native/passkey-gate"
        (
            cd "$native"
            export WLATCH_PACKAGE_ARCH="$arch"
            nfpm package --packager deb --target "$stage/assets/passkey-gate-$version-ubuntu-$arch.deb"
            nfpm package --packager rpm --target "$stage/assets/passkey-gate-$version-rocky-$arch.rpm"
        )
        archive darwin "$arch" "passkey-gate-$version-macos-$arch"
    fi
done

cd "$stage/assets"
"$root/scripts/verify-release-go.sh" passkey-gate-*
if command -v sha256sum >/dev/null 2>&1; then
    sha256sum passkey-gate-* > SHA256SUMS
else
    shasum -a 256 passkey-gate-* > SHA256SUMS
fi
mv passkey-gate-* "$out/"
mv SHA256SUMS "$out/"
cat "$out/SHA256SUMS"
