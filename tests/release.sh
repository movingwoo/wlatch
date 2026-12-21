#!/usr/bin/env bash
# Exercise the publisher with the real build and a local stand-in for GitHub CLI.
set -euo pipefail
tag=$1
assets=$(cd "$2" && pwd)
mock=$(mktemp -d)
trap 'rm -rf "$mock"' EXIT

# Release candidates use the same changelog section as the final release.
mkdir "$mock/scripts"
cp scripts/release-notes.sh "$mock/scripts/"
cat > "$mock/CHANGELOG.md" <<'EOF'
# 변경 내역

## 1.2.30 - 2026-03-01

Newer entry

## 1.2.3 - 2026-02-01

<details>
<summary>설치</summary>

- Run `wlatch doctor`

</details>

## 1.2.2 - 2026-01-01

Older entry
EOF
for sample in v1.2.3 v1.2.3-rc.1; do
    notes=$("$mock/scripts/release-notes.sh" "$sample")
    [[ $notes == '<details>'* ]]
    grep -Fxq '<summary>설치</summary>' <<< "$notes"
    grep -Fxq -- '- Run `wlatch doctor`' <<< "$notes"
    grep -Fxq '</details>' <<< "$notes"
    [[ $notes != *'Older entry'* && $notes != *'## 1.2.'* ]]
    [[ $notes == *"/releases/download/$sample/SHA256SUMS)"* ]]
done
[[ $("$mock/scripts/release-notes.sh" v0.0.0-ci.1) == '## Installation'* ]]

cat > "$mock/gh" <<'EOF'
#!/usr/bin/env bash
set -eu
[[ $1 == release ]]
case "$2" in
    view) exit 1 ;;
    create|upload|edit) printf '%s\n' "${@:3}" > "${0%/*}/$2" ;;
    *) exit 2 ;;
esac
EOF
chmod +x "$mock/gh"
export PATH="$mock:$PATH"
[[ $(command -v gh) == "$mock/gh" ]]
./scripts/publish-release.sh "$tag" "$assets"

grep -Fxq "W-Latch $tag" "$mock/create"
grep -Fxq -- --generate-notes "$mock/create"
grep -Fxq -- --draft=false "$mock/edit"
if [[ $tag == *-* ]]; then
    grep -Fxq -- --prerelease "$mock/create"
elif grep -Fxq -- --prerelease "$mock/create"; then
    echo "Stable release marked as a prerelease" >&2
    exit 1
fi

for file in "$assets"/wlatch-* "$assets/SHA256SUMS"; do
    grep -Fxq "$file" "$mock/upload"
    grep -Fq "/releases/download/$tag/${file##*/})" "$mock/create" || {
        echo "Missing download link for ${file##*/}" >&2
        exit 1
    }
done
