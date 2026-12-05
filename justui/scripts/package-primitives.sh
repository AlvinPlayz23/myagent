#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
if (( $# != 1 )) || [[ $1 != windows && $1 != macos ]]; then
    echo "usage: $0 windows|macos" >&2
    exit 2
fi

zig=${ZIG:-zig}
output="$PWD/zig-out/packages"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$output"

case "$1" in
    windows)
        "$zig" build -Dtarget=x86_64-windows-gnu -Doptimize=ReleaseSmall -p "$tmp/build"
        stage="$tmp/justui-primitives"
        mkdir -p "$stage"
        cp "$tmp/build/bin/primitives.exe" "$stage/"
        cp ../LICENSE "$stage/"
        archive="$output/justui-primitives-windows-x86_64.zip"
        if command -v zip >/dev/null; then
            (cd "$tmp" && zip -q -r package.zip justui-primitives)
        else
            JUSTUI_PACKAGE_SOURCE="$(cygpath -w "$stage")" JUSTUI_PACKAGE_DEST="$(cygpath -w "$tmp/package.zip")" \
                powershell.exe -NoProfile -NonInteractive -Command 'Compress-Archive -LiteralPath $env:JUSTUI_PACKAGE_SOURCE -DestinationPath $env:JUSTUI_PACKAGE_DEST'
        fi
        ;;
    macos)
        if [[ $(uname -s) != Darwin ]]; then
            echo 'macOS packaging requires macOS with the Xcode SDK and ditto.' >&2
            exit 1
        fi
        "$zig" build -Doptimize=ReleaseSmall -p "$tmp/build"
        app="$tmp/Justui Primitives.app"
        mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
        cp "$tmp/build/bin/primitives" "$app/Contents/MacOS/"
        cp ../LICENSE "$app/Contents/Resources/"
        cat >"$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleExecutable</key><string>primitives</string>
    <key>CFBundleIdentifier</key><string>org.justui.primitives</string>
    <key>CFBundleName</key><string>Justui Primitives</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleVersion</key><string>1</string>
    <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
        plutil -lint "$app/Contents/Info.plist"
        ditto -c -k --keepParent "$app" "$tmp/package.zip"
        archive="$output/justui-primitives-macos-$(uname -m).zip"
        ;;
esac

mv -- "$tmp/package.zip" "$archive"
printf '%s\n' "$archive"
