#!/usr/bin/env bash
# The workflow supplies a freshly built directory and a tag in the same repository.
set -euo pipefail
tag=$1
verify=$(cd "$(dirname "$0")" && pwd)/verify-release-go.sh
assets=$(cd "$2" && pwd)
(cd "$assets" && sha256sum -c SHA256SUMS)
"$verify" "$assets"/passkey-gate-*

if ! draft=$(gh release view "$tag" --json isDraft --jq '.isDraft'); then
    flags=(--draft --verify-tag --generate-notes)
    if [[ $tag == *-* ]]; then flags+=(--prerelease); fi
    gh release create "$tag" "${flags[@]}"
    draft=true
fi
if [[ $draft == true ]]; then
    gh release upload "$tag" "$assets"/passkey-gate-* "$assets/SHA256SUMS" --clobber
    gh release edit "$tag" --draft=false
    exit 0
fi

# A release may already be public (web UI or workflow retry). Retain its uploaded
# bytes when completing a partial upload, since a rebuild can have new timestamps.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh release view "$tag" --json assets --jq '.assets[].name' > "$work/existing"
missing=()
for file in "$assets"/passkey-gate-*; do
    name=${file##*/}
    if grep -Fxq "$name" "$work/existing"; then
        gh release download "$tag" --pattern "$name" --dir "$work"
    else
        cp "$file" "$work/$name"
        missing+=("$file")
    fi
done
"$verify" "$work"/passkey-gate-*
(cd "$work" && sha256sum passkey-gate-* > expected)
if grep -Fxq SHA256SUMS "$work/existing"; then
    gh release download "$tag" --pattern SHA256SUMS --dir "$work"
    cmp "$work/expected" "$work/SHA256SUMS"
fi
if (( ${#missing[@]} )); then
    gh release upload "$tag" "${missing[@]}"
fi
if [[ ! -f $work/SHA256SUMS ]]; then
    mv "$work/expected" "$work/SHA256SUMS"
    gh release upload "$tag" "$work/SHA256SUMS"
fi
