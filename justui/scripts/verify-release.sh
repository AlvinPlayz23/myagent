#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
zig=${ZIG:-zig}
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

"$zig" build -Doptimize=ReleaseSmall -Dmarkup=dev -Dsymbols=true -p "$tmp/dev"
"$zig" build -Doptimize=ReleaseSmall -Dmarkup=release -Dsymbols=true -p "$tmp/audit"
"$zig" build -Doptimize=ReleaseSmall -Dmarkup=release -p "$tmp/release"

for example in counter dashboard; do
    nm "$tmp/dev/bin/$example" >"$tmp/dev-symbols"
    nm "$tmp/audit/bin/$example" >"$tmp/release-symbols"
    grep -E 'markup\.(parse|live)\.' "$tmp/dev-symbols" >/dev/null
    if grep -E 'markup\.(parse|live)\.|style\.(utilities|theme|style)\.' "$tmp/release-symbols"; then
        echo "Runtime markup or style code leaked into release: $example" >&2
        exit 1
    fi
    strings "$tmp/release/bin/$example" >"$tmp/release-strings"
    if grep -F 'on:click={' "$tmp/release-strings"; then
        echo "Raw markup leaked into release: $example" >&2
        exit 1
    fi
done

[[ ! -e "$tmp/release/bin/Counter.jui" && ! -e "$tmp/release/bin/Dashboard.jui" ]]
wc -c "$tmp/release/bin/counter" "$tmp/release/bin/dashboard"
JUSTUI_BIN_DIR="$tmp/dev/bin" JUSTUI_RELEASE_BIN_DIR="$tmp/release/bin" ./scripts/verify-native.sh
JUSTUI_RELEASE_BIN_DIR="$tmp/release/bin" ./scripts/verify-accessibility.sh
