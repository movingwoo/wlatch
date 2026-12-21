#!/usr/bin/env bash
# The workflow supplies a freshly built directory and a tag in the same repository.
set -euo pipefail
tag=$1
scripts=$(cd "$(dirname "$0")" && pwd)
verify="$scripts/verify-release-go.sh"
assets=$(cd "$2" && pwd)
(cd "$assets" && sha256sum -c SHA256SUMS)
packages=("$assets"/wlatch-"$tag"-*)
"$verify" "${packages[@]}"

title="W-Latch $tag"
notes=$("$scripts/release-notes.sh" "$tag")
edits=()
if release=$(gh release view "$tag" --json isDraft,name,body); then
    draft=$(jq -r '.isDraft' <<< "$release")
    if [[ $(jq -r '.name' <<< "$release") != "$title" ]]; then edits+=(--title "$title"); fi
    # Preserve release notes written in the UI or generated on an earlier run.
    if [[ -z $(jq -r '.body // empty' <<< "$release") ]]; then edits+=(--notes "$notes"); fi
else
    flags=(--draft --verify-tag --title "$title" --notes "$notes" --generate-notes)
    if [[ $tag == *-* ]]; then flags+=(--prerelease); fi
    gh release create "$tag" "${flags[@]}"
    draft=true
fi
if [[ $draft == true ]]; then
    gh release upload "$tag" "${packages[@]}" "$assets/SHA256SUMS" --clobber
    edits+=(--draft=false)
    gh release edit "$tag" "${edits[@]}"
    exit 0
fi

# A release may already be public (web UI or workflow retry). Retain its uploaded
# bytes when completing a partial upload, since a rebuild can have new timestamps.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh release view "$tag" --json assets --jq '.assets[].name' > "$work/existing"
missing=()
for file in "${packages[@]}"; do
    name=${file##*/}
    if grep -Fxq "$name" "$work/existing"; then
        gh release download "$tag" --pattern "$name" --dir "$work"
    else
        cp "$file" "$work/$name"
        missing+=("$file")
    fi
done
"$verify" "$work"/wlatch-*
(cd "$work" && sha256sum wlatch-* > expected)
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
if (( ${#edits[@]} )); then
    gh release edit "$tag" "${edits[@]}"
fi
